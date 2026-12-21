package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cristiangirlea/ada-os/internal/artifact"
	"github.com/cristiangirlea/ada-os/internal/engine"
	"github.com/cristiangirlea/ada-os/internal/source"
	"github.com/cristiangirlea/ada-os/internal/store"
)

type Authenticator func(*http.Request) (string, error)

var (
	errSessionEnded      = errors.New("session ended")
	errEngineUnavailable = errors.New("engine unavailable")
	errQueueFull         = errors.New("queue full")
	errShuttingDown      = errors.New("shutting down")
	errSnapshotRequired  = errors.New("snapshot required")
	errUnbornBase        = errors.New("unborn base")
)

// maxQueuedPerUser is the queue limit of the decisions log (2026-10-14, #9):
// a user's fourth queued start is refused with queue_full.
const maxQueuedPerUser = 3

// stopReason is recorded on every running and queued attempt the owner's stop
// ends, visible to its actor as the attempt's cancel event.
const stopReason = "coordinator stopped by the owner"

type handler struct {
	store             *store.Store
	hub               *Hub
	auth              Authenticator
	exec              Execution
	readPage          func(context.Context, string, string, int64, int, int, func(store.Event) int) ([]store.Event, error)
	readLast          func(context.Context, string, string) (int64, error)
	attemptProject    func(context.Context, string, string) (string, error) // Test seam for the events route's membership lookup.
	admission         *Admission
	beforeStopHandoff func()   // Test seam between the stop's commit and the executor handoff.
	afterStopCommit   func()   // Test seam as soon as the stop's transaction returns.
	atRefineLock      func()   // Test seam as a refine reaches the shared refine lock.
	guards            *Guards  // shared with every channel of the coordinator
	net               *network // the network channel's sign-in state; nil on the local channel
}

// AttemptRunner is the narrow API-to-executor notification boundary.
type AttemptRunner interface {
	LaunchAttempt(string)
	CancelTask(string)
}

// ArtifactOpener streams a stored artifact's bytes; *artifact.Store satisfies it.
type ArtifactOpener interface {
	Open(hash string) (io.ReadCloser, error)
}

// ArtifactReferences resolves an artifact to the size its record holds when a
// record of the attempt references it (the artifacts table's origin), and
// returns store.ErrNotFound otherwise: an artifact no record references is
// readable by no one through /v1 (decisions log, 2026-10-14, #3).
type ArtifactReferences interface {
	ArtifactReference(ctx context.Context, attemptID, hash string) (int64, error)
}

// Stopper is the coordinator's orderly stop, "Quit Ada and stop work". The
// stop handler calls it once the owner's request has recorded its reason on
// every running and queued attempt: the executor then cancels the running ones
// through its cancel path, and the coordinator exits.
type Stopper interface{ StopWork() }

// Inspector reads a repository without running its code; *source.Inspector
// satisfies it.
type Inspector interface {
	Inspect(ctx context.Context, path string) (source.Inspection, error)
	InspectInRoot(ctx context.Context, path, root string) (source.Inspection, error)
}

// Capturer snapshots a repository's work between two equal fingerprints;
// *source.Inspector satisfies it.
type Capturer interface {
	Capture(ctx context.Context, path string, sel source.Selection) (source.Capture, error)
}

// Drifter compares a repository with what a snapshot recorded of it;
// *source.Inspector satisfies it.
type Drifter interface {
	Drift(ctx context.Context, path string, base source.Baseline) (source.Drift, error)
}

// ArtifactWriter stores content by its hash; *artifact.Store satisfies it.
// Its lock is the store's lifecycle lock, shared with the executor.
type ArtifactWriter interface {
	Write(ctx context.Context, r io.Reader, limit int64) (artifact.Ref, error)
	Remove(hash string) error
	sync.Locker
}

// Admission serialises starts against the coordinator's stop: a start holds it
// shared from its transaction through the scheduler handoff, a stop exclusively,
// the owner's from before its transaction through the executor handoff. The
// coordinator closes it itself on a signal, before stopping the executor.
type Admission struct {
	mu       sync.RWMutex
	stopping bool // Set under mu once a stop begins; starts are then refused.
}

// Close refuses every later start, after any start already admitted has handed off.
func (a *Admission) Close() {
	a.mu.Lock()
	a.stopping = true
	a.mu.Unlock()
}

// Guards are held across the coordinator's channels, like Admission: one refine
// releases earlier work at a time, and one snapshot captures at a time.
type Guards struct {
	refine    sync.Mutex
	capturing atomic.Bool // held by the one snapshot capturing and storing at a time
}

// CapabilityProber reports, per backend, what this host has of its CLI.
type CapabilityProber interface {
	Installed(ctx context.Context) map[string]engine.Installed
}

type Execution struct {
	EngineSHA256 string
	Generation   int64
	Runner       AttemptRunner
	Artifacts    ArtifactOpener     // nil until the coordinator opens its artifact store
	References   ArtifactReferences // nil until the store resolves references by attempt
	Owner        string             // The coordinator's owner account, the only one that may stop it.
	Stopper      Stopper            // nil when there is no coordinator lifecycle to stop (tests).
	Inspector    Inspector          // nil when git is missing or too old
	Capturer     Capturer           // nil with Inspector
	Drifter      Drifter            // nil with Inspector
	Writer       ArtifactWriter     // stores snapshot content; nil until the artifact store opens
	// GitUnavailable is why Inspector is nil, the message of git_unavailable.
	GitUnavailable string
	// Admission is shared with the coordinator's signal-driven stop; New makes one when nil.
	Admission *Admission
	// Guards is shared by the local and network channels; New makes one when nil.
	Guards *Guards
	// Capabilities reports the installed CLIs for GET /v1/capabilities; *executor.Executor satisfies
	// it. nil shows every CLI-dependent cell unverified.
	Capabilities CapabilityProber
	Experience   ExperienceReader
	// Branches reads the tip of a task's branch in Ada's clone; *source.Workspaces satisfies it.
	// nil leaves every tip unknown, so every check result reads invalidated.
	Branches BranchReader
	// Clock is when accounts and enrollment codes are issued; nil means time.Now.
	Clock func() time.Time
	// Review reads changes and files and releases an ended attempt's worktree for a refine;
	// *source.Workspaces satisfies it. nil answers those routes engine_unavailable.
	Review Reviewer
	// Listener controls the network listener; nil answers the listener routes 503 listener_unavailable.
	Listener ListenerControl
}

// BranchReader reads the current commit of ada/<task> in a project's clone; "" when unknown.
type BranchReader interface {
	BranchTip(project, task string) string
}

// tip is the current commit of the task's branch, read through the source package.
func (h *handler) tip(project, task string) string {
	if h.exec.Branches == nil {
		return ""
	}
	return h.exec.Branches.BranchTip(project, task)
}

// taskAtTip is the task's response, any check result marked against its
// branch's current commit, in every response that carries one.
func (h *handler) taskAtTip(task store.Task) taskJSON {
	task.Attempt.AtTip(h.tip(task.Project, task.ID))
	return taskValue(task)
}

func newHandler(s *store.Store, hub *Hub, auth Authenticator, execution ...Execution) *handler {
	if hub != nil && hub.BudgetBytes > 0 && hub.BudgetBytes < pageBytes {
		panic(fmt.Sprintf("api: a budget of %d bytes is below one page (%d)", hub.BudgetBytes, pageBytes))
	}
	h := &handler{store: s, hub: hub, auth: auth}
	if len(execution) != 0 {
		h.exec = execution[0]
	}
	h.admission = h.exec.Admission
	if h.admission == nil {
		h.admission = &Admission{}
	}
	h.guards = h.exec.Guards
	if h.guards == nil {
		h.guards = &Guards{}
	}
	return h
}

// localRoutes are the local channel's routes beside the owner's, pattern to handler; the
// network channel sorts each into one of its lists.
func (h *handler) localRoutes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /v1/import-roots":                   h.importRoots,
		"GET /v1/import-roots/{id}/browse":       h.browseImportRoot,
		"POST /v1/import-roots/{id}/inspect":     h.inspectInRoot,
		"POST /v1/import-roots/{id}/import":      h.importProject,
		"GET /v1/projects/{id}/untracked":        h.projectUntracked,
		"POST /v1/tasks":                         h.create,
		"GET /v1/tasks":                          h.list,
		"GET /v1/tasks/{id}":                     h.get,
		"PUT /v1/tasks/{id}/checks":              h.setChecks,
		"GET /v1/tasks/{id}/checks":              h.getChecks,
		"POST /v1/tasks/{id}/ready":              h.transition(store.Draft, store.Ready),
		"POST /v1/tasks/{id}/start":              h.start,
		"POST /v1/tasks/{id}/cancel":             h.cancel,
		"GET /v1/tasks/{id}/changes":             h.changes,
		"GET /v1/tasks/{id}/files":               h.files,
		"GET /v1/tasks/{id}/findings":            h.listFindings,
		"POST /v1/tasks/{id}/findings":           h.addFinding,
		"POST /v1/tasks/{id}/accept":             h.accept,
		"POST /v1/tasks/{id}/refine":             h.refine,
		"GET /v1/coordinator/stop":               h.stopCounts,
		"POST /v1/coordinator/stop":              h.stop,
		"POST /v1/attempts/{id}/decision":        h.decide,
		"GET /v1/capabilities":                   h.capabilities,
		"GET /v1/experience":                     h.experience,
		"PUT /v1/listener/dns-token":             h.installDNSToken,
		"DELETE /v1/listener/dns-token":          h.removeDNSToken,
		"GET /v1/projects":                       h.listProjects,
		"POST /v1/projects/inspect":              h.inspect,
		"POST /v1/projects":                      h.importProject,
		"POST /v1/projects/{id}/snapshots":       h.snapshot,
		"GET /v1/projects/{id}/snapshots/{sid}":  h.getSnapshot,
		"GET /v1/projects/{id}/drift":            h.drift,
		"GET /v1/attempts/{id}/events":           h.events,
		"GET /v1/attempts/{id}/artifacts/{hash}": h.artifact,
		"GET /v1/checks/{id}/log":                h.checkLog,
		"GET /v1/tasks/{task}/checks/{id}/log":   h.checkLog,
	}
}

// New serves the local channel: the actor is the pipe or socket's owner, as auth says.
func New(s *store.Store, hub *Hub, auth Authenticator, execution ...Execution) http.Handler {
	h := newHandler(s, hub, auth, execution...)
	mux := http.NewServeMux()
	for pattern, route := range h.localRoutes() {
		mux.HandleFunc(pattern, route)
	}
	for pattern, route := range h.ownerRoutes() {
		mux.HandleFunc(pattern, route)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			probe := r.Clone(r.Context())
			probe.Method = method
			if _, pattern := mux.Handler(probe); pattern != "/" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) != 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		writeError(w, http.StatusNotFound, "not_found")
	})
	return withRequestID(mux)
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := newID()
		if err != nil {
			id = fmt.Sprintf("%d", time.Now().UnixNano())
		}
		next.ServeHTTP(&requestWriter{ResponseWriter: w, id: id}, r)
	})
}

type requestWriter struct {
	http.ResponseWriter
	id string
}

func (w *requestWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *requestWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *requestWriter) FlushError() error {
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (h *handler) actor(w http.ResponseWriter, r *http.Request) (string, bool) {
	user, err := h.auth(r)
	if err != nil || user == "" {
		writeInternalError(w, err)
		return "", false
	}
	return user, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, code string) {
	message := errorMessage(code)
	if status == 500 {
		writeInternalError(w, errors.New("unspecified internal error"))
		return
	}
	writeJSON(w, status, struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}{code, message})
}

// errorMessages are the plain messages of the error codes.
var errorMessages = map[string]string{"bad_request": "invalid request", "too_large": "request body too large", "not_found": "not found", "method_not_allowed": "method not allowed", "stale_revision": "stale revision", "invalid_transition": "invalid transition", "idempotency_conflict": "idempotency conflict", "engine_unavailable": "engine unavailable", "experience_unavailable": "experience unavailable", "internal": "internal error", "cursor_ahead": "cursor ahead", "too_many_streams": "too many streams", "shutting_down": "shutting down", "busy": "server busy", "queue_full": "queue full", "forbidden": "forbidden", "snapshot_required": "the task is bound to no snapshot of its project's repository", "unborn_base": "the task's snapshot was taken on a branch with no commit", "unauthenticated": "sign in first", "local_only": "only the owner's desktop can do this", "owner_account": "the owner's account can be neither disabled nor removed", "account_in_use": "the account has history; disable it instead", "last_credential": "the account's last credential cannot be removed", "name_taken": "an account has this name", "throttled": "too many failed attempts; try again later", "login_failed": "sign-in failed", "credential_invalid": "the credential was refused", "code_invalid": "the enrollment code is unknown, used or expired", "ceremony_invalid": "the passkey ceremony is unknown or expired", "password_invalid": "a password needs at least 12 characters and at most 1,024 bytes", "password_not_allowed": "the account does not allow a password", "code_shown": "the code was shown once; issue a new one", "listener_unavailable": "the network listener is not available", "host_invalid": "this host name is not the configured one", "origin_refused": "a change must come from the configured origin", "content_type_refused": "a change must be sent as application/json", "not_on_network": "not available on the network yet", "address_invalid": "the address must be an IP address and a port", "name_invalid": "the name must be a lowercase DNS host name", "certificate_invalid": "the certificate or key was refused", "certificate_expired": "the certificate is expired or not yet valid", "certificate_name": "the certificate does not name the configured host", "token_invalid": "the token file was refused", "zone_invalid": "the zone id must be 32 hex characters", "last_owner": "a project keeps at least one owner", "stop_count_changed": "the work of other users changed since the count was shown; confirm the stop again"}

func errorMessage(code string) string { return errorMessages[code] }

// requestID is the id withRequestID gave the request, found through any writer wrapping it.
func requestID(w http.ResponseWriter) string {
	for {
		if rw, ok := w.(*requestWriter); ok {
			return rw.id
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return "unknown"
		}
		w = u.Unwrap()
	}
}

func writeInternalError(w http.ResponseWriter, err error) {
	id := requestID(w)
	fmt.Fprintf(os.Stderr, "adad: request %s: %v\n", id, err)
	writeJSON(w, 500, struct {
		Error     string `json:"error"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	}{"internal", "internal error", id})
}
func storeError(w http.ResponseWriter, err error) {
	if e, ok := errors.AsType[*store.AlreadyImportedError](err); ok {
		writeAlreadyImported(w, e)
		return
	}
	switch {
	case errors.Is(err, store.ErrInvalidCheck):
		writeError(w, 400, "bad_request")
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNotMember):
		writeError(w, 404, "not_found")
	case errors.Is(err, store.ErrStaleRevision):
		writeError(w, 409, "stale_revision")
	case errors.Is(err, store.ErrInvalidTransition):
		writeError(w, 409, "invalid_transition")
	case errors.Is(err, store.ErrIdempotencyConflict):
		writeError(w, 422, "idempotency_conflict")
	case errors.Is(err, store.ErrStaleOwnership):
		writeError(w, 503, "engine_unavailable")
	case errors.Is(err, errEngineUnavailable):
		writeError(w, 503, "engine_unavailable")
	case errors.Is(err, errQueueFull):
		writeError(w, 409, "queue_full")
	case errors.Is(err, errShuttingDown):
		writeError(w, 503, "shutting_down")
	case errors.Is(err, errSnapshotRequired):
		writeError(w, 409, "snapshot_required")
	case errors.Is(err, errUnbornBase):
		writeError(w, 409, "unborn_base")
	case errors.Is(err, store.ErrRootExists):
		writeJSON(w, 409, errorBody{"root_exists", "this folder is already an import root"})
	case errors.Is(err, store.ErrNameTaken):
		writeError(w, 409, "name_taken")
	case errors.Is(err, store.ErrAccountInUse):
		writeError(w, 409, "account_in_use")
	case errors.Is(err, store.ErrLastCredential):
		writeError(w, 409, "last_credential")
	case errors.Is(err, store.ErrCodeInvalid):
		writeError(w, 400, "code_invalid")
	case errors.Is(err, store.ErrPasswordNotAllowed):
		writeError(w, 403, "password_not_allowed")
	case errors.Is(err, store.ErrSessionEnded):
		writeError(w, 401, "unauthenticated")
	case errors.Is(err, store.ErrHandleMismatch):
		writeError(w, 400, "credential_invalid")
	case errors.Is(err, store.ErrDecisionRefused):
		writeError(w, 403, "forbidden")
	case errors.Is(err, store.ErrLastOwner):
		writeError(w, 409, "last_owner")
	default:
		writeInternalError(w, err)
	}
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		writeInternalError(w, err)
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, 413, "too_large")
		} else {
			writeError(w, 400, "bad_request")
		}
		return nil, false
	}
	return body, true
}
func decode(body []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("trailing JSON")
	}
	return nil
}
func key(w http.ResponseWriter, r *http.Request) (string, bool) {
	k := r.Header.Get("Idempotency-Key")
	if len(k) == 0 || len(k) > 255 {
		writeError(w, 400, "bad_request")
		return "", false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7e {
			writeError(w, 400, "bad_request")
			return "", false
		}
	}
	return k, true
}
func hash(r *http.Request, body []byte, revision string) string {
	sum := sha256.New()
	for _, part := range []string{r.Method, r.URL.Path, revision} {
		sum.Write([]byte(part))
		sum.Write([]byte{0})
	}
	sum.Write(body)
	return hex.EncodeToString(sum.Sum(nil))
}
func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

type taskJSON struct {
	ID        string      `json:"id"`
	Project   string      `json:"project"`
	CreatedBy string      `json:"created_by"`
	Objective string      `json:"objective"`
	Criteria  string      `json:"criteria"`
	State     store.State `json:"state"`
	Revision  int64       `json:"revision"`
	Created   string      `json:"created"`
	Updated   string      `json:"updated"`
	Snapshot  string      `json:"snapshot,omitempty"` // the source snapshot the task's workspace is built from
	// ProviderConfiguration is the provider configuration and hooks the snapshot holds, which the
	// CLI loads from the worktree; null with no snapshot or one taken before it was recorded.
	ProviderConfiguration *store.ProviderConfiguration `json:"provider_configuration"`
	Checks                []store.CheckDefinition      `json:"checks"`
	Attempt               *taskAttemptJSON             `json:"attempt"`
	AttemptCount          int                          `json:"attempt_count"`
	History               *store.TaskHistory           `json:"history,omitempty"`
	// QueuePosition is the task's 1-based place among the pending attempts of
	// all users while it is queued; absent otherwise. Only GET reports it.
	QueuePosition int `json:"queue_position,omitempty"`
}

type taskAttemptJSON struct {
	ID            string `json:"id"`
	State         string `json:"state"`
	QueuePosition int    `json:"queue_position,omitempty"`
	// The execution policy the attempt was started with ("" for a model or effort left to the CLI).
	Backend string `json:"backend"`
	Model   string `json:"model"`
	Effort  string `json:"effort"`
	Mode    string `json:"mode"`
	// ProviderChanges is what the attempt added, altered or removed of the provider configuration,
	// null until assessed after its engine's tree has ended; ProviderFlagged is set when it must
	// be shown before review or refine, and for an attempt that ended with a worktree unassessed.
	ProviderChanges *store.ProviderChanges `json:"provider_changes"`
	ProviderFlagged bool                   `json:"provider_flagged"`
	TestedCommit    string                 `json:"tested_commit,omitempty"`
	Checks          []store.CheckResult    `json:"checks,omitempty"`
	ChecksFailed    bool                   `json:"checks_failed,omitempty"`
	// Decision is null for anyone but the attempt's actor and the project's owners.
	Decision *decisionJSON `json:"decision"`
}

type startedTaskJSON struct {
	taskJSON
	AttemptID string `json:"attempt_id"`
}

func taskValue(t store.Task) taskJSON {
	v := taskJSON{ID: t.ID, Project: t.Project, CreatedBy: t.CreatedBy, Objective: t.Objective, Criteria: t.AcceptanceCriteria, State: t.State, Revision: t.Revision, Created: t.Created, Updated: t.Updated, Snapshot: t.Snapshot, ProviderConfiguration: t.ProviderConfiguration, Checks: t.CheckDefinitions()}
	v.AttemptCount, v.History = t.AttemptCount, t.History
	if a := t.Attempt; a.ID != "" {
		v.Attempt = &taskAttemptJSON{ID: a.ID, State: a.State, QueuePosition: a.QueuePosition, Backend: a.Backend, Model: a.Model, Effort: a.Effort, Mode: a.Mode, ProviderChanges: a.ProviderChanges, ProviderFlagged: a.ProviderFlagged(), TestedCommit: a.TestedCommit, Checks: a.CheckResults(), ChecksFailed: a.ChecksFailed, Decision: decisionValue(a.Decision)}
		// Keep the existing top-level field for /v1 clients.
		v.QueuePosition = a.QueuePosition
	}
	return v
}

type cachedResponse struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// Both a network session refresh and the create itself can need the writer.
// Neither has created a task when BEGIN IMMEDIATE fails.
func writeTaskBusy(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(err, store.ErrWriterBusy) || r.Method != http.MethodPost || r.URL.Path != "/v1/tasks" {
		return false
	}
	w.Header().Set("Retry-After", "2")
	writeError(w, http.StatusServiceUnavailable, "busy")
	return true
}

func (h *handler) mutate(w http.ResponseWriter, r *http.Request, user, k string, scope *store.Scope, revision string, fn func(*store.Tx) (int, any, error)) bool {
	cached, err := h.commit(r, user, k, scope, revision, fn)
	if err != nil {
		if !writeTaskBusy(w, r, err) {
			storeError(w, err)
		}
		return false
	}
	return writeCached(w, cached)
}

// commit is mutate's transaction, which returns the response to write.
// A network session's write is authorized once, in its transaction, unless an earlier
// irreversible step already authorized it (authorized); after that it completes.
func (h *handler) commit(r *http.Request, user, k string, scope *store.Scope, revision string, fn func(*store.Tx) (int, any, error)) ([]byte, error) {
	body := r.Context().Value(bodyKey{}).([]byte)
	sess, network := sessionFrom(r.Context())
	if network && r.Context().Value(authorizedKey{}) != nil {
		network = false
	}
	if network {
		h.net.at(r.Context(), "commit")
	}
	return h.store.Do(r.Context(), user, k, hash(r, body, revision), scope, func(tx *store.Tx) ([]byte, error) {
		if network {
			if err := tx.RequireSession(r.Context(), sess, h.live); err != nil {
				return nil, err
			}
		}
		status, value, err := fn(tx)
		if err != nil {
			return nil, err
		}
		payload, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		return json.Marshal(cachedResponse{status, payload})
	})
}

func writeCached(w http.ResponseWriter, cached []byte) bool {
	var result cachedResponse
	if err := json.Unmarshal(cached, &result); err != nil {
		writeInternalError(w, err)
		return false
	}
	if result.Status == http.StatusNoContent {
		w.WriteHeader(result.Status)
		return true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(result.Status)
	_, _ = w.Write(append(result.Body, '\n'))
	return true
}

type bodyKey struct{}

// errNotReplayed rolls back replayed's probe: the key holds no response yet.
var errNotReplayed = errors.New("not a replay")

// replayed answers a request whose key already holds a response, after the
// membership check when scope is set, before the handler does slow work
// outside the transaction; it reports whether it answered. mutate still
// decides: a request that raced this one to the key gets its response there.
func (h *handler) replayed(w http.ResponseWriter, r *http.Request, user, k string, scope *store.Scope) bool {
	return h.replayedAt(w, r, user, k, scope, "")
}

// replayedAt is replayed for a request whose hash carries its If-Match revision.
func (h *handler) replayedAt(w http.ResponseWriter, r *http.Request, user, k string, scope *store.Scope, revision string) bool {
	body := r.Context().Value(bodyKey{}).([]byte)
	cached, err := h.store.Do(r.Context(), user, k, hash(r, body, revision), scope, func(*store.Tx) ([]byte, error) { return nil, errNotReplayed })
	if errors.Is(err, errNotReplayed) {
		return false
	}
	if err != nil {
		storeError(w, err)
		return true
	}
	writeCached(w, cached)
	return true
}

func (h *handler) create(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	k, ok := key(w, r)
	if !ok {
		return
	}
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var input struct {
		Project   string                  `json:"project"`
		Objective string                  `json:"objective"`
		Criteria  string                  `json:"criteria"`
		Snapshot  string                  `json:"snapshot"`
		Checks    []store.CheckDefinition `json:"checks"`
	}
	if err := decode(body, &input); err != nil || input.Project == "" || input.Objective == "" {
		writeError(w, 400, "bad_request")
		return
	}
	checks, err := store.NormalizeCheckDefinitions(input.Checks)
	if err != nil {
		writeError(w, 400, "bad_request")
		return
	}
	checksBytes, err := json.Marshal(checks)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	checksJSON := string(checksBytes)
	r = r.WithContext(context.WithValue(r.Context(), bodyKey{}, body))
	h.mutate(w, r, user, k, &store.Scope{ProjectID: input.Project}, "", func(tx *store.Tx) (int, any, error) {
		id, err := newID()
		if err != nil {
			return 0, nil, err
		}
		// The task's workspace is built from this snapshot when it starts.
		var snapshot any
		var provider *store.ProviderConfiguration
		if input.Snapshot != "" {
			if err := tx.RequireSnapshot(r.Context(), input.Project, input.Snapshot); err != nil {
				return 0, nil, err
			}
			snapshot = input.Snapshot
			if provider, err = tx.SnapshotProvider(r.Context(), input.Snapshot); err != nil {
				return 0, nil, err
			}
		}
		at := time.Now().UTC().Format(time.RFC3339Nano)
		var taskChecks *[]store.CheckDefinition
		if len(checks) > 0 {
			taskChecks = &checks
		}
		_, err = tx.ExecContext(r.Context(), "INSERT INTO tasks(id,project,created_by,objective,acceptance_criteria,state,revision,created,updated,snapshot,checks_json) VALUES(?,?,?,?,?,'draft',0,?,?,?,?)", id, input.Project, user, input.Objective, input.Criteria, at, at, snapshot, checksJSON)
		return 201, taskValue(store.Task{ID: id, Project: input.Project, CreatedBy: user, Objective: input.Objective, AcceptanceCriteria: input.Criteria, State: store.Draft, Revision: 0, Created: at, Updated: at, Snapshot: input.Snapshot, ProviderConfiguration: provider, Checks: taskChecks, History: store.EmptyTaskHistory()}), err
	})
}

func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	tasks, err := h.store.ListTasksAt(r.Context(), user, h.now())
	if err != nil {
		storeError(w, err)
		return
	}
	result := make([]taskJSON, 0, len(tasks))
	for _, task := range tasks {
		result = append(result, h.taskAtTip(task))
	}
	writeJSON(w, 200, result)
}

func (h *handler) get(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	task, err := h.store.TaskAt(r.Context(), user, r.PathValue("id"), h.now())
	if err != nil {
		storeError(w, err)
		return
	}
	value := h.taskAtTip(task)
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", task.Revision))
	writeJSON(w, 200, value)
}

func matchRevision(value string) (int64, error) {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
	}
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0, errors.New("invalid If-Match revision")
	}
	return strconv.ParseInt(value, 10, 64)
}

// transition accepts a bare or quoted decimal If-Match revision; * is refused.
func (h *handler) transition(from, to store.State) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.taskMutation(w, r, func(ctx context.Context, tx *store.Tx, id string, current store.State, revision int64) error {
			if current != from {
				return store.ErrInvalidTransition
			}
			return tx.Transition(ctx, id, from, to, revision)
		})
	}
}

// taskMutation is the shared shape of an empty-bodied task mutation at an
// If-Match revision: change runs in the idempotent transaction once the
// revision matched, and the response is the task as it then is. It reports
// whether change ran and committed, which a replay does not.
func (h *handler) taskMutation(w http.ResponseWriter, r *http.Request, change func(context.Context, *store.Tx, string, store.State, int64) error) (string, bool) {
	user, ok := h.actor(w, r)
	if !ok {
		return "", false
	}
	k, ok := key(w, r)
	if !ok {
		return "", false
	}
	match := r.Header.Get("If-Match")
	revision, err := matchRevision(match)
	if err != nil || match == "" || revision < 0 {
		writeError(w, 400, "bad_request")
		return "", false
	}
	body, ok := readBody(w, r)
	if !ok {
		return "", false
	}
	if len(body) != 0 {
		writeError(w, 400, "bad_request")
		return "", false
	}
	id := r.PathValue("id")
	project, err := h.store.TaskProject(r.Context(), user, id)
	if err != nil {
		storeError(w, err)
		return "", false
	}
	r = r.WithContext(context.WithValue(r.Context(), bodyKey{}, body))
	changed := false
	ok = h.mutate(w, r, user, k, &store.Scope{ProjectID: project}, strconv.FormatInt(revision, 10), func(tx *store.Tx) (int, any, error) {
		var current store.State
		var currentRevision int64
		if err := tx.QueryRowContext(r.Context(), "SELECT state,revision FROM tasks WHERE id=?", id).Scan(&current, &currentRevision); err != nil {
			return 0, nil, err
		}
		if currentRevision != revision {
			return 0, nil, store.ErrStaleRevision
		}
		if err := change(r.Context(), tx, id, current, revision); err != nil {
			return 0, nil, err
		}
		changed = true
		task, err := tx.TaskRead(r.Context(), id, h.now())
		return 200, h.taskAtTip(task), err
	})
	return id, ok && changed
}

// cancel ends a running task through the executor's cancel path, and
// withdraws a queued one: its pending attempt and the task close as canceled
// in one transaction, with no process started. A cancel that finds the attempt
// already launching (the launch claim won the race on the attempt's row) is
// handed to the executor and follows the running path once the engine
// accepts, or ends failed or interrupted; the task is answered as it is.
func (h *handler) cancel(w http.ResponseWriter, r *http.Request) {
	notify := false
	id, changed := h.taskMutation(w, r, func(ctx context.Context, tx *store.Tx, id string, current store.State, revision int64) error {
		switch current {
		case store.Running:
			notify = true
			return tx.Transition(ctx, id, store.Running, store.CancelRequested, revision)
		case store.Verifying:
			// The executor kills the running check and records the rest as not run.
			notify = true
			return nil
		case store.Preparing:
			_, err := tx.CancelQueued(ctx, id, revision, "withdrawn by "+tx.UserID())
			if errors.Is(err, store.ErrAttemptLaunched) {
				notify = true
				return nil
			}
			return err
		default:
			return store.ErrInvalidTransition
		}
	})
	if changed && notify && h.exec.Runner != nil {
		h.exec.Runner.CancelTask(id)
	}
}

type stopJSON struct {
	Running int    `json:"running"`
	Queued  int    `json:"queued"`
	Reason  string `json:"reason"`
}

// stop is "Quit Ada and stop work", for the coordinator's owner account alone:
// a project owner is a member like any other here. In one idempotent
// transaction every queued attempt is withdrawn and every running one gets
// the reason on record and its cancel requested; then the coordinator cancels
// the running attempts and exits. The counts say how much work the stop
// ended. Start admission is closed from before the transaction until the
// executor has been told, so no start commits in the window between the two,
// and none after. The body carries the count of other users' work the owner
// confirmed (GET answers it); a different count at the stop stops nothing and
// answers stop_count_changed with the new counts. A replay, or a stop that commits nothing, tells the
// coordinator nothing: after a restart the key reaches a coordinator the
// cached counts were never about.
func (h *handler) stop(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	if h.exec.Owner == "" || user != h.exec.Owner {
		writeError(w, 403, "forbidden")
		return
	}
	k, ok := key(w, r)
	if !ok {
		return
	}
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var input struct {
		Others *int `json:"others"`
	}
	if err := decode(body, &input); err != nil || input.Others == nil || *input.Others < 0 {
		writeError(w, 400, "bad_request")
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), bodyKey{}, body))
	h.admission.mu.Lock()
	defer h.admission.mu.Unlock()
	wasStopping := h.admission.stopping
	h.admission.stopping = true
	var result store.StopResult
	stopped := false
	cached, err := h.commit(r, user, k, nil, "", func(tx *store.Tx) (int, any, error) {
		if h.exec.Stopper == nil {
			return 0, nil, errEngineUnavailable
		}
		var generation int64
		if err := tx.QueryRowContext(r.Context(), "SELECT generation FROM coordinator WHERE id=1").Scan(&generation); err != nil {
			return 0, nil, err
		}
		if generation != h.exec.Generation {
			return 0, nil, store.ErrStaleOwnership
		}
		// The owner confirmed a count of other users' work; another count stops nothing.
		counts, err := tx.StopCounts(r.Context(), h.exec.Generation, h.exec.Owner)
		if err != nil {
			return 0, nil, err
		}
		if counts.Others() != *input.Others {
			return 0, nil, &staleStopError{counts}
		}
		result, err = tx.StopWork(r.Context(), h.exec.Generation, stopReason)
		if err != nil {
			return 0, nil, err
		}
		stopped = true
		return 202, stopJSON{result.Running, result.Queued, stopReason}, nil
	})
	if h.afterStopCommit != nil {
		h.afterStopCommit()
	}
	if err != nil {
		if !writeStaleStop(w, err) {
			storeError(w, err)
		}
	} else {
		ok = writeCached(w, cached)
	}
	if err != nil || !ok || !stopped {
		h.admission.stopping = wasStopping
		return
	}
	// Authorized at its commit, the stop completes: the session is not checked again.
	for _, id := range result.Attempts {
		h.hub.Notify(id)
	}
	if h.beforeStopHandoff != nil {
		h.beforeStopHandoff()
	}
	h.exec.Stopper.StopWork()
}

func (h *handler) start(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	k, ok := key(w, r)
	if !ok {
		return
	}
	match := r.Header.Get("If-Match")
	revision, err := matchRevision(match)
	if err != nil || match == "" || revision < 0 {
		writeError(w, 400, "bad_request")
		return
	}
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var input struct {
		Backend  string `json:"backend"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
		Mode     string `json:"mode"`
		MaxTurns int    `json:"max_turns"`
		Timeout  string `json:"timeout"`
	}
	if err := decode(body, &input); err != nil || !validBackend(input.Backend) || !validModel(input.Model) || !printableASCII(input.Effort) || !validBackend(input.Mode) || input.MaxTurns < 0 || input.MaxTurns > maxTurnLimit {
		writeError(w, 400, "bad_request")
		return
	}
	timeout, ok := startTimeout(input.Timeout)
	if !ok {
		writeError(w, 400, "bad_request")
		return
	}
	id := r.PathValue("id")
	project, err := h.store.TaskProject(r.Context(), user, id)
	if err != nil {
		storeError(w, err)
		return
	}
	// The pinned engine's matrix decides before anything is recorded, prepared or cloned.
	if err := engine.Capabilities().Check(engine.StartOptions{Backend: input.Backend, Mode: input.Mode, Model: input.Model, Effort: input.Effort, MaxTurns: input.MaxTurns, Timeout: timeout}); err != nil {
		var unsupported *engine.UnsupportedError
		if errors.As(err, &unsupported) {
			writeJSON(w, 409, errorBody{"unsupported_options", unsupported.Reason})
			return
		}
		writeInternalError(w, err)
		return
	}
	limit := ""
	if timeout > 0 {
		limit = timeout.String()
	}
	r = r.WithContext(context.WithValue(r.Context(), bodyKey{}, body))
	// Held through the transaction and the scheduler handoff: a stop waits
	// for both, and a start that finds the stop in or past its transaction
	// is refused rather than recorded for an executor that will not run it.
	h.admission.mu.RLock()
	defer h.admission.mu.RUnlock()
	var attemptID string
	ok = h.mutate(w, r, user, k, &store.Scope{ProjectID: project}, strconv.FormatInt(revision, 10), func(tx *store.Tx) (int, any, error) {
		if h.admission.stopping {
			return 0, nil, errShuttingDown
		}
		if h.exec.EngineSHA256 == "" || h.exec.Runner == nil {
			return 0, nil, errEngineUnavailable
		}
		var generation int64
		if err := tx.QueryRowContext(r.Context(), "SELECT generation FROM coordinator WHERE id=1").Scan(&generation); err != nil {
			return 0, nil, err
		}
		if generation != h.exec.Generation {
			return 0, nil, store.ErrStaleOwnership
		}
		var current store.State
		var currentRevision int64
		if err := tx.QueryRowContext(r.Context(), "SELECT state,revision FROM tasks WHERE id=?", id).Scan(&current, &currentRevision); err != nil {
			return 0, nil, err
		}
		if currentRevision != revision {
			return 0, nil, store.ErrStaleRevision
		}
		if current != store.Ready {
			return 0, nil, store.ErrInvalidTransition
		}
		// An imported project's task runs in a worktree built from its
		// snapshot; a project with no source (only test seeds) keeps the
		// executor's scratch directory.
		src, err := tx.TaskSource(r.Context(), id)
		if err != nil {
			return 0, nil, err
		}
		if src.Imported && src.Snapshot == "" {
			return 0, nil, errSnapshotRequired
		}
		if src.Snapshot != "" && src.BaseCommit == "" {
			return 0, nil, errUnbornBase
		}
		// The start queues when another attempt is launching or running: the
		// executor launches pending attempts one at a time in creation order.
		queued, err := tx.QueuedAttempts(r.Context(), user)
		if err != nil {
			return 0, nil, err
		}
		if queued >= maxQueuedPerUser {
			return 0, nil, errQueueFull
		}
		if err := tx.Transition(r.Context(), id, store.Ready, store.Preparing, revision); err != nil {
			return 0, nil, err
		}
		attemptID, err = newID()
		if err != nil {
			return 0, nil, err
		}
		_, err = tx.ExecContext(r.Context(), "INSERT INTO attempts(id,task,actor,backend,model,effort,mode,executor,ownership_generation,engine_sha256,state,started,max_turns,timeout) VALUES(?,?,?,?,?,?,?,?,?,?,'pending',?,?,?)", attemptID, id, user, input.Backend, input.Model, input.Effort, input.Mode, "local", h.exec.Generation, h.exec.EngineSHA256, time.Now().UTC().Format(time.RFC3339Nano), input.MaxTurns, limit)
		if err != nil {
			return 0, nil, err
		}
		task, err := tx.TaskRead(r.Context(), id, h.now())
		return 200, startedTaskJSON{h.taskAtTip(task), attemptID}, err
	})
	if ok && attemptID != "" && h.exec.Runner != nil {
		h.exec.Runner.LaunchAttempt(attemptID)
	}
}

// The bounds of a start's limits: hrn enforces the time, the CLI counts the turns.
const (
	maxTurnLimit = 1000
	maxTimeout   = 24 * time.Hour
)

// startTimeout parses a start's timeout: empty is none, otherwise a Go duration in (0, 24h].
func startTimeout(value string) (time.Duration, bool) {
	if value == "" {
		return 0, true
	}
	d, err := time.ParseDuration(value)
	if len(value) > 32 || err != nil || d <= 0 || d > maxTimeout {
		return 0, false
	}
	return d, true
}

// capabilities serves the pinned engine's capability matrix with what this host has of each
// CLI, to any account of the coordinator. It holds no path and no secret.
func (h *handler) capabilities(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	exists, err := h.store.UserExists(r.Context(), user)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	if !exists {
		writeError(w, 403, "forbidden")
		return
	}
	var installed map[string]engine.Installed
	if h.exec.Capabilities != nil {
		installed = h.exec.Capabilities.Installed(r.Context())
	}
	writeJSON(w, 200, engine.Capabilities().WithInstalled(installed))
}

func validBackend(value string) bool {
	if len(value) == 0 || len(value) > 32 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if c < 'a' || c > 'z' {
			if c < '0' || c > '9' {
				if c != '_' && c != '-' {
					return false
				}
			}
		}
	}
	return true
}

// validModel accepts an empty model or one that is safe as an argument on the
// way to the backend CLI: ^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$. Harness
// passes the model into the CLI's argv, and on Windows that CLI is an npm
// .cmd shim run through cmd.exe, whose quoting leaves `&`, `|`, `^`, `%VAR%`
// and `"` live; the leading alphanumeric also rules out an option.
func validModel(value string) bool {
	if len(value) > 128 || (len(value) != 0 && !alphanumeric(value[0])) {
		return false
	}
	for i := 1; i < len(value); i++ {
		switch c := value[i]; {
		case alphanumeric(c), c == '.', c == '_', c == ':', c == '/', c == '@', c == '+', c == '-':
		default:
			return false
		}
	}
	return true
}

func alphanumeric(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func printableASCII(value string) bool {
	if len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] > 0x7e {
			return false
		}
	}
	return true
}

type eventJSON struct {
	Attempt string          `json:"attempt"`
	Seq     int64           `json:"seq"`
	Time    string          `json:"time"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

func eventValue(e store.Event) eventJSON {
	return eventJSON{e.Attempt, e.Seq, e.Time, e.Kind, e.Payload}
}

const pageBytes = 1 << 20
const eventBytes = 256 << 10

func streamEvent(e store.Event) []byte {
	data, _ := json.Marshal(e.Payload)
	kind := strings.Map(func(c rune) rune {
		if c == '\r' || c == '\n' {
			return -1
		}
		return c
	}, e.Kind)
	return []byte(fmt.Sprintf("id: %d\nevent: %s\ndata: %s\n\n", e.Seq, kind, data))
}

func jsonEvent(e store.Event) []byte {
	b, _ := json.Marshal(eventValue(e))
	return b
}

// EventExceedsLimit reports whether the encoding of an event, as a JSON page
// entry or as a stream frame, is over the size a page refuses to serve. The
// executor stores the payload of such an event as an artifact instead
// (ReferencedPayload); both sides use this one check so the two cannot drift.
func EventExceedsLimit(e store.Event) bool {
	return len(jsonEvent(e)) > eventBytes || len(streamEvent(e)) > eventBytes
}

func (h *handler) page(ctx context.Context, user, id string, after int64, stream bool) ([]store.Event, []byte, error) {
	encode := jsonEvent
	overhead := 1 // commas between JSON events
	if stream {
		encode, overhead = streamEvent, 0
	}
	size := func(e store.Event) int { return len(encode(e)) + overhead }
	read := h.readPage
	if read == nil {
		read = h.store.EventsPage
	}
	limit := pageBytes
	if !stream {
		limit -= 3
	} // brackets and newline
	events, err := read(ctx, user, id, after, 256, limit, size)
	if err != nil {
		return nil, nil, err
	}
	encoded := make([][]byte, len(events))
	total := 0
	if !stream {
		total = 3 // brackets and newline
		if len(events) > 1 {
			total += len(events) - 1 // commas
		}
	}
	for i, e := range events {
		encoded[i] = encode(e)
		if EventExceedsLimit(e) {
			return nil, nil, errors.New("stored event exceeds encoded limit")
		}
		total += len(encoded[i])
	}
	var page []byte
	if total != 0 {
		page = make([]byte, 0, total)
	}
	if !stream {
		page = append(page, '[')
	}
	for i, event := range encoded {
		if !stream && i != 0 {
			page = append(page, ',')
		}
		page = append(page, event...)
	}
	if !stream {
		page = append(page, ']', '\n')
	}
	return events, page, nil
}

func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	cursor := r.URL.Query().Get("after")
	if values := r.Header.Values("Last-Event-Id"); len(values) > 1 {
		writeError(w, 400, "bad_request")
		return
	} else if len(values) == 1 {
		if strings.Contains(values[0], ",") {
			writeError(w, 400, "bad_request")
			return
		}
		if values[0] != "" {
			cursor = values[0]
		}
	}
	var after int64
	if cursor != "" {
		var err error
		after, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || after < 0 || strings.Trim(cursor, "0123456789") != "" {
			writeError(w, 400, "bad_request")
			return
		}
	}
	// A network session's request ends when the session is deleted or found expired; its
	// context ends with it, so no wait for budget or read outlasts the session.
	streamCtx := r.Context()
	var ended <-chan struct{}
	// check reads the session again: false once it has ended, an error when the store failed.
	check := func() (bool, error) { return true, nil }
	rc := http.NewResponseController(w)
	var guard sync.Mutex
	writing, finished := false, false
	if sess, ok := sessionFrom(r.Context()); ok && h.net != nil {
		var release func()
		ended, release = h.hub.Sessions.register(sess.ID)
		defer release()
		var cancel context.CancelFunc
		streamCtx, cancel = context.WithCancel(r.Context())
		defer cancel()
		defer func() {
			guard.Lock()
			finished = true
			guard.Unlock()
		}()
		go func() {
			select {
			case <-ended:
				cancel()
				// Only a write in progress is cut short; before one, the handler answers itself.
				guard.Lock()
				if writing && !finished {
					_ = rc.SetWriteDeadline(time.Now())
				}
				guard.Unlock()
			case <-streamCtx.Done():
			}
		}()
		check = func() (bool, error) {
			if streamCtx.Err() != nil {
				return false, nil
			}
			ok, err := h.net.sessionAlive(streamCtx, sess.ID)
			if err != nil {
				// A revocation that cancelled the read is not a store failure.
				select {
				case <-ended:
					return false, nil
				default:
				}
			}
			return ok, err
		}
	}
	// refused answers, before any header, a request whose session has ended or could not be read.
	refused := func() bool {
		ok, err := check()
		if err != nil {
			writeInternalError(w, err)
			return true
		}
		if !ok {
			writeError(w, 401, "unauthenticated")
			return true
		}
		return false
	}
	alive := func() bool {
		ok, err := check()
		return ok && err == nil
	}
	deadline := h.hub.WriteDeadline
	if deadline <= 0 {
		deadline = 10 * time.Second
	}
	// emit makes each write of the response under its deadline, and none once the session has
	// ended (errSessionEnded, nothing sent); a revocation during a write moves its deadline to now.
	emit := func(write func() error) error {
		guard.Lock()
		select {
		case <-ended: // closed by the revocation itself, before the watcher cancels
			guard.Unlock()
			return errSessionEnded
		default:
		}
		if streamCtx.Err() != nil {
			guard.Unlock()
			return errSessionEnded
		}
		if err := rc.SetWriteDeadline(time.Now().Add(deadline)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			guard.Unlock()
			return err
		}
		writing = true
		guard.Unlock()
		err := write()
		guard.Lock()
		writing = false
		_ = rc.SetWriteDeadline(time.Time{})
		guard.Unlock()
		return err
	}
	// answer writes a whole answer through emit, or 401 when the session ended first.
	answer := func(write func() error) {
		if errors.Is(emit(write), errSessionEnded) {
			writeError(w, 401, "unauthenticated")
		}
	}
	// Registered first, then read again: a revocation from here on cancels every wait below.
	if refused() {
		return
	}
	// A non-member or an unknown attempt is answered before any slot or budget
	// is held; the reads below check membership again under the reservation.
	attemptProject := h.attemptProject
	if attemptProject == nil {
		attemptProject = h.store.AttemptProject
	}
	if _, err := attemptProject(streamCtx, user, id); err != nil {
		if refused() {
			return
		}
		storeError(w, err)
		return
	}
	stream := strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if stream {
		release, ok := h.hub.reserveStream(user)
		if !ok {
			writeError(w, 429, "too_many_streams")
			return
		}
		defer release()
	}
	// The first reservation waits no longer than a page's.
	reserveCtx, cancel := context.WithTimeout(streamCtx, deadline)
	got := h.hub.reserveBytes(reserveCtx, pageBytes)
	cancel()
	if !got {
		if r.Context().Err() == nil {
			if refused() {
				return
			}
			w.Header().Set("Retry-After", "2")
			if h.hub.closed() {
				writeError(w, 503, "shutting_down")
			} else {
				writeError(w, 503, "busy")
			}
		}
		return
	}
	held := pageBytes
	defer func() {
		if held != 0 {
			h.hub.releaseBytes(held)
		}
	}()
	readLast := h.readLast
	if readLast == nil {
		readLast = h.store.LastEventSequence
	}
	last, err := readLast(streamCtx, user, id)
	if err != nil {
		if refused() {
			return
		}
		storeError(w, err)
		return
	}
	if refused() {
		return
	}
	if after > last {
		if h.net != nil {
			h.net.at(streamCtx, "cursor-ahead")
		}
		if !stream {
			answer(func() error {
				writeJSON(w, 409, map[string]any{"error": "cursor_ahead", "message": "cursor ahead", "last_sequence": last})
				return nil
			})
			return
		}
		answer(func() error {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(200)
			fmt.Fprintf(w, "retry: 2000\n\nevent: cursor_ahead\ndata: {\"last_sequence\":%d}\n\n", last)
			return rc.Flush()
		})
		return
	}
	if !stream {
		_, page, err := h.page(streamCtx, user, id, after, false)
		// Read again after the page: time alone can end the session while it is read.
		if refused() {
			return
		}
		if err != nil {
			storeError(w, err)
			return
		}
		h.hub.releaseBytes(held - len(page))
		held = len(page)
		answer(func() error {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, err := w.Write(page)
			return err
		})
		return
	}
	h.hub.releaseBytes(held)
	held = 0
	wake, unsubscribe := h.hub.subscribe(id)
	defer unsubscribe()
	write := func(page []byte) bool {
		return emit(func() error {
			n, err := w.Write(page)
			if err == nil && n != len(page) {
				err = io.ErrShortWrite
			}
			if err == nil {
				err = rc.Flush()
			}
			return err
		}) == nil
	}
	started := emit(func() error {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(200)
		if _, err := w.Write([]byte("retry: 2000\n\n")); err != nil {
			return err
		}
		return rc.Flush()
	})
	if errors.Is(started, errSessionEnded) {
		writeError(w, 401, "unauthenticated")
	}
	if started != nil {
		return
	}
	poll := h.hub.PollInterval
	if poll <= 0 {
		poll = time.Second
	}
	heartbeat := h.hub.HeartbeatInterval
	if heartbeat <= 0 {
		heartbeat = 15 * time.Second
	}
	pollTicker := time.NewTicker(poll)
	defer pollTicker.Stop()
	pingTicker := time.NewTicker(heartbeat)
	defer pingTicker.Stop()
	send := func() bool {
		for {
			if !alive() {
				return false
			}
			count, lastSeq, pageLen, ok := func() (int, int64, int, bool) {
				reserveCtx, cancel := context.WithTimeout(streamCtx, deadline)
				got := h.hub.reserveBytes(reserveCtx, pageBytes)
				cancel()
				if !got {
					return 0, after, 0, false
				}
				pageHeld := pageBytes
				defer func() { h.hub.releaseBytes(pageHeld) }()
				events, page, err := h.page(streamCtx, user, id, after, true)
				if err != nil {
					return 0, after, 0, false
				}
				// The session is read again after any wait, before the page goes out.
				if len(page) != 0 && !alive() {
					return 0, after, 0, false
				}
				h.hub.releaseBytes(pageHeld - len(page))
				pageHeld = len(page)
				count := len(events)
				lastSeq := after
				if count != 0 {
					lastSeq = events[count-1].Seq
				}
				if len(page) != 0 && !write(page) {
					return count, lastSeq, len(page), false
				}
				return count, lastSeq, len(page), true
			}()
			if !ok {
				return false
			}
			if count == 0 {
				return true
			}
			after = lastSeq
			if count < 256 && pageLen < pageBytes-eventBytes {
				return true
			}
		}
	}
	if !send() {
		return
	}
	for {
		// A drain seen before the send ends the stream after it: that send
		// reads everything committed before the drain began.
		final := false
		select {
		case <-r.Context().Done():
			return
		case <-h.hub.done:
			return
		case <-h.hub.draining:
			final = true
		case <-ended:
			return
		case <-wake:
		case <-pollTicker.C:
		case <-pingTicker.C:
			if !alive() {
				return
			}
			if !write([]byte(": ping\n\n")) {
				return
			}
			continue
		}
		if !send() || final {
			return
		}
	}
}

// ReferencedPayload is the payload of an event whose own payload was stored as
// an artifact because its encoded event would exceed eventBytes. The marker
// payload_ref tells a client the payload is a reference and not the engine's
// own object; the bytes are served by GET /v1/attempts/{id}/artifacts/{hash}.
func ReferencedPayload(hash string, size int64) json.RawMessage {
	payload, _ := json.Marshal(struct {
		Ref  string `json:"payload_ref"`
		Hash string `json:"payload_artifact"`
		Size int64  `json:"payload_size"`
	}{"artifact", hash, size})
	return payload
}

// artifact serves the bytes of an artifact a record of the attempt references
// to a current member of the attempt's project, checked on this read.
func (h *handler) artifact(w http.ResponseWriter, r *http.Request) {
	user, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, hash := r.PathValue("id"), r.PathValue("hash")
	if _, err := h.store.AttemptProject(r.Context(), user, id); err != nil {
		storeError(w, err)
		return
	}
	if h.exec.Artifacts == nil || h.exec.References == nil {
		writeError(w, 503, "engine_unavailable")
		return
	}
	size, err := h.exec.References.ArtifactReference(r.Context(), id, hash)
	if err != nil {
		storeError(w, err)
		return
	}
	h.streamBlob(w, hash, size)
}

func (h *handler) streamBlob(w http.ResponseWriter, hash string, size int64) {
	blob, err := h.exec.Artifacts.Open(hash)
	if err != nil {
		writeInternalError(w, fmt.Errorf("artifact %s: %w", hash, err))
		return
	}
	defer blob.Close()
	// The reader verifies the blob only at EOF, so the body is sent one chunk
	// behind the read: a chunk goes out once the next read succeeded, the last
	// one only after a verified EOF with the byte count matching the reference.
	// A failure before the first write is a 500; after it, the body stays short
	// of Content-Length, so a client never holds a corrupt artifact as whole.
	rc := http.NewResponseController(w)
	deadline := h.hub.WriteDeadline
	if deadline <= 0 {
		deadline = 10 * time.Second
	}
	committed := false
	var sent int64
	write := func(chunk []byte) bool {
		if !committed {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
			w.Header().Set("ETag", "\""+hash+"\"")
			w.Header().Set("Cache-Control", "private, no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.WriteHeader(200)
			committed = true
		}
		if len(chunk) == 0 {
			return true
		}
		_ = rc.SetWriteDeadline(time.Now().Add(deadline))
		_, err := w.Write(chunk)
		sent += int64(len(chunk))
		return err == nil
	}
	fail := func(err error) {
		err = fmt.Errorf("artifact %s: %w", hash, err)
		if !committed {
			writeInternalError(w, err)
			return
		}
		fmt.Fprintf(os.Stderr, "adad: request %s: %v\n", requestID(w), err)
	}
	bufs := [2][]byte{make([]byte, 32<<10), make([]byte, 32<<10)}
	var held []byte // the last chunk read, in the buffer the next read leaves alone
	free, emptyReads := 0, 0
	for {
		n, readErr := blob.Read(bufs[free])
		chunk := bufs[free][:n]
		atEOF := errors.Is(readErr, io.EOF)
		if readErr != nil && !atEOF {
			fail(readErr)
			return
		}
		read := sent + int64(len(held)) + int64(n)
		if read > size {
			fail(fmt.Errorf("blob holds more than the %d bytes referenced", size))
			return
		}
		if atEOF {
			if read != size {
				fail(fmt.Errorf("blob holds %d bytes, %d referenced", read, size))
				return
			}
			if write(held) {
				write(chunk)
			}
			return
		}
		if n == 0 {
			if emptyReads++; emptyReads >= 100 {
				fail(io.ErrNoProgress)
				return
			}
			continue
		}
		emptyReads = 0
		if len(held) != 0 && !write(held) {
			return
		}
		held = chunk
		free ^= 1
	}
}

// validRepoPath is an absolute local path. A UNC or device path is refused
// before anything touches it: opening one sends credentials over SMB.
func validRepoPath(p string) bool {
	if scheme, _, ok := strings.Cut(p, "://"); ok && !strings.ContainsAny(scheme, `/\`) {
		return false
	}
	return !source.IsRemotePath(p) && filepath.IsAbs(p) && !strings.ContainsRune(p, 0)
}

func (h *handler) gitUnavailable(w http.ResponseWriter) {
	reason := h.exec.GitUnavailable
	if h.net != nil || reason == "" {
		reason = "git unavailable"
	}
	writeJSON(w, 503, struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}{"git_unavailable", reason})
}

// inspect stores nothing, so the idempotency rules of mutating requests do not apply.
func (h *handler) inspect(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.actor(w, r); !ok {
		return
	}
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var input struct {
		Path string `json:"path"`
	}
	if err := decode(body, &input); err != nil || !validRepoPath(input.Path) {
		writeError(w, 400, "bad_request")
		return
	}
	if h.exec.Inspector == nil {
		h.gitUnavailable(w)
		return
	}
	result, err := h.exec.Inspector.Inspect(r.Context(), input.Path)
	if err != nil {
		writeInternalError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

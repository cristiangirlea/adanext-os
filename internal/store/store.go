// Package store owns Ada's durable coordinator state. Mutations that must be
// retried safely use Do; its callback receives the transaction for hand-written
// SQL over the embedded schema. Timestamps are UTC RFC3339Nano strings. A Store
// is safe for concurrent use and must be closed by its owner.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	ErrStaleRevision       = errors.New("stale task revision or state")
	ErrInvalidTransition   = errors.New("invalid task transition")
	ErrNotFound            = errors.New("record not found")
	ErrIdempotencyConflict = errors.New("idempotency key has a different request hash")
	ErrWriterBusy          = errors.New("could not acquire the writer lock")
	ErrEventSequence       = errors.New("event sequence is not the next sequence")
)

type Store struct {
	db          *sql.DB
	path        string
	beforeWrite func() // test seam, see OnWrite
}

// Open requires a file database in an existing directory. It refuses databases
// where durability settings cannot be applied or the schema is newer than Ada.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("database path is empty")
	}
	var dsn string
	if path == ":memory:" {
		dsn = path // The WAL read-back below deliberately refuses this.
	} else {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		path = absolute
		file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open store file: %w", err)
		}
		if err := file.Close(); err != nil {
			return nil, fmt.Errorf("close store file: %w", err)
		}
		uriPath := filepath.ToSlash(path)
		if filepath.VolumeName(path) != "" {
			uriPath = "/" + uriPath
		}
		u := url.URL{Scheme: "file", Path: uriPath, RawQuery: "_txlock=immediate"}
		dsn = u.String()
	}
	d := &sqlite.Driver{}
	db := sql.OpenDB(&connector{driver: d, dsn: dsn})
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	s := &Store{db: db, path: path}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open store: %w", err)
	}
	if err := s.migrate(ctx, migrationFiles); err != nil {
		db.Close()
		return nil, fmt.Errorf("open store: %w", err)
	}
	if err := s.validateSchema(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open store: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// A connector initializes and verifies every physical connection, including
// replacements created by database/sql after Open returns. No global driver
// hooks or unrelated SQLite users are affected.
type connector struct {
	driver *sqlite.Driver
	dsn    string
}

func (c *connector) Driver() driver.Driver { return c.driver }

func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	conn, err := c.driver.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	if err := configure(ctx, conn.(sqlite.ExecQuerierContext)); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func configure(ctx context.Context, conn sqlite.ExecQuerierContext) error {
	for _, setting := range []struct{ name, value, want string }{
		{"busy_timeout", "5000", "5000"},
		{"journal_mode", "WAL", "wal"},
		{"foreign_keys", "ON", "1"},
		{"synchronous", "FULL", "2"},
	} {
		if err := setPragma(ctx, conn, "PRAGMA "+setting.name+"="+setting.value); err != nil {
			return fmt.Errorf("set %s: %w", setting.name, err)
		}
		rows, err := conn.QueryContext(ctx, "PRAGMA "+setting.name, nil)
		if err != nil {
			return fmt.Errorf("read %s: %w", setting.name, err)
		}
		values := make([]driver.Value, 1)
		err = rows.Next(values)
		closeErr := rows.Close()
		if err != nil {
			return fmt.Errorf("read %s: %w", setting.name, err)
		}
		if closeErr != nil {
			return fmt.Errorf("read %s: %w", setting.name, closeErr)
		}
		if got := fmt.Sprint(values[0]); got != setting.want {
			return fmt.Errorf("pragma %s = %s, require %s", setting.name, got, setting.want)
		}
	}
	return nil
}

func setPragma(ctx context.Context, conn sqlite.ExecQuerierContext, query string) error {
	// SQLite can report BUSY immediately when two new databases switch to WAL,
	// even with busy_timeout set. Retry that lock conflict within the same bound.
	return retryBusy(ctx, 5*time.Second, isBusy, func(ctx context.Context) error { _, err := conn.ExecContext(ctx, query, nil); return err })
}

func isBusy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&255 == 5
}

func retryBusy(ctx context.Context, timeout time.Duration, busy func(error) bool, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var cause error
	stopped := func(err error) error {
		if cause == nil {
			return err
		}
		return fmt.Errorf("busy retry: %w; last cause: %w", err, cause)
	}
	for {
		if err := ctx.Err(); err != nil {
			return stopped(err)
		}
		err := fn(ctx)
		if !busy(err) {
			if err != nil {
				return stopped(err)
			}
			return nil
		}
		cause = err
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return stopped(ctx.Err())
		case <-timer.C:
		}
	}
}

func (s *Store) migrate(ctx context.Context, files fs.FS) error {
	entries, err := fs.ReadDir(files, "migrations")
	if err != nil {
		return err
	}
	// ReadDir sorts names. Require contiguous numbers so the version has one
	// unambiguous meaning and files cannot silently be skipped.
	for i, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), fmt.Sprintf("%04d_", i+1)) || !strings.HasSuffix(entry.Name(), ".sql") {
			return fmt.Errorf("invalid migration name %q", entry.Name())
		}
	}
	for {
		tx, err := s.db.BeginTx(ctx, nil) // BEGIN IMMEDIATE serializes competing openers.
		if err != nil {
			return err
		}
		complete, err := migrateNext(ctx, tx, files, entries)
		if err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if complete {
			return nil
		}
	}
}

func migrateNext(ctx context.Context, tx *sql.Tx, files fs.FS, entries []fs.DirEntry) (bool, error) {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return false, err
	}
	if version > len(entries) {
		return false, fmt.Errorf("database schema version %d is newer than supported version %d", version, len(entries))
	}
	if version < 0 {
		return false, fmt.Errorf("invalid database schema version %d", version)
	}
	if version == 0 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
            version INTEGER PRIMARY KEY CHECK (version > 0),
            sha256 TEXT NOT NULL
        )`); err != nil {
			return false, err
		}
	}
	if err := verifyMigrations(ctx, tx, files, entries, version); err != nil {
		return false, err
	}
	if version == len(entries) {
		return true, nil
	}
	name := "migrations/" + entries[version].Name()
	data, err := fs.ReadFile(files, name)
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, string(data)); err != nil {
		return false, fmt.Errorf("migration %s: %w", name, err)
	}
	if err := foreignKeyCheck(ctx, tx); err != nil {
		return false, fmt.Errorf("migration %s: %w", name, err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version,sha256) VALUES(?,?)", version+1, fmt.Sprintf("%x", sha256.Sum256(data))); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "PRAGMA user_version="+strconv.Itoa(version+1)); err != nil {
		return false, err
	}
	return false, nil
}

func verifyMigrations(ctx context.Context, tx *sql.Tx, files fs.FS, entries []fs.DirEntry, version int) error {
	rows, err := tx.QueryContext(ctx, "SELECT version,sha256 FROM schema_migrations ORDER BY version")
	if err != nil {
		return fmt.Errorf("read recorded migrations for schema version %d: %w", version, err)
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var recorded int
		var checksum string
		if err := rows.Scan(&recorded, &checksum); err != nil {
			return err
		}
		count++
		if recorded != count || recorded > version {
			return fmt.Errorf("recorded migration version %d is inconsistent with schema version %d", recorded, version)
		}
		data, err := fs.ReadFile(files, "migrations/"+entries[recorded-1].Name())
		if err != nil {
			return err
		}
		if want := fmt.Sprintf("%x", sha256.Sum256(data)); checksum != want {
			return fmt.Errorf("migration %d checksum differs: recorded %s, embedded %s", recorded, checksum, want)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != version {
		return fmt.Errorf("schema version %d requires %d migration records, found %d", version, version, count)
	}
	return nil
}

func foreignKeyCheck(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		var table, parent string
		var rowID any
		var foreignKey int
		if err := rows.Scan(&table, &rowID, &parent, &foreignKey); err != nil {
			return err
		}
		return fmt.Errorf("foreign key check failed: table %s row %v references %s (key %d)", table, rowID, parent, foreignKey)
	}
	return rows.Err()
}

func (s *Store) validateSchema(ctx context.Context) error {
	// Migration records establish provenance, but a manually dropped table must
	// also be refused instead of leaving a partially usable coordinator store.
	for _, query := range []string{
		"SELECT id,name,created FROM users LIMIT 0",
		"SELECT project,user,role,added FROM project_members LIMIT 0",
		"SELECT id,name,source_path,created FROM projects LIMIT 0",
		"SELECT id,project,created_by,objective,acceptance_criteria,state,revision,created,updated FROM tasks LIMIT 0",
		"SELECT id,task,actor,backend,model,effort,executor,ownership_generation,engine_sha256,run_id,native_session,state,started,ended,mode FROM attempts LIMIT 0",
		"SELECT id,generation FROM coordinator WHERE id=1",
		"SELECT attempt,seq,time,kind,payload FROM events LIMIT 0",
		"SELECT user,key,request_hash,response,created,project FROM idempotency LIMIT 0",
		"SELECT hash,size,origin,created FROM artifacts LIMIT 0",
		"SELECT project,canonical_path,common_dir,fingerprint,imported,import_root FROM project_sources LIMIT 0",
		"SELECT id,project,base_commit,fingerprint,staged_patch,unstaged_patch,created_by,created FROM source_snapshots LIMIT 0",
		"SELECT snapshot,path,mode,artifact FROM snapshot_untracked LIMIT 0",
		"SELECT snapshot,checks_json FROM tasks LIMIT 0",
		"SELECT attempt,project,task,snapshot,base_commit,branch,path,manifest_version,manifest_hash,executor,policy,created,tested_commit FROM workspaces LIMIT 0",
		"SELECT project,sha256,updated FROM clone_configs LIMIT 0",
		"SELECT project,attempt,run_id,admin_name,created FROM check_worktrees LIMIT 0",
		"SELECT id,project,snapshot,definition_hash,definition_json,tested_commit,bound_commit,state,exit_code,output_artifact,output_size,output_truncated,env_keys,duration_ms,started_at,ended_at FROM check_baselines LIMIT 0",
		"SELECT refines FROM attempts LIMIT 0",
		"SELECT imported_commit,removed FROM workspaces LIMIT 0",
		"SELECT id,task,attempt,author,body,created FROM findings LIMIT 0",
		"SELECT id,task,attempt,reviewer,decision,reviewed_commit,ownership_generation,checks_json,created FROM reviews LIMIT 0",
		"SELECT id,task,attempt,ord,name,definition_hash,definition_json,tested_commit,bound_commit,state,exit_code,output_artifact,output_size,output_truncated,baseline_id,env_keys,duration_ms,started_at,ended_at FROM check_results LIMIT 0",
		"SELECT attempt,scanned_commit,rules_version,scan_json,created FROM secret_scans LIMIT 0",
		"SELECT project,path,path_raw,rule,reason,author,created FROM secret_allowlist LIMIT 0",
		"SELECT secrets_json FROM reviews LIMIT 0",
		"SELECT refused FROM check_worktrees LIMIT 0",
		"SELECT hash,origin FROM artifact_refs LIMIT 0",
		"SELECT disabled,password_allowed,webauthn_handle FROM users LIMIT 0",
		"SELECT id,user,kind,name,credential_id,public_key,sign_count,aaguid,flags,transports,password_hash,created,last_used FROM credentials LIMIT 0",
		"SELECT id,token_hash,user,credential,created,last_used,address FROM sessions LIMIT 0",
		"SELECT code_hash,user,created,expires,used FROM enrollment_codes LIMIT 0",
		"SELECT id,path,label,created FROM import_roots LIMIT 0",
		"SELECT root,user,granted FROM import_root_grants LIMIT 0",
		"SELECT default_mode FROM projects LIMIT 0",
		"SELECT id,attempt,task_revision,snapshot,backend,mode,workspace,policy_version,generation,decision,decided_by,decided,expires,idempotency_key FROM permission_decisions LIMIT 0",
		"SELECT id,host,zone_id,record_name,txt_value,order_url,record_id,state,created_at,closed_at,cleanup_attempts,next_cleanup_at FROM acme_challenge_intents LIMIT 0",
		"SELECT usage_json FROM attempts LIMIT 0",
	} {
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			return fmt.Errorf("invalid store schema: %w", err)
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}

// Scope gates fresh mutations and cached replies on the target's current authorization.
type Scope struct {
	ProjectID    string
	ImportRootID string
}

// Do commits a callback's writes and its response atomically. When scope is
// non-nil, membership or the root grant is checked before reading the cache or
// running fn. Use nil only for requests touching no project, such as creating a
// user or project. Repeats with the same user, key and hash return the original
// bytes without running fn, provided the user is still authorized. The callback must be
// short and have no effect outside the transaction. Use only tx for database
// work, including transitions and events; do not call Store mutation methods.
// ErrWriterBusy means BEGIN IMMEDIATE could not get the writer lock. Neither
// the callback nor the idempotency lookup ran. A callback error rolls back
// both writes and the key.
func (s *Store) Do(ctx context.Context, userID, key, requestHash string, scope *Scope, fn func(*Tx) ([]byte, error)) ([]byte, error) {
	if key == "" || requestHash == "" {
		return nil, errors.New("idempotency key and request hash must be nonempty")
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	checkProject := scope != nil && (scope.ImportRootID == "" || scope.ProjectID != "")
	if scope != nil && scope.ImportRootID != "" {
		if _, err := grantedRootPath(ctx, tx, userID, scope.ImportRootID); err != nil {
			return nil, err
		}
	}
	if checkProject {
		if err := requireMember(ctx, tx, userID, scope.ProjectID); err != nil {
			return nil, err
		}
	}
	var hash string
	var response []byte
	var cachedProject sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT request_hash,response,project FROM idempotency WHERE user=? AND key=?", userID, key).Scan(&hash, &response, &cachedProject)
	if err == nil {
		if hash != requestHash || cachedProject.Valid != checkProject || (checkProject && cachedProject.String != scope.ProjectID) {
			return nil, ErrIdempotencyConflict
		}
		return response, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	response, err = fn(&Tx{tx: tx, userID: userID})
	if err != nil {
		return nil, err
	}
	if response == nil {
		response = []byte{}
	}
	var project any
	if checkProject {
		project = scope.ProjectID
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO idempotency(user,key,request_hash,response,created,project) VALUES(?,?,?,?,?,?)", userID, key, requestHash, response, now(), project); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return response, nil
}

// Backup uses SQLite's live, consistent snapshot, syncs it, and publishes it
// without replacing a destination. destPath must be an absolute filesystem path,
// not a file: URI, must not already exist and must not lie inside a backup
// staging directory. The snapshot is written in the private staging directory
// next to destPath, under its lock, which serialises backups into one directory
// across stores and processes and lets each sweep the temporaries a crashed one
// left there. An error wrapping ErrPublishedWithWarning means the backup is
// complete at destPath although a step after publishing it, or the cleanup
// around it, failed; a retry would report an existing destination. On Windows a
// published backup keeps the staging directory's owner-only ACL, and a
// destination reached through a junction is not supported. On Unix the
// destination's directory is resolved once and the backup works only there; a
// directory another user could rename entries in, or one below such a
// directory, is refused. Permission bits do not show POSIX or macOS ACLs, so a
// directory whose ACL lets another user write to it is not detected. On Linux
// NFS, flock becomes a per-process POSIX lock, so two backups in one process do
// not exclude each other. Some FUSE and SMB mounts refuse flock, and there a
// backup fails rather than running unlocked.
func (s *Store) Backup(ctx context.Context, destPath string) (err error) {
	if strings.HasPrefix(strings.ToLower(destPath), "file:") || !filepath.IsAbs(destPath) {
		return errors.New("backup destination must be an absolute filesystem path, not a file: URI")
	}
	if insideBackupStaging(destPath) {
		return errors.New("backup destination is inside a backup staging directory")
	}
	if _, err := os.Lstat(destPath); err == nil {
		return fmt.Errorf("backup destination exists: %w", os.ErrExist)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check backup destination: %w", err)
	}
	dir, err := checkBackupDestination(filepath.Dir(destPath))
	if err != nil {
		return err
	}
	destPath = filepath.Join(dir, filepath.Base(destPath))
	// A link on the given path can still lead into a staging directory.
	if insideBackupStaging(destPath) {
		return errors.New("backup destination is inside a backup staging directory")
	}
	staging, checked, err := prepareBackupStaging(dir)
	if err != nil {
		return fmt.Errorf("prepare backup staging directory: %w", err)
	}
	if beforeBackupLock != nil {
		beforeBackupLock(staging)
	}
	lock, unlock, err := lockBackupStaging(ctx, staging)
	if err != nil {
		return err
	}
	defer func() { err = withCleanup(err, unlock(), "release backup lock") }()
	if err := checkBackupStaging(staging, checked, lock); err != nil {
		return err
	}
	sweepErr := sweepStaleBackupTemps(staging)
	defer func() { err = withCleanup(err, sweepErr, "sweep stale backup temporaries") }()
	file, err := os.CreateTemp(staging, backupTempPattern)
	if err != nil {
		return fmt.Errorf("create backup temporary file: %w", err)
	}
	tmpPath := file.Name()
	defer func() {
		if removeErr := os.Remove(tmpPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove backup temporary file: %w", removeErr))
		}
	}()
	if err := file.Close(); err != nil {
		return fmt.Errorf("close backup temporary file: %w", err)
	}
	if afterBackupStaged != nil {
		afterBackupStaged(tmpPath)
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", tmpPath); err != nil {
		return fmt.Errorf("vacuum backup: %w", err)
	}
	return finishBackup(tmpPath, destPath, osBackupFS())
}

type backupFile interface {
	Sync() error
	Close() error
}

// backupFS is the filesystem seam of finishBackup; tests inject faults through
// it instead of filling a disk.
type backupFS struct {
	open    func(string) (backupFile, error)
	publish func(tmpPath, destPath string) error
	remove  func(string) error
	syncDir func(string) error
}

func osBackupFS() backupFS {
	return backupFS{
		open:    func(path string) (backupFile, error) { return os.OpenFile(path, os.O_RDWR, 0) },
		publish: publishBackupNoReplace,
		remove:  os.Remove,
		syncDir: syncBackupDirectory,
	}
}

// finishBackup syncs the snapshot at tmpPath and publishes it at destPath
// without replacing an existing file. Once published, a failure is reported
// under ErrPublishedWithWarning: the backup is complete.
func finishBackup(tmpPath, destPath string, fs backupFS) (err error) {
	published := false
	defer func() {
		if published {
			return
		}
		if removeErr := fs.remove(tmpPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove backup temporary file: %w", removeErr))
		}
	}()
	file, err := fs.open(tmpPath)
	if err != nil {
		return fmt.Errorf("open backup for sync: %w", err)
	}
	err = file.Sync()
	closeErr := file.Close()
	if err != nil {
		return fmt.Errorf("sync backup: %w", err)
	}
	if closeErr != nil {
		return closeErr
	}
	if err := fs.publish(tmpPath, destPath); err != nil {
		if _, statErr := os.Lstat(destPath); statErr == nil {
			return fmt.Errorf("backup destination exists: %w", os.ErrExist)
		}
		return fmt.Errorf("publish backup: %w", err)
	}
	published = true
	if err := fs.remove(tmpPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: remove backup temporary file after publish: %w", ErrPublishedWithWarning, err)
	}
	if err := fs.syncDir(filepath.Dir(destPath)); err != nil {
		return fmt.Errorf("%w: sync backup directory: %w", ErrPublishedWithWarning, err)
	}
	return nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

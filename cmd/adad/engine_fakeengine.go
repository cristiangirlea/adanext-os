//go:build fakeengine

package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// testEngineFlag lets the end-to-end test build (scripts/test-e2e.sh, -tags=fakeengine) run its
// fake engine: there -engine-sha256 names the expected hash. No release build sets the tag.
const testEngineFlag = true

// testControl lets a test hold one path and see which event streams are open, through the
// directory ADANEXT_TEST_CONTROL names: a request whose path is the text of its "hold" file waits
// until the file goes, writing that path to a "held" file while it waits, and every open stream
// has a "stream-" file.
func testControl(h http.Handler) http.Handler {
	dir := os.Getenv("ADANEXT_TEST_CONTROL")
	if dir == "" {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for marked := false; ; marked = true {
			held, err := os.ReadFile(filepath.Join(dir, "hold"))
			if err != nil || string(held) != r.URL.Path {
				break
			}
			if !marked {
				if err := os.WriteFile(filepath.Join(dir, "held"), held, 0o600); err != nil {
					http.Error(w, "test control", http.StatusInternalServerError)
					return
				}
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
		if strings.HasSuffix(r.URL.Path, "/events") {
			f, err := os.CreateTemp(dir, "stream-")
			if err != nil {
				http.Error(w, "test control", http.StatusInternalServerError)
				return
			}
			f.Close()
			defer os.Remove(f.Name())
		}
		h.ServeHTTP(w, r)
	})
}

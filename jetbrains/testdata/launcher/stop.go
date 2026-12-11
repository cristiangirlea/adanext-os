package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cristiangirlea/ada-os/internal/ipc"
)

func stop() error {
	cfg := ipc.Config{StateDir: os.Getenv("ADANEXT_STATE_DIR"), Name: os.Getenv("ADANEXT_NAME")}
	if cfg.StateDir == "" || cfg.Name == "" {
		return fmt.Errorf("fixture state directory and name are required")
	}
	if _, err := os.Stat(cfg.StateDir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return ipc.Dial(ctx, cfg)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	deadline := time.Now().Add(20 * time.Second)
	stopping := false
	for time.Now().Before(deadline) {
		lock, err := ipc.Acquire(cfg)
		if err == nil {
			return lock.Release()
		}
		var running *ipc.AlreadyRunningError
		if !errors.As(err, &running) {
			return err
		}
		if !stopping {
			req, err := http.NewRequest(http.MethodPost, "http://ipc/v1/coordinator/stop", strings.NewReader(`{"others":0}`))
			if err != nil {
				return err
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", "jetbrains-fixture-stop")
			if response, err := client.Do(req); err == nil {
				response.Body.Close()
				stopping = response.StatusCode == http.StatusAccepted
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("coordinator still holds the fixture lock in %s", cfg.StateDir)
}

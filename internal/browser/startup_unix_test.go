//go:build darwin || linux

package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStartReapsChromiumWhenDevToolsDiscoveryFails(t *testing.T) {
	pidFile := configureChromiumStub(t, "ws://%invalid")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, startErr := Start(ctx)
	if s != nil {
		defer s.Close()
	}
	assertChromiumReaped(t, chromiumStubPID(t, pidFile))
	if startErr == nil || !strings.Contains(startErr.Error(), "parse DevTools URL") {
		t.Fatalf("unexpected startup error: %v", startErr)
	}
}

func TestStartCancellationClosesPendingUpgradeAndReapsChromium(t *testing.T) {
	upgrading := make(chan struct{})
	peerClosed := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/list":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"type": "page", "webSocketDebuggerUrl": "ws://" + r.Host + "/cdp"}})
		case "/cdp":
			close(upgrading)
			select {
			case <-r.Context().Done():
				close(peerClosed)
			case <-release:
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	defer close(release)
	pidFile := configureChromiumStub(t, "ws://"+strings.TrimPrefix(server.URL, "http://")+"/devtools/browser/test")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		s, err := Start(ctx)
		if s != nil {
			_ = s.Close()
		}
		result <- err
	}()
	wait, stopWait := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopWait()
	select {
	case <-upgrading:
	case <-wait.Done():
		t.Fatal("Chromium never started upgrading the connection")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("startup returned %v, want cancellation", err)
		}
	case <-wait.Done():
		t.Fatal("startup blocked after cancellation")
	}
	select {
	case <-peerClosed:
	case <-wait.Done():
		t.Fatal("cancellation did not close the upgrade socket")
	}
	assertChromiumReaped(t, chromiumStubPID(t, pidFile))
}

func TestStartReleasesDiscoveryLogAndKeepsSessionUntilClose(t *testing.T) {
	wsURL := "ws://" + startFakeWSServer(t) + "/cdp"
	targets := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]string{{"type": "page", "webSocketDebuggerUrl": wsURL}})
	}))
	defer targets.Close()
	pidFile := configureChromiumStub(t, "ws://"+strings.TrimPrefix(targets.URL, "http://")+"/devtools/browser/test")
	probe := pidFile + ".probe"
	t.Setenv("GG_TEST_BROWSER_LIFETIME_PROBE", probe)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	s, err := Start(ctx)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if log, ok := s.cmd.Stderr.(*os.File); ok {
		if _, err := log.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("parent still holds the Chromium discovery log: %v", err)
		}
	}
	shotCtx, cancelShot := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShot()
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	assertChromiumAcknowledgesProbe(t, shotCtx, probe+".ack")
	image, err := s.Screenshot(shotCtx)
	if err != nil || string(image) != "fake-png-bytes" {
		t.Fatalf("screenshot after startup cancellation = %q, %v", image, err)
	}
	pid := s.cmd.Process.Pid
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	assertChromiumReaped(t, pid)
	if _, err := os.Stat(s.profileDir); !os.IsNotExist(err) {
		t.Fatalf("temporary browser profile still exists after close: %v", err)
	}
}

func configureChromiumStub(t *testing.T, endpoint string) string {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "chromium")
	pidFile := filepath.Join(dir, "pid")
	script := `#!/bin/sh
printf '%s\n' "$$" > "$GG_TEST_BROWSER_PID_FILE"
printf 'DevTools listening on %s\n' "$GG_TEST_BROWSER_DEVTOOLS_URL" >&2
if [ -n "$GG_TEST_BROWSER_LIFETIME_PROBE" ]; then
    while [ ! -f "$GG_TEST_BROWSER_LIFETIME_PROBE" ]; do sleep 0.02; done
    sleep 0.1
    : > "$GG_TEST_BROWSER_LIFETIME_PROBE.ack"
fi
exec sleep 30
`
	if err := os.WriteFile(binary, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GG_CHROMIUM", binary)
	t.Setenv("GG_TEST_BROWSER_PID_FILE", pidFile)
	t.Setenv("GG_TEST_BROWSER_DEVTOOLS_URL", endpoint)
	t.Setenv("GG_TEST_BROWSER_LIFETIME_PROBE", "")
	return pidFile
}

func chromiumStubPID(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		t.Fatalf("invalid Chromium PID %q", raw)
	}
	return pid
}

func assertChromiumAcknowledgesProbe(t *testing.T, ctx context.Context, path string) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("Chromium did not acknowledge the probe after startup cancellation")
		}
	}
}

func assertChromiumReaped(t *testing.T, pid int) {
	t.Helper()
	var status syscall.WaitStatus
	waited, waitErr := syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
	if waitErr == nil && waited == 0 {
		// Ensure a failing implementation also leaves no child behind.
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_, _ = syscall.Wait4(pid, &status, 0, nil)
	}
	if !errors.Is(waitErr, syscall.ECHILD) {
		t.Fatalf("Chromium was not reaped: wait=%d, error=%v", waited, waitErr)
	}
}

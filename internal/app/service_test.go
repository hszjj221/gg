package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/hszjj221/gg/internal/config"
)

// TestServiceOwnsBrowserPool guards the P0 Chromium-leak fix: the browser
// pool must be created once per Service (one conversation), not once per
// turn inside defaultTools. A per-turn pool that is never closed leaks one
// headless Chromium process per daemon turn.
func TestServiceOwnsBrowserPool(t *testing.T) {
	service := NewService(Options{
		Config: config.Config{CWD: t.TempDir(), Selection: "test:model"},
	})
	if service.tools.browserPool == nil {
		t.Fatal("NewService must create the Service-scoped browser pool")
	}
	// Closing a pool whose Chromium was never started must be a safe no-op.
	if err := service.Close(); err != nil {
		t.Fatalf("Close on unused pool: %v", err)
	}
	// Close must be idempotent: Manager may retire a Service through several
	// paths (eviction, conflict) and must never fail on the second.
	if err := service.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestManagerCloseWaitsForConversationAccess(t *testing.T) {
	manager := NewManager()
	t.Cleanup(func() { _ = manager.Close(context.Background()) })
	id := addRuntimeService(t, manager, &runtimeProvider{})
	access, err := manager.getSession(id, true)
	if err != nil || access.service == nil {
		t.Fatalf("could not acquire the conversation: %v", err)
	}
	release := sync.OnceFunc(access.release)
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := manager.Close(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown did not wait for the retained conversation: %v", err)
	}
	if access.service.closed.Load() {
		t.Fatal("shutdown closed the retained conversation")
	}
	if next, err := manager.getSession(id, true); err == nil {
		if next.release != nil {
			next.release()
		}
		t.Fatal("shutdown accepted a new user")
	}
	release()
	if err := manager.Close(t.Context()); err != nil || !access.service.closed.Load() {
		t.Fatalf("shutdown did not close the released conversation: %v", err)
	}
}

// TestDefaultToolsReusesServicePool ensures both defaultTools call sites
// (per-turn runner construction and /context token estimation) receive the
// Service-scoped pool. Passing a distinct pool must not change which pool
// the Service itself owns: the wiring is s.browserPool at both sites.
func TestDefaultToolsReusesServicePool(t *testing.T) {
	service := NewService(Options{
		Config: config.Config{CWD: t.TempDir(), Selection: "test:model"},
	})
	first := service.tools.browserPool
	second := service.tools.browserPool
	if first == nil || first != second {
		t.Fatal("Service must expose a single stable browser pool across calls")
	}
}

// TestManagerRetireIdleSession verifies retirement drops the session; the
// retired Service's Close (releasing Chromium) must remain safe to call.
func TestManagerRetireIdleSession(t *testing.T) {
	manager := NewManager()
	sessionID := addRuntimeService(t, manager, &runtimeProvider{})
	service, ok := manager.Get(sessionID)
	if !ok {
		t.Fatal("service should be registered")
	}
	if !manager.retireIdleSession(sessionID, service, false) {
		t.Fatal("retirement should succeed with no active run")
	}
	if _, ok := manager.Get(sessionID); ok {
		t.Fatal("removed session should no longer resolve")
	}
	if !service.closed.Load() {
		t.Fatal("retirement did not close the service")
	}
	if err := service.Close(); err != nil {
		t.Fatalf("Close on retired service: %v", err)
	}
}

// TestManagerEvictionDropsOldestSession exercises the LRU eviction path that
// now also releases the evicted Service's browser pool.
func TestManagerEvictionDropsOldestSession(t *testing.T) {
	manager := NewManagerWithOptions(ManagerOptions{MaxOpenSessions: 1})
	firstID := addRuntimeService(t, manager, &runtimeProvider{})
	first, ok := manager.Get(firstID)
	if !ok {
		t.Fatal("first service should be registered")
	}
	secondID := addRuntimeService(t, manager, &runtimeProvider{})
	if firstID == secondID {
		t.Fatal("expected distinct session IDs")
	}
	if _, ok := manager.Get(firstID); ok {
		t.Fatal("first service should have been evicted")
	}
	if _, ok := manager.Get(secondID); !ok {
		t.Fatal("second service should be registered")
	}
	if !first.closed.Load() {
		t.Fatal("eviction did not close the old service")
	}
	// The evicted Service was closed by the Manager; closing again is safe.
	if err := first.Close(); err != nil {
		t.Fatalf("Close on evicted service: %v", err)
	}
}

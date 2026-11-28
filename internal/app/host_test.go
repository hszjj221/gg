package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/config"
	"github.com/hszjj221/gg/internal/session"
	"github.com/hszjj221/gg/internal/workspace"
)

func TestWorkspaceForkCreatesIndependentOpenSession(t *testing.T) {
	rt, root := runtimeForTest(t)
	source, err := rt.CreateSession("source")
	if err != nil {
		t.Fatal(err)
	}
	run, err := rt.StartTurn(context.Background(), source.SessionID, "question", false)
	if err != nil {
		t.Fatal(err)
	}
	waitForRun(t, run, nil)
	source, err = rt.Snapshot(source.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.TreeItems) < 2 {
		t.Fatalf("missing conversation tree: %+v", source.TreeItems)
	}
	update, err := rt.SessionAction(source.SessionID, SessionActionFork, source.TreeItems[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if update.SessionID == source.SessionID || update.Draft != "question" {
		t.Fatalf("fork did not create an independent session: %+v", update)
	}
	unchanged, err := rt.Snapshot(source.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.SessionID != source.SessionID || len(unchanged.Messages) != len(source.Messages) {
		t.Fatalf("fork mutated source session: before=%+v after=%+v", source, unchanged)
	}
	child, err := rt.Snapshot(update.SessionID)
	if err != nil || child.SessionID != update.SessionID {
		t.Fatalf("forked session was not registered: child=%+v err=%v", child, err)
	}
	data, err := json.Marshal(child)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), root) || strings.Contains(string(data), "sessionPath") {
		t.Fatalf("public snapshot leaked a filesystem path: %s", data)
	}
}

func TestWorkspaceListsAndRenamesSessions(t *testing.T) {
	rt, _ := runtimeForTest(t)
	snapshot, err := rt.CreateSession("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RenameSession(snapshot.SessionID, "renamed"); err != nil {
		t.Fatal(err)
	}
	items, err := rt.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != snapshot.SessionID || items[0].Name != "renamed" {
		t.Fatalf("unexpected session list: %+v", items)
	}
}

func TestWorkspaceNewSessionUsesJSONArrayCollections(t *testing.T) {
	rt, _ := runtimeForTest(t)
	snapshot, err := rt.CreateSession("")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Messages == nil || snapshot.TreeItems == nil {
		t.Fatalf("new snapshot collections must be non-nil: %+v", snapshot)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"messages":[]`) || !strings.Contains(string(data), `"treeItems":[]`) {
		t.Fatalf("new snapshot must encode empty collections as arrays: %s", data)
	}
}

func TestWorkspaceInvalidatesSessionAfterExternalWriteConflict(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	repository := session.NewFileRepository(filepath.Join(root, "sessions"))
	registry := testRegistry(t)
	newRuntime := func() *Runtime {
		rt, err := NewRuntime(RuntimeOptions{
			Config:            config.Config{CWD: cwd, Selection: "test:model"},
			ProviderFactory:   func(config.Config) agent.Provider { return &runtimeProvider{} },
			WorkspaceRegistry: registry,
			NoSkills:          true,
			Repository:        repository,
		})
		if err != nil {
			t.Fatal(err)
		}
		return rt
	}
	first := newRuntime()
	created, err := first.CreateSession("initial")
	if err != nil {
		t.Fatal(err)
	}
	second := newRuntime()
	if _, err := second.OpenSession(created.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := first.RenameSession(created.SessionID, "external"); err != nil {
		t.Fatal(err)
	}
	_, err = second.RenameSession(created.SessionID, "stale")
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Code != ErrorSessionConflict || !appErr.Retryable {
		t.Fatalf("unexpected conflict: %#v", err)
	}
	reloaded, err := second.Snapshot(created.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SessionName != "external" {
		t.Fatalf("stale service was not reopened: %+v", reloaded)
	}
}

func TestRenameRetainsSessionUntilConflictInvalidatesIt(t *testing.T) {
	rt, _ := runtimeForTest(t)
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	st, err := rt.getState(rt.DefaultWorkspace().ID)
	if err != nil {
		t.Fatal(err)
	}
	st.manager.options.MaxOpenSessions = 1
	created, err := rt.CreateSession("initial")
	if err != nil {
		t.Fatal(err)
	}
	stale, ok := st.manager.Get(created.SessionID)
	if !ok {
		t.Fatal("new session missing from cache")
	}
	external, err := rt.repository.OpenForCWD(st.ws.Root, created.SessionID, session.OpenByID)
	if err != nil {
		t.Fatal(err)
	}
	if err := external.Store.AppendName("external rename"); err != nil {
		t.Fatal(err)
	}

	// Block the rename after its cache lookup while another session is inserted.
	lookedUp := make(chan struct{})
	notifyLookup := sync.OnceFunc(func() { close(lookedUp) })
	st.manager.options.Clock = func() time.Time {
		notifyLookup()
		return time.Now()
	}
	stale.mu.Lock()
	unlock := sync.OnceFunc(stale.mu.Unlock)
	defer unlock()
	failure := make(chan error, 1)
	go func() {
		_, err := rt.RenameSession(created.SessionID, "stale rename")
		failure <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case <-lookedUp:
	case <-ctx.Done():
		t.Fatal("rename did not look up the cached session")
	}
	if _, err := rt.CreateSession("concurrent insertion"); err != nil {
		t.Fatal(err)
	}
	if current, ok := st.manager.Get(created.SessionID); !ok || current != stale || stale.closed.Load() {
		t.Fatal("capacity eviction removed a conversation in use")
	}
	unlock()
	var writeErr error
	select {
	case writeErr = <-failure:
		var appErr *AppError
		if !errors.As(writeErr, &appErr) || appErr.Code != ErrorSessionConflict || !appErr.Retryable {
			t.Fatalf("unexpected rename error: %v", writeErr)
		}
	case <-ctx.Done():
		t.Fatal("rename did not return")
	}
	if !stale.closed.Load() {
		t.Fatal("retired session still open after its last user returned")
	}
	reopened, err := rt.OpenSession(created.SessionID)
	if err != nil || reopened.SessionName != "external rename" {
		t.Fatalf("reopened session = %+v, error = %v", reopened, err)
	}
	fresh, ok := st.manager.Get(created.SessionID)
	if !ok || fresh == stale {
		t.Fatal("session was not reopened as a new service")
	}
	// A late conflict for the old instance must not retire the replacement.
	_ = st.manager.sessionWriteError(created.SessionID, stale, writeErr)
	if current, ok := st.manager.Get(created.SessionID); !ok || current != fresh {
		t.Fatal("the stale write evicted the reopened service")
	}
}

func TestTurnAdmissionKeepsColdOpenedSessionDuringEviction(t *testing.T) {
	rt, _ := runtimeForTest(t)
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	st, err := rt.getState(rt.DefaultWorkspace().ID)
	if err != nil {
		t.Fatal(err)
	}
	st.manager.options.MaxOpenSessions = 1
	target, err := rt.CreateSession("cold target")
	if err != nil {
		t.Fatal(err)
	}
	idle, err := rt.CreateSession("old cached session")
	if err != nil {
		t.Fatal(err)
	}
	old, ok := st.manager.Get(idle.SessionID)
	if !ok {
		t.Fatal("old session missing from cache")
	}
	closing, unblock, closed := make(chan struct{}), make(chan struct{}), make(chan struct{})
	finishClose := sync.OnceFunc(func() { close(unblock) })
	defer finishClose()
	go func() {
		old.closeOnce.Do(func() {
			close(closing)
			<-unblock
			old.closed.Store(true)
			old.closeErr = old.tools.Close()
		})
		close(closed)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case <-closing:
	case <-ctx.Done():
		t.Fatal("cleanup barrier did not start")
	}
	result := make(chan error, 1)
	go func() {
		run, err := rt.StartTurn(ctx, target.SessionID, "Cold turn", false)
		if err == nil {
			_, err = run.Await(ctx)
		}
		result <- err
	}()
	check := time.NewTicker(time.Millisecond)
	defer check.Stop()
	for {
		if _, ok := st.manager.Get(target.SessionID); ok {
			break
		}
		select {
		case <-check.C:
		case <-ctx.Done():
			t.Fatal("the target was never loaded")
		}
	}
	if _, err := rt.CreateSession("concurrent creation"); err != nil {
		t.Fatal(err)
	}
	finishClose()
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("test cleanup did not finish")
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("cold turn could not use its loaded conversation: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("the cold turn did not finish")
	}
}

func TestConflictedSessionClosesAfterTheLastAccessEnds(t *testing.T) {
	rt, _ := runtimeForTest(t)
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	created, err := rt.CreateSession("initial")
	if err != nil {
		t.Fatal(err)
	}
	st, access, err := rt.useSession(created.SessionID, "")
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(access.release)
	defer release()
	external, err := rt.repository.OpenForCWD(st.ws.Root, created.SessionID, session.OpenByID)
	if err != nil {
		t.Fatal(err)
	}
	if err := external.Store.AppendName("externally updated"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RenameSession(created.SessionID, "outdated"); !errors.Is(err, session.ErrConflict) {
		t.Fatalf("rename returned %v, want session conflict", err)
	}
	if access.service.closed.Load() {
		t.Fatal("conflict closed a conversation that still had a user")
	}
	if opened, err := rt.OpenSession(created.SessionID); err != nil || opened.SessionName != "externally updated" {
		t.Fatalf("could not reopen the fresh conversation: %+v, %v", opened, err)
	}
	release()
	if !access.service.closed.Load() {
		t.Fatal("last release did not close the old conversation")
	}
	if fresh, ok := st.manager.Get(created.SessionID); !ok || fresh == access.service || fresh.closed.Load() {
		t.Fatal("last release closed or evicted the replacement conversation")
	}
}

func TestTransientLockKeepsAcceptedWritesOnTheSameInstance(t *testing.T) {
	rt, _ := runtimeForTest(t)
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	created, err := rt.CreateSession("initial")
	if err != nil {
		t.Fatal(err)
	}
	st, accepted, err := rt.useSession(created.SessionID, "")
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(accepted.release)
	defer release()
	external, err := rt.repository.OpenForCWD(st.ws.Root, created.SessionID, session.OpenByID)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := external.Store.AcquireTurnLease()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := rt.SessionAction(created.SessionID, SessionActionClone, ""); !errors.Is(err, session.ErrLocked) {
		t.Fatalf("clone returned %v, want active external lock", err)
	}
	unlock()
	if _, next, err := rt.useSession(created.SessionID, ""); !errors.Is(err, session.ErrLocked) {
		if next.release != nil {
			next.release()
		}
		t.Fatalf("a retiring conversation accepted another operation: %v", err)
	}
	if _, err := rt.OpenSession(created.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := accepted.service.RenameSession("accepted write"); err != nil {
		t.Fatal(err)
	}
	release()
	if !accepted.service.closed.Load() {
		t.Fatal("last accepted user did not close the retiring conversation")
	}
	if opened, err := rt.OpenSession(created.SessionID); err != nil || opened.SessionName != "accepted write" {
		t.Fatalf("fresh snapshot missed successful write: %+v, %v", opened, err)
	}
}

func TestSteerDoesNotImmediatelyEvictItsQueuedMessage(t *testing.T) {
	rt, _ := runtimeForTest(t)
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	st, err := rt.getState(rt.DefaultWorkspace().ID)
	if err != nil {
		t.Fatal(err)
	}
	st.manager.options.MaxOpenSessions = 1
	provider := reviewBlockingProvider{started: make(chan struct{})}
	rt.providerFactory = func(config.Config) agent.Provider { return provider }
	idle, err := rt.CreateSession("cold session")
	if err != nil {
		t.Fatal(err)
	}
	active, err := rt.CreateSession("active session")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := rt.StartTurn(ctx, active.SessionID, "Run until canceled", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.started:
	case <-ctx.Done():
		t.Fatal("active session did not start its turn")
	}
	if err := rt.Steer(idle.SessionID, "preserve this message", false); err != nil {
		t.Fatal(err)
	}
	service, ok := st.manager.Get(idle.SessionID)
	if !ok {
		t.Fatal("steering evicted the session that just accepted the message")
	}
	if pending := service.Queue().DrainSteering(); len(pending) != 1 || pending[0].Content != "preserve this message" {
		t.Fatalf("steering queue = %+v", pending)
	}
}

func runtimeForTest(t *testing.T) (*Runtime, string) {
	t.Helper()
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	provider := &runtimeProvider{}
	rt, err := NewRuntime(RuntimeOptions{
		Config:            config.Config{CWD: cwd, Selection: "test:model"},
		ProviderFactory:   func(config.Config) agent.Provider { return provider },
		WorkspaceRegistry: testRegistry(t),
		NoSkills:          true,
		Repository:        session.NewFileRepository(filepath.Join(root, "sessions")),
	})
	if err != nil {
		t.Fatal(err)
	}
	return rt, root
}

// testRegistry builds an empty workspace registry backed by a throwaway
// home directory. NewRuntime registers the configured CWD as the default
// workspace in memory; nothing is persisted.
func testRegistry(t *testing.T) *workspace.Registry {
	t.Helper()
	reg, err := workspace.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

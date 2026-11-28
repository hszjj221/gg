package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hszjj221/gg/internal/agent"
	"github.com/hszjj221/gg/internal/artifact"
	"github.com/hszjj221/gg/internal/config"
	"github.com/hszjj221/gg/internal/library"
	"github.com/hszjj221/gg/internal/session"
)

func testArtifactWorkspace(t *testing.T) (*Runtime, *artifact.Store, *library.Store) {
	t.Helper()
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	astore, err := artifact.Open(filepath.Join(root, "artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	lstore, err := library.Open(filepath.Join(root, "library"))
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(RuntimeOptions{
		Config:            config.Config{CWD: cwd, Selection: "test:model"},
		ProviderFactory:   func(config.Config) agent.Provider { return &runtimeProvider{} },
		WorkspaceRegistry: testRegistry(t),
		NoSkills:          true,
		Repository:        session.NewFileRepository(filepath.Join(root, "sessions")),
		ArtifactStore:     astore,
		LibraryStore:      lstore,
	})
	if err != nil {
		t.Fatal(err)
	}
	return rt, astore, lstore
}

func TestWorkspaceArtifactFlow(t *testing.T) {
	w, astore, collection := testArtifactWorkspace(t)

	a, err := astore.Create("Trip", artifact.TypeMarkdown, "# v1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := astore.AddVersion(a.ID, "# v2"); err != nil {
		t.Fatal(err)
	}

	list, err := w.ListArtifacts()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("list = %+v", list)
	}

	// Unpublished: the reader sees the latest draft.
	view, err := w.GetArtifact(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Version != 2 || view.PublishedVersion != 0 || view.Content != "# v2" {
		t.Fatalf("view = %+v", view)
	}

	res, err := w.PublishArtifact(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.PublishedVersion != 2 || res.LibraryName != "trip.md" {
		t.Fatalf("publish = %+v", res)
	}
	// Library copy landed.
	data, err := os.ReadFile(filepath.Join(collection.Dir(), "trip.md"))
	if err != nil || string(data) != "# v2" {
		t.Fatalf("library copy = %q, err = %v", data, err)
	}
	// Published: the reader sees the published version.
	view, err = w.GetArtifact(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.PublishedVersion != 2 || view.Content != "# v2" {
		t.Fatalf("published view = %+v", view)
	}
	// A newer draft stays visible after publishing: the reader shows the
	// latest version, with the published marker intact.
	if _, err := astore.AddVersion(a.ID, "# v3 draft"); err != nil {
		t.Fatal(err)
	}
	view, err = w.GetArtifact(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Version != 3 || view.PublishedVersion != 2 || view.Content != "# v3 draft" {
		t.Fatalf("draft view = %+v", view)
	}
	// Publishing the draft marks v3 and saves v3's bytes as a new library
	// entry (the v2 copy stays untouched).
	res, err = w.PublishArtifact(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.PublishedVersion != 3 || res.LibraryName != "trip-2.md" {
		t.Fatalf("republish = %+v", res)
	}
	data, err = os.ReadFile(filepath.Join(collection.Dir(), "trip-2.md"))
	if err != nil || string(data) != "# v3 draft" {
		t.Fatalf("library copy after republish = %q, err = %v", data, err)
	}
}

func TestWorkspaceArtifactNotFound(t *testing.T) {
	w, _, _ := testArtifactWorkspace(t)
	if _, err := w.GetArtifact("nope"); !isArtifactNotFound(err) {
		t.Fatalf("get: expected artifact_not_found, got %v", err)
	}
	if _, err := w.PublishArtifact("nope"); !isArtifactNotFound(err) {
		t.Fatalf("publish: expected artifact_not_found, got %v", err)
	}
}

func isArtifactNotFound(err error) bool {
	var appErr *AppError
	return errors.As(err, &appErr) && appErr.Code == ErrorArtifactNotFound
}

func TestWorkspaceArtifactStoreUnavailable(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	w, err := NewRuntime(RuntimeOptions{
		Config:            config.Config{CWD: cwd, Selection: "test:model"},
		ProviderFactory:   func(config.Config) agent.Provider { return &runtimeProvider{} },
		WorkspaceRegistry: testRegistry(t),
		NoSkills:          true,
		Repository:        session.NewFileRepository(filepath.Join(root, "sessions")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.ListArtifacts(); err == nil {
		t.Fatal("expected error without artifact store")
	}
}

func TestRuntimeArtifactToolsShareInjectedStore(t *testing.T) {
	root := t.TempDir()
	injected, err := artifact.Open(filepath.Join(root, "injected"))
	if err != nil {
		t.Fatal(err)
	}
	configured := filepath.Join(root, "configured")
	rt := artifactTurnRuntime(t, configured, injected, nil)
	runArtifactTurn(t, rt)

	list, err := rt.ListArtifacts()
	if err != nil || len(list) != 1 || list[0].Title != "Shared artifact" {
		t.Fatalf("runtime list after tool creation: %+v, %v", list, err)
	}
	view, err := rt.GetArtifact(list[0].ID)
	if err != nil || view.Content != "# Fixture" {
		t.Fatalf("runtime view = %+v, %v", view, err)
	}
	if _, err := os.Stat(configured); !os.IsNotExist(err) {
		t.Fatalf("tool opened the overridden directory: %v", err)
	}
}

func TestRuntimeArtifactStoreRecoversAfterStartupFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "artifacts")
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	rt := artifactTurnRuntime(t, dir, nil, nil)
	if _, err := rt.ListArtifacts(); err == nil || err.Error() != "artifact store is not available" {
		t.Fatalf("unavailable store error = %v", err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if list, err := rt.ListArtifacts(); err != nil || len(list) != 0 {
		t.Fatalf("runtime list after recovery: %+v, %v", list, err)
	}

	runArtifactTurn(t, rt)
	list, err := rt.ListArtifacts()
	if err != nil || len(list) != 1 || list[0].Title != "Shared artifact" {
		t.Fatalf("runtime list after tool creation: %+v, %v", list, err)
	}
}

func artifactTurnRuntime(t *testing.T, dir string, injected *artifact.Store, logger *slog.Logger) *Runtime {
	t.Helper()
	rt, err := NewRuntime(RuntimeOptions{
		Config: config.Config{
			CWD: t.TempDir(), HomeDir: t.TempDir(), Selection: "test:model",
			Artifacts: config.ArtifactConfig{Dir: dir}, NoContextFiles: true,
		},
		ProviderFactory:   func(config.Config) agent.Provider { return artifactTurnProvider{} },
		WorkspaceRegistry: testRegistry(t),
		NoSkills:          true,
		Repository:        session.NewFileRepository(t.TempDir()),
		ArtifactStore:     injected,
		Log:               logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	return rt
}

func runArtifactTurn(t *testing.T, rt *Runtime) {
	t.Helper()
	s, err := rt.CreateSession("artifact fixture")
	if err != nil {
		t.Fatal(err)
	}
	run, err := rt.StartTurnWithApprover(t.Context(), s.SessionID, "Create a fixture", agent.UnattendedApprover{AllowOrdinary: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.Await(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type artifactTurnProvider struct{}

func (artifactTurnProvider) Complete(_ context.Context, req agent.Request, _ func(agent.Event)) (agent.AssistantMessage, error) {
	if req.Messages[len(req.Messages)-1].Role == agent.RoleUser {
		return agent.AssistantMessage{
			Message: agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{
				ID: "artifact-fixture", Name: "artifact_create",
				Arguments: []byte(`{"title":"Shared artifact","type":"markdown","content":"# Fixture"}`),
			}}},
			StopReason: agent.StopReasonToolUse,
		}, nil
	}
	return agent.AssistantMessage{Message: agent.Message{Role: agent.RoleAssistant, Content: "done"}, StopReason: agent.StopReasonEndTurn}, nil
}

func TestRuntimeArtifactStoreFailureDoesNotExposeInjectedPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "injected-artifacts")
	store, err := artifact.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var diagnostics bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&diagnostics, nil))
	rt := artifactTurnRuntime(t, "", store, logger)

	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	runArtifactTurn(t, rt)

	var reason string
	for _, provider := range rt.DegradedProviders() {
		if provider.Name == "artifact" {
			reason = provider.Reason
		}
	}
	if reason != "artifact store is not available" {
		t.Fatalf("public artifact degradation reason = %q", reason)
	}
	if !strings.Contains(diagnostics.String(), dir) {
		t.Fatal("local diagnostics lost the failing artifact path")
	}
}

func TestRuntimeArtifactPublishRecoversWhenLibraryBecomesAvailable(t *testing.T) {
	root := t.TempDir()
	libraryDir := filepath.Join(root, "library")
	if err := os.WriteFile(libraryDir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := artifact.Open(filepath.Join(root, "artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.Create("Recovered", artifact.TypeMarkdown, "# Recovered")
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(RuntimeOptions{
		Config: config.Config{
			CWD: t.TempDir(), Library: config.LibraryConfig{Dir: libraryDir},
		},
		ProviderFactory:   func(config.Config) agent.Provider { return &runtimeProvider{} },
		WorkspaceRegistry: testRegistry(t),
		NoSkills:          true,
		Repository:        session.NewFileRepository(t.TempDir()),
		ArtifactStore:     store,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })

	if _, err := rt.PublishArtifact(a.ID); err == nil || err.Error() != "library store is not available" {
		t.Fatalf("unavailable library error = %v", err)
	}
	if current, err := store.Get(a.ID); err != nil || current.PublishedVersion != 0 {
		t.Fatalf("artifact changed after failed publication: %+v, %v", current, err)
	}
	if err := os.Remove(libraryDir); err != nil {
		t.Fatal(err)
	}
	published, err := rt.PublishArtifact(a.ID)
	if err != nil || published.PublishedVersion != 1 {
		t.Fatalf("publication after recovery: %+v, %v", published, err)
	}
	data, err := os.ReadFile(filepath.Join(libraryDir, published.LibraryName))
	if err != nil || string(data) != "# Recovered" {
		t.Fatalf("published bytes = %q, %v", data, err)
	}
}

func TestRuntimeArtifactPublishPreservesUnindexedLibraryPayload(t *testing.T) {
	rt, artifacts, collection := testArtifactWorkspace(t)
	a, err := artifacts.Create("Report", artifact.TypeMarkdown, "# New report")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := collection.AddBytes("report.md", []byte("original upload"), library.SourceUpload)
	if err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(collection.Dir(), "index.json")
	index, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(indexPath); err != nil {
		t.Fatal(err)
	}
	if result, err := rt.PublishArtifact(a.ID); err == nil || err.Error() != "library store is not available" {
		t.Fatalf("publish with missing index = %+v, %v", result, err)
	}
	data, err := os.ReadFile(filepath.Join(collection.Dir(), entry.Name))
	if err != nil || string(data) != "original upload" {
		t.Fatalf("existing payload = %q, %v", data, err)
	}
	view, err := rt.GetArtifact(a.ID)
	if err != nil || view.PublishedVersion != 0 {
		t.Fatalf("artifact state after failure = %+v, %v", view, err)
	}
	if err := os.WriteFile(indexPath, index, 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := rt.PublishArtifact(a.ID)
	if err != nil || result.PublishedVersion != 1 || result.LibraryName != "report-2.md" {
		t.Fatalf("publish after restoring index = %+v, %v", result, err)
	}
}

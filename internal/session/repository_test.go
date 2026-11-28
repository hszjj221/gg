package session

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/hszjj221/gg/internal/agent"
)

func TestFileRepositoryUsesIDsAtApplicationBoundary(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "project")
	repository := NewFileRepository(filepath.Join(root, "sessions"))
	store, loaded, err := repository.Create(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Header.ID == "" || store.Path() == "" {
		t.Fatalf("created session is incomplete: store=%+v loaded=%+v", store, loaded)
	}
	opened, err := repository.OpenForCWD(cwd, loaded.Header.ID, OpenByID)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Path != store.Path() || opened.Loaded.Header.ID != loaded.Header.ID {
		t.Fatalf("opened wrong session: path=%q header=%+v", opened.Path, opened.Loaded.Header)
	}
	if _, err := repository.OpenForCWD(cwd, store.Path(), OpenByID); err == nil {
		t.Fatal("repository accepted a path at the ID-only boundary")
	}
}

func TestRepositoryTightensManagedSessionDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX file permissions")
	}
	root, cwd := t.TempDir(), t.TempDir()
	dir := CWDDir(root, cwd)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	repo := NewFileRepository(root)
	var sessionID string
	for _, tc := range []struct {
		name string
		open func() (*Store, Loaded, error)
	}{
		{"create", func() (*Store, Loaded, error) { return repo.Create(cwd) }},
		{"by ID", func() (*Store, Loaded, error) {
			opened, err := repo.OpenForCWD(cwd, sessionID, OpenByID)
			return opened.Store, opened.Loaded, err
		}},
		{"latest", func() (*Store, Loaded, error) { return repo.OpenLatest(cwd) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			_, loaded, err := tc.open()
			if err != nil {
				t.Fatal(err)
			}
			sessionID = loaded.Header.ID
			if info, err := os.Stat(dir); err != nil {
				t.Fatal(err)
			} else if info.Mode().Perm() != 0o700 {
				t.Fatalf("managed directory mode = %04o, want 0700", info.Mode().Perm())
			}
		})
	}
}

func TestObserveByIDDoesNotRepairATornTailUnderAnotherLease(t *testing.T) {
	cwd := t.TempDir()
	repo := NewFileRepository(t.TempDir())
	writer, loaded, err := repo.Create(cwd)
	if err != nil {
		t.Fatal(err)
	}
	release, err := writer.AcquireTurnLease()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := writer.AppendMessage(agent.Message{Role: agent.RoleUser, Content: "saved"}); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(writer.Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	fragment := []byte("{\"type\":\"message\"")
	if _, err := file.Write(fragment); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	observed, err := repo.OpenForCWD(cwd, loaded.Header.ID, ObserveByID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.Store != nil || !observed.Loaded.incompleteTail || len(observed.Loaded.Messages) != 1 {
		t.Fatalf("busy observation = %+v", observed)
	}
	data, err := os.ReadFile(writer.Path())
	if err != nil || !bytes.HasSuffix(data, fragment) {
		t.Fatalf("observation changed the on-disk tail: %q, %v", data, err)
	}

	release()
	recovered, err := repo.OpenForCWD(cwd, loaded.Header.ID, ObserveByID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Store == nil || len(recovered.Loaded.Messages) != 1 {
		t.Fatalf("observation after lease release = %+v", recovered)
	}
	data, err = os.ReadFile(writer.Path())
	if err != nil || bytes.HasSuffix(data, fragment) {
		t.Fatalf("normal reopen did not recover the torn tail: %q, %v", data, err)
	}
}

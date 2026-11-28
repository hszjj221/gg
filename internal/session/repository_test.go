package session

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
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
	opened, reopened, err := repository.OpenForCWD(cwd, loaded.Header.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Path() != store.Path() || reopened.Header.ID != loaded.Header.ID {
		t.Fatalf("opened wrong session: path=%q header=%+v", opened.Path(), reopened.Header)
	}
	if _, _, err := repository.OpenForCWD(cwd, store.Path(), false); err == nil {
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
		{"by ID", func() (*Store, Loaded, error) { return repo.OpenForCWD(cwd, sessionID, false) }},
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

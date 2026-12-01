package atomicfile

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWritePrivateCleansUpAfterFailedRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(path, "existing")
	if err := os.WriteFile(marker, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := WritePrivate(path, []byte("new state")); err == nil {
		t.Fatal("expected rename to fail when the destination is a directory")
	}
	got, err := os.ReadFile(marker)
	if err != nil || string(got) != "original" {
		t.Fatalf("existing state = %q, error = %v", got, err)
	}
	entries, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil || !reflect.DeepEqual(entries, []string{path}) {
		t.Fatalf("directory after failed publish = %v, error = %v", entries, err)
	}
}

package atomicfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func TestReplaceLeavesPreviousFileWhenWriteOrCommitIsCanceled(t *testing.T) {
	writeFailed := errors.New("writer failed after partial content")
	for _, tc := range []struct {
		name string
		want error
	}{
		{"write failure", writeFailed},
		{"canceled before commit", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "state.json")
			opts := Options{Mode: 0o600, Sync: true}
			if err := WriteFile(dest, []byte("previous"), opts); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			err := Replace(ctx, dest, opts, func(w io.Writer) error {
				if _, err := io.WriteString(w, "partial"); err != nil {
					return err
				}
				if tc.want == context.Canceled {
					cancel()
					return nil
				}
				return tc.want
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("Replace error = %v, want %v", err, tc.want)
			}
			data, err := os.ReadFile(dest)
			if err != nil || string(data) != "previous" {
				t.Fatalf("previous state = %q, %v", data, err)
			}
			assertOnlyDestination(t, dir, filepath.Base(dest))
		})
	}
}

func TestReplaceCleansUpOnRenameError(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "occupied")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(dest, []byte("try"), Options{Mode: 0o600}); err == nil {
		t.Fatal("expected replacing a directory with a file to fail")
	}
	if info, err := os.Stat(dest); err != nil || !info.IsDir() {
		t.Fatalf("rename failure changed destination: %v, %v", info, err)
	}
	assertOnlyDestination(t, dir, filepath.Base(dest))
}

func TestConcurrentWritesPublishWholeFiles(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "state.json")
	opts := Options{Mode: 0o640}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			payload := bytes.Repeat([]byte{byte('a' + i)}, 64*1024)
			if err := WriteFile(dest, payload, opts); err != nil {
				t.Errorf("writer %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 64*1024 || data[0] < 'a' || data[0] > 'f' ||
		!bytes.Equal(data, bytes.Repeat(data[:1], 64*1024)) {
		t.Fatalf("state is incomplete or mixed, length %d", len(data))
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dest)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != opts.Mode {
			t.Errorf("file mode = %04o, want %04o", got, opts.Mode)
		}
	}
	assertOnlyDestination(t, dir, filepath.Base(dest))
}

func assertOnlyDestination(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		t.Fatalf("expected only %q in %s, got %v", name, dir, entries)
	}
}

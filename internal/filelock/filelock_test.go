//go:build unix

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLockUnlock(t *testing.T) {
	unlock, err := Lock(filepath.Join(t.TempDir(), "store.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if unlock == nil {
		t.Fatal("Lock returned a nil unlock function")
	}
	unlock()
}

func TestLockSequential(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.lock")
	for i := 0; i < 2; i++ {
		unlock, err := Lock(path)
		if err != nil {
			t.Fatalf("Lock #%d: %v", i+1, err)
		}
		unlock()
	}
}

func TestBlockingAndNonblockingLocksShareTheSameFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.lock")
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	probe, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err := TryLock(probe); !errors.Is(err, ErrHeld) {
		t.Fatalf("TryLock with a holder = %v, want ErrHeld", err)
	}
	release()
	if err := TryLock(probe); err != nil {
		t.Fatalf("TryLock after release: %v", err)
	}
}

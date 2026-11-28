//go:build unix

package filelock

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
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

// The old scheduler and daemon called flock directly. Both lock modes
// must still coordinate through the same kernel lock as an old process.
func TestTryLockUsesSameKernelLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.lock")
	legacy, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if err := syscall.Flock(int(legacy.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	candidate, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer candidate.Close()
	result := make(chan error, 1)
	go func() { result <- TryLock(candidate) }()
	select {
	case err := <-result:
		if !errors.Is(err, ErrBusy) {
			t.Fatalf("lock with legacy holder = %v, want ErrBusy", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("contended TryLock blocked")
	}

	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	if err := TryLock(candidate); err != nil {
		t.Fatalf("lock after legacy holder closed: %v", err)
	}
	legacy, err = os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	if err := syscall.Flock(int(legacy.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Fatalf("legacy lock with TryLock holder = %v, want EWOULDBLOCK", err)
	}
}

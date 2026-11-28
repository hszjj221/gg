// Package filelock provides exclusive advisory locks on persistent lock files.
package filelock

import (
	"errors"
	"fmt"
	"os"
)

var (
	// ErrHeld means another open file description holds the lock.
	ErrHeld = errors.New("file lock is already held")
	// ErrUnsupported means this platform does not provide file locking.
	ErrUnsupported = errors.New("file locking is not supported on this platform")
)

// Lock takes an exclusive lock on path (created when missing) and returns
// a release function. Do not unlink path while any process may use it.
func Lock(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := lockExclusive(f, false); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("acquire file lock: %w", err)
	}
	return func() { _ = f.Close() }, nil
}

// TryLock takes an exclusive lock on an already opened file without waiting.
// It returns ErrHeld on contention. The caller owns f and releases the lock
// by closing f. It can read or write that same file while holding the lock.
func TryLock(f *os.File) error {
	return lockExclusive(f, true)
}

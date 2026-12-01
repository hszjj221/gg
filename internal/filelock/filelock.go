// Package filelock serializes read-modify-write cycles on a store directory
// across processes (the CLI and the daemon) with an exclusive flock on a
// lock file. gg officially supports Linux and macOS; other platforms get an
// explicit error instead of silent corruption.
package filelock

import (
	"errors"
	"fmt"
	"os"
)

// ErrBusy reports that another open file holds the lock.
var ErrBusy = errors.New("file lock is already held")

// ErrUnsupported reports that the platform lacks flock support.
var ErrUnsupported = errors.New("file locking is not supported on this platform")

// TryLock takes an exclusive flock on an open file without waiting. It
// returns ErrBusy on contention. The caller owns the file and must close it
// to release the lock.
func TryLock(f *os.File) error {
	return flock(f, true)
}

// Lock takes an exclusive lock on path (created when missing) and returns
// an unlock function. The caller must call unlock exactly once.
func Lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := flock(f, false); err != nil {
		f.Close()
		return nil, fmt.Errorf("acquire file lock: %w", err)
	}
	return func() {
		f.Close()
	}, nil
}

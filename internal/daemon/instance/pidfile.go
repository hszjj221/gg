// Package instance coordinates ownership of persistent ggd channels and
// reports whether another process currently owns them.
package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/hszjj221/gg/internal/filelock"
)

// pidFileName is written under ~/.gg while ggd is alive so the CLI can tell
// whether scheduled jobs have a running daemon to fire them.
const pidFileName = "ggd.pid"

// ErrAlreadyRunning is returned by Acquire when another ggd process
// holds the pidfile lock. Only the lock owner can run persistent channels.
var ErrAlreadyRunning = errors.New("another ggd is already running")

// Acquire takes an exclusive, non-blocking flock on ~/.gg/ggd.pid and
// holds it until the returned cleanup runs. The lock — not the pid inside —
// is the single-instance guard: it is released by the kernel even if the
// daemon crashes, so a stale file can never block a fresh start. A second
// daemon racing here gets ErrAlreadyRunning.
//
// The ~/.gg directory and the pid file are owner-only (0700/0600): the pid
// file lives next to credentials and session data.
func Acquire(home string) (func(), error) {
	if home == "" {
		return nil, fmt.Errorf("home dir is required")
	}
	dir := filepath.Join(home, ".gg")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// MkdirAll leaves an existing directory's mode alone, so enforce
	// owner-only explicitly: upgrades from older versions (0755) get
	// tightened instead of staying world-readable.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, pidFileName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	// Same for a pid file left behind by an older version (0644): the
	// create mode only applies to new files.
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, err
	}
	if err := filelock.TryLock(f); err != nil {
		_ = f.Close()
		switch {
		case errors.Is(err, filelock.ErrUnsupported):
			return nil, fmt.Errorf("pidfile locking is unavailable on this platform")
		case errors.Is(err, filelock.ErrBusy):
			err = ErrAlreadyRunning
		}
		return nil, fmt.Errorf("lock pid file: %w", err)
	}
	// Rewrite the advisory PID only after acquiring the lock.
	if err := f.Truncate(0); err != nil {
		_ = f.Close()
		return nil, err
	}
	if _, err := f.WriteString(strconv.Itoa(os.Getpid())); err != nil {
		_ = f.Close()
		return nil, err
	}
	// Closing the fd releases the lock. The file itself is intentionally
	// left behind: removing it would race with a successor that already
	// locked the (then unlinked) inode, breaking the single-instance
	// guarantee. Alive probes the lock, not the file's presence.
	return func() {
		_ = f.Close()
	}, nil
}

// Alive probes whether a ggd process appears to own the channels. A stale
// PID file is unlocked. On platforms with flock, a failed lock attempt
// after opening the file is treated as evidence of a holder.
func Alive(home string) bool {
	if home == "" {
		return false
	}
	f, err := os.OpenFile(filepath.Join(home, ".gg", pidFileName), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	err = filelock.TryLock(f)
	return err != nil && !errors.Is(err, filelock.ErrUnsupported)
}

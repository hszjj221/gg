package session

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Repository is the application-facing session persistence boundary. The
// current implementation is file-backed; callers do not need to know how a new
// session path is allocated or how an ID is resolved.
type Repository interface {
	Create(cwd string) (*Store, Loaded, error)
	OpenPath(path, cwd string) (*Store, Loaded, error)
	OpenForCWD(cwd, target string, mode OpenMode) (Opened, error)
	OpenLatest(cwd string) (*Store, Loaded, error)
	List(cwd string) ([]Info, error)
}

// OpenMode specifies how a session reference may be resolved and whether a
// read may use the journal as-is while another process is writing.
type OpenMode uint8

const (
	OpenByID OpenMode = iota
	OpenAllowPath
	ObserveByID
)

// Opened carries the on-disk state of a session. Store is nil when observation
// fell back to a read because another process owns the writer lease.
type Opened struct {
	Path   string
	Loaded Loaded
	Store  *Store
}

type FileRepository struct {
	root string
}

func NewFileRepository(root string) *FileRepository {
	return &FileRepository{root: root}
}

func (r *FileRepository) Create(cwd string) (*Store, Loaded, error) {
	filename := fmt.Sprintf("%d.jsonl", time.Now().UnixNano())
	return openRepositoryPath(filepath.Join(CWDDir(r.root, cwd), filename), cwd, true)
}

func (r *FileRepository) OpenPath(path, cwd string) (*Store, Loaded, error) {
	return openRepositoryPath(path, cwd, false)
}

func openRepositoryPath(path, cwd string, managedParent bool) (*Store, Loaded, error) {
	store, err := newStore(path, cwd, managedParent, acquireWriterLock)
	if err != nil {
		return nil, Loaded{}, err
	}
	return store, store.State(), nil
}

func (r *FileRepository) OpenForCWD(cwd, target string, mode OpenMode) (Opened, error) {
	explicitPath := looksLikePath(strings.TrimSpace(target))
	if mode != OpenAllowPath && explicitPath {
		return Opened{}, fmt.Errorf("session must be addressed by id")
	}
	path, err := FindForCWD(r.root, cwd, target)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return Opened{}, err
		}
		// Upgrade fallback: older working-directory spellings can have
		// their own directory key outside the canonical directory.
		anywhere, ferr := FindSessionAnywhere(r.root, target)
		if ferr != nil {
			return Opened{}, err
		}
		path = anywhere
	}
	lock := acquireWriterLock
	if mode == ObserveByID {
		lock = tryAcquireWriterLock
	}
	store, err := newStore(path, cwd, !explicitPath, lock)
	if mode == ObserveByID && errors.Is(err, ErrLocked) {
		loaded, err := Load(path)
		return Opened{Path: path, Loaded: loaded}, err
	}
	if err != nil {
		return Opened{}, err
	}
	return Opened{Path: path, Store: store, Loaded: store.State()}, nil
}

func (r *FileRepository) OpenLatest(cwd string) (*Store, Loaded, error) {
	latest, err := LatestForCWD(r.root, cwd)
	if err != nil {
		return nil, Loaded{}, err
	}
	return openRepositoryPath(latest.Path, cwd, true)
}

func (r *FileRepository) List(cwd string) ([]Info, error) {
	return ListForCWD(r.root, cwd)
}

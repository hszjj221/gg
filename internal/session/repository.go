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
	OpenForCWD(cwd, target string, allowPath bool) (*Store, Loaded, error)
	OpenLatest(cwd string) (*Store, Loaded, error)
	List(cwd string) ([]Info, error)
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
	store, err := newStore(path, cwd, managedParent)
	if err != nil {
		return nil, Loaded{}, err
	}
	return store, store.State(), nil
}

func (r *FileRepository) OpenForCWD(cwd, target string, allowPath bool) (*Store, Loaded, error) {
	explicitPath := looksLikePath(strings.TrimSpace(target))
	if !allowPath && explicitPath {
		return nil, Loaded{}, fmt.Errorf("session must be addressed by id")
	}
	path, err := FindForCWD(r.root, cwd, target)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			return nil, Loaded{}, err
		}
		// Upgrade fallback: sessions written before directory keys were
		// canonicalized (raw CWD spellings like "." or symlinked paths)
		// live outside the canonical directory.
		anywhere, ferr := FindSessionAnywhere(r.root, target)
		if ferr != nil {
			return nil, Loaded{}, err
		}
		path = anywhere
	}
	return openRepositoryPath(path, cwd, !explicitPath)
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

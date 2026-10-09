package blob

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DirStore keeps objects as files under a directory (default ./uploads).
type DirStore struct {
	root string
}

// NewDirStore writes objects under root. Empty root uses DefaultDir.
func NewDirStore(root string) *DirStore {
	root = strings.TrimSpace(root)
	if root == "" {
		root = DefaultDir
	}
	return &DirStore{root: root}
}

// Abs resolves a key (or FileUrl) to a path under the store root.
func (s *DirStore) Abs(key string) (string, error) {
	name, err := ObjectKey(key)
	if err != nil {
		return "", err
	}
	full := filepath.Clean(filepath.Join(s.root, name))
	root := filepath.Clean(s.root)
	sep := string(os.PathSeparator)
	if full != root && !strings.HasPrefix(full, root+sep) {
		return "", errors.New("path escapes uploads directory")
	}
	return full, nil
}

func (s *DirStore) Put(ctx context.Context, key string, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := ObjectKey(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.root, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Create(name)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = root.Remove(name)
		}
	}()
	if _, err := io.Copy(f, r); err != nil {
		return err
	}
	ok = true
	return nil
}

func (s *DirStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name, err := ObjectKey(key)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(name)
}

func (s *DirStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := ObjectKey(key)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer root.Close()
	err = root.Remove(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

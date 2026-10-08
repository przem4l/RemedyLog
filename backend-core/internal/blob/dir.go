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
	if err := os.MkdirAll(s.root, 0o750); err != nil {
		return err
	}
	full, err := s.Abs(key)
	if err != nil {
		return err
	}
	f, err := os.Create(full)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(full)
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
	full, err := s.Abs(key)
	if err != nil {
		return nil, err
	}
	return os.Open(full)
}

func (s *DirStore) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	full, err := s.Abs(key)
	if err != nil {
		return err
	}
	err = os.Remove(full)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

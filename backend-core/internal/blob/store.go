// Package blob stores ticket attachment bytes behind Put / Open / Delete.
package blob

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

const (
	// DefaultDir is the on-disk store used when no other backend is configured.
	DefaultDir = "./uploads"
	// URLPrefix is the FileUrl prefix stored in the database (unchanged for clients).
	URLPrefix = "/uploads/"
)

// Store is the attachment blob backend. Keys are object names, not filesystem paths.
type Store interface {
	Put(ctx context.Context, key string, r io.Reader) error
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
}

// ObjectKey turns a stored FileUrl (or a bare object name) into a single path component.
func ObjectKey(fileURL string) (string, error) {
	name := strings.TrimPrefix(fileURL, URLPrefix)
	name = filepath.Base(name)
	if name == "." || name == string(filepath.Separator) || name == "" {
		return "", errors.New("empty filename")
	}
	if name == ".." {
		return "", errors.New("invalid filename")
	}
	return name, nil
}

// FileURL builds the database FileUrl for an object key.
func FileURL(key string) string {
	return URLPrefix + key
}

package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirStorePutOpenDelete(t *testing.T) {
	dir := t.TempDir()
	store := NewDirStore(dir)
	ctx := context.Background()
	key := "abc.png"
	payload := []byte("hello-blob")

	if err := store.Put(ctx, key, bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put: %v", err)
	}

	rc, err := store.Open(ctx, key)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}

	viaURL, err := store.Open(ctx, FileURL(key))
	if err != nil {
		t.Fatalf("Open FileUrl: %v", err)
	}
	_ = viaURL.Close()

	if err := store.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Open(ctx, key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Open after Delete: %v, want ErrNotExist", err)
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
}

func TestDirStoreRejectsPathEscape(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "uploads")
	store := NewDirStore(root)
	ctx := context.Background()

	if err := store.Put(ctx, "../outside.bin", strings.NewReader("nope")); err != nil {
		t.Fatalf("Put ../ key: %v", err)
	}

	escaped := filepath.Join(parent, "outside.bin")
	if _, err := os.Stat(escaped); err == nil {
		t.Fatalf("wrote outside store root: %s", escaped)
	}

	path, err := store.Abs("/uploads/../etc/passwd")
	if err != nil {
		t.Fatalf("Abs: %v", err)
	}
	rootClean := filepath.Clean(root)
	if path != rootClean && !strings.HasPrefix(path, rootClean+string(os.PathSeparator)) {
		t.Fatalf("path escaped uploads: %q (root %q)", path, rootClean)
	}
	if filepath.Base(path) != "passwd" {
		t.Fatalf("expected basename passwd, got %q", path)
	}

	if _, err := store.Abs(""); err == nil {
		t.Fatal("expected error for empty key")
	}
	if _, err := ObjectKey(""); err == nil {
		t.Fatal("expected error for empty ObjectKey")
	}
	if _, err := ObjectKey("/uploads/."); err == nil {
		t.Fatal("expected error for dot ObjectKey")
	}
}

func TestFileURL(t *testing.T) {
	if got := FileURL("abc.png"); got != "/uploads/abc.png" {
		t.Fatalf("FileURL = %q", got)
	}
}

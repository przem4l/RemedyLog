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
	// ".." must not reach a backend as a key: S3Store would forward it as is.
	for _, in := range []string{"/uploads/..", "..", "/uploads/a/..", "/"} {
		if key, err := ObjectKey(in); err == nil {
			t.Fatalf("ObjectKey(%q) = %q, want error", in, key)
		}
	}
}

func TestFileURL(t *testing.T) {
	if got := FileURL("abc.png"); got != "/uploads/abc.png" {
		t.Fatalf("FileURL = %q", got)
	}
}

// TestDirStoreOpenStaysInRoot pins that a stored FileUrl cannot read outside
// the store: ".." segments reduce to a name inside the root, and a symlink in
// the root that points outside is refused by os.Root.
func TestDirStoreOpenStaysInRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "uploads")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewDirStore(root)
	ctx := context.Background()

	for _, key := range []string{"/uploads/../secret.txt", "../secret.txt", "/uploads/../../" + filepath.Base(parent) + "/secret.txt"} {
		if rc, err := store.Open(ctx, key); err == nil {
			_ = rc.Close()
			t.Errorf("Open(%q) read a file outside the root", key)
		}
	}

	if err := os.Symlink(secret, filepath.Join(root, "link.png")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if rc, err := store.Open(ctx, "/uploads/link.png"); err == nil {
		_ = rc.Close()
		t.Error("Open followed a symlink out of the root")
	}
}

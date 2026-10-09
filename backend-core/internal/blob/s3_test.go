package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

type memAPI struct {
	objects map[string][]byte
	lastKey string
}

func (m *memAPI) put(_ context.Context, key string, body io.Reader) error {
	m.lastKey = key
	b, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if m.objects == nil {
		m.objects = map[string][]byte{}
	}
	m.objects[key] = b
	return nil
}

func (m *memAPI) get(_ context.Context, key string) (io.ReadCloser, error) {
	b, ok := m.objects[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memAPI) delete(_ context.Context, key string) error {
	delete(m.objects, key)
	return nil
}

func TestS3StorePutOpenDelete(t *testing.T) {
	api := &memAPI{objects: map[string][]byte{}}
	store := &S3Store{api: api}
	ctx := context.Background()
	key := "abc.png"
	payload := []byte("from-s3")

	if err := store.Put(ctx, key, bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	rc, err := store.Open(ctx, FileURL(key))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q", got)
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Open(ctx, key); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Open after Delete: %v", err)
	}
}

func TestS3StoreStripsPathTraversal(t *testing.T) {
	api := &memAPI{objects: map[string][]byte{}}
	store := &S3Store{api: api}
	if err := store.Put(context.Background(), "../secret.bin", strings.NewReader("nope")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if _, ok := api.objects["../secret.bin"]; ok {
		t.Fatal("stored raw traversal key")
	}
	if api.lastKey != "secret.bin" {
		t.Fatalf("lastKey = %q, want secret.bin", api.lastKey)
	}
}

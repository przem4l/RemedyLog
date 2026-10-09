package blob

import (
	"testing"
)

func TestNewStoreEmptyBucketUsesDir(t *testing.T) {
	store, err := NewStore(Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.(*DirStore); !ok {
		t.Fatalf("got %T, want *DirStore", store)
	}
	if BackendName(store) != "dir" {
		t.Fatalf("BackendName = %q", BackendName(store))
	}
}

func TestNewStoreBucketRequiresKeys(t *testing.T) {
	_, err := NewStore(Config{Bucket: "attachments"})
	if err == nil {
		t.Fatal("expected error when bucket is set without keys")
	}
}

func TestNewStoreWithBucketUsesS3(t *testing.T) {
	store, err := NewStore(Config{
		Bucket:    "attachments",
		AccessKey: "minio",
		SecretKey: "minio-secret",
		Region:    "us-east-1",
		Endpoint:  "http://127.0.0.1:9000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.(*S3Store); !ok {
		t.Fatalf("got %T, want *S3Store", store)
	}
	if BackendName(store) != "s3" {
		t.Fatalf("BackendName = %q", BackendName(store))
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("S3_BUCKET", "tickets")
	t.Setenv("S3_ENDPOINT", "http://minio:9000")
	t.Setenv("S3_REGION", "eu-central-1")
	t.Setenv("S3_ACCESS_KEY", "ak")
	t.Setenv("S3_SECRET_KEY", "sk")
	cfg := ConfigFromEnv()
	if cfg.Bucket != "tickets" || cfg.Endpoint != "http://minio:9000" || cfg.Region != "eu-central-1" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.AccessKey != "ak" || cfg.SecretKey != "sk" {
		t.Fatalf("keys = %q / %q", cfg.AccessKey, cfg.SecretKey)
	}

	t.Setenv("S3_BUCKET", "")
	t.Setenv("S3_REGION", "")
	cfg = ConfigFromEnv()
	if cfg.Bucket != "" {
		t.Fatalf("empty bucket: %+v", cfg)
	}
	if cfg.Region != "us-east-1" {
		t.Fatalf("default region = %q", cfg.Region)
	}
}

package blob

import (
	"errors"
	"os"
	"strings"
)

// Config selects the attachment backend. Empty Bucket keeps the local directory.
type Config struct {
	Bucket    string
	Endpoint  string
	Region    string
	AccessKey string
	SecretKey string
}

// ConfigFromEnv reads optional S3 settings. Unset S3_BUCKET means ./uploads.
func ConfigFromEnv() Config {
	region := strings.TrimSpace(os.Getenv("S3_REGION"))
	if region == "" {
		region = "us-east-1"
	}
	return Config{
		Bucket:    strings.TrimSpace(os.Getenv("S3_BUCKET")),
		Endpoint:  strings.TrimSpace(os.Getenv("S3_ENDPOINT")),
		Region:    region,
		AccessKey: firstNonEmpty(os.Getenv("S3_ACCESS_KEY"), os.Getenv("AWS_ACCESS_KEY_ID")),
		SecretKey: firstNonEmpty(os.Getenv("S3_SECRET_KEY"), os.Getenv("AWS_SECRET_ACCESS_KEY")),
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// NewStore returns an S3-compatible store when Bucket is set, otherwise DirStore.
func NewStore(cfg Config) (Store, error) {
	if strings.TrimSpace(cfg.Bucket) == "" {
		return NewDirStore(DefaultDir), nil
	}
	if strings.TrimSpace(cfg.AccessKey) == "" || strings.TrimSpace(cfg.SecretKey) == "" {
		return nil, errors.New("S3_BUCKET is set but S3_ACCESS_KEY and S3_SECRET_KEY are required")
	}
	return newS3Store(cfg)
}

// BackendName is "s3" or "dir" for logs.
func BackendName(s Store) string {
	if _, ok := s.(*S3Store); ok {
		return "s3"
	}
	return "dir"
}

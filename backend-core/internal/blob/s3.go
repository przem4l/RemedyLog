package blob

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

type objectAPI interface {
	put(ctx context.Context, key string, body io.Reader) error
	get(ctx context.Context, key string) (io.ReadCloser, error)
	delete(ctx context.Context, key string) error
}

// S3Store keeps objects in an S3-compatible bucket (SeaweedFS, AWS, etc.).
type S3Store struct {
	api objectAPI
}

func newS3Store(cfg Config) (*S3Store, error) {
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	awsCfg := aws.Config{
		Region:      region,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
			o.UsePathStyle = true
		}
	})
	return &S3Store{api: &awsObjects{client: client, bucket: cfg.Bucket}}, nil
}

func (s *S3Store) Put(ctx context.Context, key string, r io.Reader) error {
	name, err := ObjectKey(key)
	if err != nil {
		return err
	}
	return s.api.put(ctx, name, r)
}

func (s *S3Store) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	name, err := ObjectKey(key)
	if err != nil {
		return nil, err
	}
	return s.api.get(ctx, name)
}

func (s *S3Store) Delete(ctx context.Context, key string) error {
	name, err := ObjectKey(key)
	if err != nil {
		return err
	}
	return s.api.delete(ctx, name)
}

type awsObjects struct {
	client *s3.Client
	bucket string
}

func (b *awsObjects) put(ctx context.Context, key string, body io.Reader) error {
	_, err := b.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
		Body:   body,
	})
	return err
}

func (b *awsObjects) get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := b.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isS3NotFound(err) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return out.Body, nil
}

func (b *awsObjects) delete(ctx context.Context, key string) error {
	_, err := b.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(b.bucket),
		Key:    aws.String(key),
	})
	if isS3NotFound(err) {
		return nil
	}
	return err
}

func isS3NotFound(err error) bool {
	if err == nil {
		return false
	}
	var nsk *types.NoSuchKey
	var nf *types.NotFound
	if errors.As(err, &nsk) || errors.As(err, &nf) {
		return true
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchKey", "NotFound", "NoSuchBucket":
			return true
		}
	}
	return strings.Contains(strings.ToLower(err.Error()), "nosuchkey")
}

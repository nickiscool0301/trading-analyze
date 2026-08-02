package object

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"trading-analyze/internal/config"
	"trading-analyze/internal/validate"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func New(ctx context.Context, cfg config.Config) (*Store, error) {
	if cfg.VerifiedBucket == "" {
		cfg.VerifiedBucket = "verified"
	}
	if cfg.QuarantineBucket == "" {
		cfg.QuarantineBucket = "quarantine"
	}
	client, err := minio.New(cfg.MinIOEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.MinIOAccessKey, cfg.MinIOSecretKey, ""),
		Secure: cfg.MinIOUseTLS,
	})
	if err != nil {
		return nil, err
	}
	if _, err := client.ListBuckets(ctx); err != nil {
		return nil, fmt.Errorf("health check MinIO: %w", err)
	}
	return NewWithClient(ctx, client, cfg.VerifiedBucket, cfg.QuarantineBucket)
}

func NewWithClient(ctx context.Context, client *minio.Client, verifiedBucket, quarantineBucket string) (*Store, error) {
	store := &Store{client: client, verifiedBucket: verifiedBucket, quarantineBucket: quarantineBucket, listObjects: client.ListObjects, statObject: client.StatObject}
	for _, bucket := range []string{verifiedBucket, quarantineBucket} {
		err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
		if err != nil && !bucketExists(ctx, client, bucket) {
			return nil, fmt.Errorf("create bucket %s: %w", bucket, err)
		}
	}
	return store, nil
}

func bucketExists(ctx context.Context, client *minio.Client, bucket string) bool {
	exists, err := client.BucketExists(ctx, bucket)
	return err == nil && exists
}

func VerifiedKey(sha string) string {
	if len(sha) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return ""
	}
	return path.Join("sha256", sha[0:2], sha[2:4], sha)
}

func (s *Store) PutVerified(ctx context.Context, result validate.Result) (string, error) {
	key := VerifiedKey(result.SHA256)
	if key == "" || result.ByteLength != int64(len(result.Bytes)) || hashBytes(result.Bytes) != result.SHA256 {
		return "", errors.New("invalid verified result")
	}
	if exists, err := s.Exists(ctx, s.verifiedBucket, key); err != nil {
		return "", err
	} else if exists {
		return key, nil
	}
	_, err := s.client.PutObject(ctx, s.verifiedBucket, key, bytes.NewReader(result.Bytes), result.ByteLength, minio.PutObjectOptions{ContentType: result.MediaType})
	return key, err
}

func (s *Store) PutQuarantine(ctx context.Context, rejected validate.Rejected) (string, error) {
	if !rejected.SafeToQuarantine || VerifiedKey(rejected.SHA256) == "" || rejected.ByteLength != int64(len(rejected.Bytes)) || hashBytes(rejected.Bytes) != rejected.SHA256 {
		return "", errors.New("rejected payload is not safe to quarantine")
	}
	key := path.Join("quarantine", time.Now().UTC().Format("2006-01-02"), rejected.SHA256)
	_, err := s.client.PutObject(ctx, s.quarantineBucket, key, bytes.NewReader(rejected.Bytes), rejected.ByteLength, minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return key, err
}

func hashBytes(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (s *Store) Exists(ctx context.Context, bucket, key string) (bool, error) {
	_, err := s.client.StatObject(ctx, bucket, key, minio.StatObjectOptions{})
	if err == nil {
		return true, nil
	}
	var response minio.ErrorResponse
	if errors.As(err, &response) && (response.Code == "NoSuchKey" || response.Code == "NoSuchObject") {
		return false, nil
	}
	return false, err
}

func (s *Store) Delete(ctx context.Context, bucket, key string) error {
	return s.client.RemoveObject(ctx, bucket, key, minio.RemoveObjectOptions{})
}

// ListVerified is bounded so reconciliation cannot turn an object-store outage or
// unexpectedly large bucket into an unbounded memory operation. It never deletes.
func (s *Store) ListVerified(ctx context.Context, limit int) ([]VerifiedObject, error) {
	if limit <= 0 {
		return nil, errors.New("verified object list limit must be positive")
	}
	if s.listObjects == nil {
		return nil, errors.New("verified object listing is not configured")
	}
	listCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	objects := s.listObjects(listCtx, s.verifiedBucket, minio.ListObjectsOptions{Prefix: "sha256/", Recursive: true})
	result := make([]VerifiedObject, 0, limit)
	var listErr error
	hitLimit := false
	for item := range objects {
		if item.Err != nil {
			if !(hitLimit && errors.Is(item.Err, context.Canceled) && ctx.Err() == nil) {
				if listErr == nil {
					listErr = item.Err
				}
			}
			continue
		}
		if !hitLimit {
			if s.statObject != nil {
				stat, err := s.statObject(listCtx, s.verifiedBucket, item.Key, minio.StatObjectOptions{})
				if err != nil {
					if listErr == nil {
						listErr = err
					}
					continue
				}
				item = stat
			}
			sha := path.Base(item.Key)
			if VerifiedKey(sha) != item.Key {
				sha = ""
			}
			mediaType := item.ContentType
			if strings.TrimSpace(mediaType) == "" {
				mediaType = "application/octet-stream"
			}
			result = append(result, VerifiedObject{Key: item.Key, SHA256: sha, Size: item.Size, MediaType: mediaType})
			if len(result) == limit {
				hitLimit = true
				cancel()
			}
		}
	}
	if listErr != nil {
		return nil, listErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) VerifiedBucket() string   { return s.verifiedBucket }
func (s *Store) QuarantineBucket() string { return s.quarantineBucket }

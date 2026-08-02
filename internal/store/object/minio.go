package object

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"time"

	"trading-analyze/internal/config"
	"trading-analyze/internal/validate"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func New(ctx context.Context, cfg config.Config) (*Store, error) {
	client, err := minio.New(cfg.MinIOEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.MinIOAccessKey, cfg.MinIOSecretKey, ""),
		Secure: cfg.MinIOUseTLS,
	})
	if err != nil {
		return nil, err
	}
	return NewWithClient(ctx, client, "verified", "quarantine")
}

func NewWithClient(ctx context.Context, client *minio.Client, verifiedBucket, quarantineBucket string) (*Store, error) {
	store := &Store{client: client, verifiedBucket: verifiedBucket, quarantineBucket: quarantineBucket}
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
	key, _, err := s.PutVerifiedWithCreated(ctx, result)
	return key, err
}

func (s *Store) PutVerifiedWithCreated(ctx context.Context, result validate.Result) (string, bool, error) {
	key := VerifiedKey(result.SHA256)
	if key == "" || result.ByteLength != int64(len(result.Bytes)) || hashBytes(result.Bytes) != result.SHA256 {
		return "", false, errors.New("invalid verified result")
	}
	if exists, err := s.Exists(ctx, s.verifiedBucket, key); err != nil {
		return "", false, err
	} else if exists {
		return key, false, nil
	}
	_, err := s.client.PutObject(ctx, s.verifiedBucket, key, bytes.NewReader(result.Bytes), result.ByteLength, minio.PutObjectOptions{ContentType: result.MediaType})
	return key, err == nil, err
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

func (s *Store) DeleteVerified(ctx context.Context, key string) error {
	return s.Delete(ctx, s.verifiedBucket, key)
}

func (s *Store) VerifiedBucket() string   { return s.verifiedBucket }
func (s *Store) QuarantineBucket() string { return s.quarantineBucket }

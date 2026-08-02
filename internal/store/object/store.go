package object

import (
	"context"
	"github.com/minio/minio-go/v7"
)

type Store struct {
	client           *minio.Client
	verifiedBucket   string
	quarantineBucket string
	listObjects      func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo
	statObject       func(context.Context, string, string, minio.StatObjectOptions) (minio.ObjectInfo, error)
}

type VerifiedObject struct {
	Key       string
	SHA256    string
	Size      int64
	MediaType string
}

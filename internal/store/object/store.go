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
}

type VerifiedObject struct {
	Key  string
	Size int64
}

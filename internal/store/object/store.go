package object

import (
	"context"
	"io"

	"github.com/minio/minio-go/v7"
)

type Store struct {
	client           *minio.Client
	verifiedBucket   string
	quarantineBucket string
	listObjects      func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo
	statObject       func(context.Context, string, string, minio.StatObjectOptions) (minio.ObjectInfo, error)
	getObject        func(context.Context, string, string, minio.GetObjectOptions) (io.ReadCloser, error)
}

type VerifiedObject struct {
	Key           string
	SHA256        string
	Size          int64
	MediaType     string
	Valid         bool
	ActualSHA256  string
	ActualSize    int64
	ValidationErr string
}

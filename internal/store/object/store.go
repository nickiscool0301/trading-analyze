package object

import "github.com/minio/minio-go/v7"

type Store struct {
	client           *minio.Client
	verifiedBucket   string
	quarantineBucket string
}

type VerifiedObject struct {
	Key  string
	Size int64
}

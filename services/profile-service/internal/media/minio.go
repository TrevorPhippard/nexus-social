package media

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Store handles presigned S3/MinIO object URLs.
type Store interface {
	PresignUpload(ctx context.Context, userID, fileName, contentType, category string, expiry time.Duration) (uploadURL, objectKey, publicReadURL string, err error)
	PresignRead(ctx context.Context, objectKey string, expiry time.Duration) (string, error)
}

// MinIOStore implements Store using MinIO S3.
type MinIOStore struct {
	internalClient *minio.Client
	signerClient   *minio.Client
	publicEndpoint string
	bucket         string
	useSSL         bool
}

// NewMinIOStore initializes internal and public-signing MinIO clients and ensures the bucket exists.
func NewMinIOStore(ctx context.Context, internalEndpoint, publicEndpoint, accessKey, secretKey, bucket string, useSSL bool) (*MinIOStore, error) {
	internalClient, err := minio.New(internalEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("init internal minio client: %w", err)
	}

	if publicEndpoint == "" {
		publicEndpoint = internalEndpoint
	}
	signerClient, err := minio.New(publicEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
		Region: "us-east-1",
	})
	if err != nil {
		return nil, fmt.Errorf("init public minio signer: %w", err)
	}

	exists, err := internalClient.BucketExists(ctx, bucket)
	if err == nil && !exists {
		_ = internalClient.MakeBucket(ctx, bucket, minio.MakeBucketOptions{Region: "us-east-1"})
	}

	return &MinIOStore{
		internalClient: internalClient,
		signerClient:   signerClient,
		publicEndpoint: publicEndpoint,
		bucket:         bucket,
		useSSL:         useSSL,
	}, nil
}

func (m *MinIOStore) PresignUpload(ctx context.Context, userID, fileName, _ string, category string, expiry time.Duration) (string, string, string, error) {
	cleanCat := strings.Trim(strings.ToLower(category), "/ ")
	if cleanCat == "" {
		cleanCat = "media"
	}
	cleanFile := path.Base(strings.TrimSpace(fileName))
	if cleanFile == "." || cleanFile == "/" || cleanFile == "" {
		cleanFile = "upload.bin"
	}
	objectKey := fmt.Sprintf("%s/%s/%s-%s", cleanCat, userID, uuid.NewString(), cleanFile)

	u, err := m.signerClient.PresignedPutObject(ctx, m.bucket, objectKey, expiry)
	if err != nil {
		return "", "", "", fmt.Errorf("presign put object: %w", err)
	}
	readURL, err := m.PresignRead(ctx, objectKey, expiry)
	if err != nil {
		scheme := "http"
		if m.useSSL {
			scheme = "https"
		}
		readURL = fmt.Sprintf("%s://%s/%s/%s", scheme, m.publicEndpoint, m.bucket, objectKey)
	}
	return u.String(), objectKey, readURL, nil
}

func (m *MinIOStore) PresignRead(ctx context.Context, objectKey string, expiry time.Duration) (string, error) {
	if objectKey == "" {
		return "", nil
	}
	if strings.HasPrefix(objectKey, "http://") || strings.HasPrefix(objectKey, "https://") {
		return objectKey, nil
	}
	u, err := m.signerClient.PresignedGetObject(ctx, m.bucket, objectKey, expiry, url.Values{})
	if err != nil {
		return "", fmt.Errorf("presign get object: %w", err)
	}
	return u.String(), nil
}

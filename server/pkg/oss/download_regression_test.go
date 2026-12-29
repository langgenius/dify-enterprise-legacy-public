package oss

import (
	"context"
	"crypto/sha256"
	"math/rand"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/factory"
	"github.com/stretchr/testify/require"
)

// Kaniko downloads its s3:// build context with manager.Downloader
// (5MB parts, concurrency 5). Before Range support, every part request got
// the full object body, corrupting any object larger than one part.
// See EE-1818.
func TestManagerDownloaderRoundTrip(t *testing.T) {
	server, cleanup := setupMockServerWithLimits(t, 25, 5)
	defer cleanup()

	bucket := "test-bucket-" + generateTestID()
	ossClient, err := factory.Load("s3", oss.OSSArgs{
		S3: &oss.S3{
			Endpoint:     server.URL + "/oss",
			AccessKey:    defaultAccessKey,
			SecretKey:    testSecretKey,
			Region:       "us-east-1",
			Bucket:       bucket,
			UsePathStyle: true,
		},
	})
	require.NoError(t, err)

	// 5 download parts (5MB each) so the downloader's default concurrency
	// of 5 is fully exercised, matching kaniko's real download profile.
	payload := make([]byte, 24*1024*1024)
	_, err = rand.New(rand.NewSource(1818)).Read(payload)
	require.NoError(t, err)
	require.NoError(t, ossClient.Save("build-context.tar", payload))

	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(server.URL + "/oss"),
		Region:       "us-east-1",
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(defaultAccessKey, testSecretKey, ""),
	})
	downloader := manager.NewDownloader(client)

	buf := manager.NewWriteAtBuffer(nil)
	n, err := downloader.Download(context.Background(), buf, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String("build-context.tar"),
	})
	require.NoError(t, err)
	require.Equal(t, int64(len(payload)), n)
	require.Equal(t, len(payload), len(buf.Bytes()))
	require.Equal(t, sha256.Sum256(payload), sha256.Sum256(buf.Bytes()))
}

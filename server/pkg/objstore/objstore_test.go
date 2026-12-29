package objstore

import (
	"encoding/base64"
	"errors"
	"path/filepath"
	"testing"

	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/stretchr/testify/require"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
)

func TestLoadNilOrEmptyIsNotConfigured(t *testing.T) {
	for _, c := range []*common.ObjectStorage{nil, {}, {Type: ""}} {
		if _, err := Load(c); !errors.Is(err, ErrNotConfigured) {
			t.Fatalf("Load(%v) err = %v, want ErrNotConfigured", c, err)
		}
	}
}

func TestLoadUnknownTypeIsInvalidConfig(t *testing.T) {
	_, err := Load(&common.ObjectStorage{Type: "carrier_pigeon", Bucket: "b"})
	require.ErrorIs(t, err, ErrInvalidConfig)
	require.ErrorIs(t, err, oss.ErrProviderNotFound)
}

func TestLoadAliases(t *testing.T) {
	local, err := Load(&common.ObjectStorage{
		Type: "local_file", Local: &common.ObjectStorage_Local{Path: t.TempDir()},
	})
	require.NoError(t, err)
	require.Equal(t, oss.OSS_TYPE_LOCAL, local.Type())
}

func TestLoadRoundTripsLocalObjects(t *testing.T) {
	dir := t.TempDir()
	store, err := Load(&common.ObjectStorage{
		Type: "local", Local: &common.ObjectStorage_Local{Path: filepath.Join(dir, "objs")},
	})
	require.NoError(t, err)
	require.NoError(t, store.Save("k/v.bin", []byte("x")))
	got, err := store.Load("k/v.bin")
	require.NoError(t, err)
	require.Equal(t, "x", string(got))
}

func TestLoadInvalidSettingsAreInvalidConfig(t *testing.T) {
	validB64 := base64.StdEncoding.EncodeToString([]byte("not json"))
	for _, tc := range []struct {
		name string
		c    *common.ObjectStorage
	}{
		{name: "s3 missing bucket", c: &common.ObjectStorage{
			Type: "aws_s3", S3: &common.ObjectStorage_S3{Region: "us-east-1"},
		}},
		{name: "s3 blank region", c: &common.ObjectStorage{
			Type: "aws_s3", Bucket: "b", S3: &common.ObjectStorage_S3{Region: "  "},
		}},
		{name: "s3 endpoint not http", c: &common.ObjectStorage{
			Type: "aws_s3", Bucket: "b", S3: &common.ObjectStorage_S3{Region: "us-east-1", Endpoint: "ftp://host"},
		}},
		{name: "gcs missing bucket", c: &common.ObjectStorage{Type: "gcs"}},
		{name: "gcs credentials not base64 json", c: &common.ObjectStorage{
			Type: "gcs", Bucket: "b", Gcs: &common.ObjectStorage_GCS{CredentialsB64: "%%%"},
		}},
		{name: "gcs credentials not json", c: &common.ObjectStorage{
			Type: "gcs", Bucket: "b", Gcs: &common.ObjectStorage_GCS{CredentialsB64: validB64},
		}},
		{name: "local blank path", c: &common.ObjectStorage{
			Type: "local", Local: &common.ObjectStorage_Local{Path: "  "},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(tc.c)
			require.ErrorIs(t, err, ErrInvalidConfig)
		})
	}
}

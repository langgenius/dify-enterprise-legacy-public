// Package objstore loads a dify-cloud-kit object store from the shared
// ObjectStorage config message.
package objstore

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/factory"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
)

var (
	ErrNotConfigured = errors.New("object storage is not configured")
	// ErrInvalidConfig identifies settings that cannot recover through a retry.
	ErrInvalidConfig = errors.New("invalid object storage configuration")
)

func Load(c *common.ObjectStorage) (oss.OSS, error) {
	if c == nil || c.GetType() == "" {
		return nil, ErrNotConfigured
	}
	if err := validate(c); err != nil {
		return nil, err
	}
	args := oss.OSSArgs{}
	if s := c.GetS3(); s != nil {
		args.S3 = &oss.S3{
			Endpoint:     s.GetEndpoint(),
			Region:       s.GetRegion(),
			AccessKey:    s.GetAccessKey(),
			SecretKey:    s.GetSecretKey(),
			Bucket:       c.GetBucket(),
			UsePathStyle: s.GetUsePathStyle(),
			UseAws:       s.GetUseAws(),
			UseIamRole:   s.GetUseIamRole(),
		}
	}
	if a := c.GetAzureBlob(); a != nil {
		args.AzureBlob = &oss.AzureBlob{
			ConnectionString:   a.GetConnectionString(),
			ContainerName:      c.GetBucket(),
			UseManagedIdentity: a.GetUseManagedIdentity(),
			ServiceURL:         a.GetServiceUrl(),
		}
	}
	if g := c.GetGcs(); g != nil || isGCS(c.GetType()) {
		args.GoogleCloudStorage = &oss.GoogleCloudStorage{
			Bucket:         c.GetBucket(),
			CredentialsB64: g.GetCredentialsB64(),
		}
	}
	if a := c.GetAliyunOss(); a != nil {
		args.AliyunOSS = &oss.AliyunOSS{
			Region:      a.GetRegion(),
			Endpoint:    a.GetEndpoint(),
			AccessKey:   a.GetAccessKey(),
			SecretKey:   a.GetSecretKey(),
			AuthVersion: a.GetAuthVersion(),
			Path:        a.GetPath(),
			Bucket:      c.GetBucket(),
		}
	}
	if tc := c.GetTencentCos(); tc != nil {
		args.TencentCOS = &oss.TencentCOS{
			Region:    tc.GetRegion(),
			SecretID:  tc.GetSecretId(),
			SecretKey: tc.GetSecretKey(),
			Bucket:    c.GetBucket(),
		}
	}
	if h := c.GetHuaweiObs(); h != nil {
		args.HuaweiOBS = &oss.HuaweiOBS{
			Bucket:    c.GetBucket(),
			AccessKey: h.GetAccessKey(),
			SecretKey: h.GetSecretKey(),
			Server:    h.GetServer(),
			PathStyle: h.GetPathStyle(),
		}
	}
	if v := c.GetVolcengineTos(); v != nil {
		args.VolcengineTOS = &oss.VolcengineTOS{
			Region:    v.GetRegion(),
			Endpoint:  v.GetEndpoint(),
			AccessKey: v.GetAccessKey(),
			SecretKey: v.GetSecretKey(),
			Bucket:    c.GetBucket(),
		}
	}
	if l := c.GetLocal(); l != nil {
		args.Local = &oss.Local{Path: l.GetPath()}
	}
	store, err := factory.Load(c.GetType(), args)
	if err != nil {
		if errors.Is(err, oss.ErrProviderNotFound) || errors.Is(err, oss.ErrArgumentInvalid) {
			return nil, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
		}
		return nil, fmt.Errorf("failed to load %q object store: %w", c.GetType(), err)
	}
	return store, nil
}

func isGCS(storageType string) bool {
	switch storageType {
	case oss.OSS_TYPE_GCS, "google-storage", "google_storage":
		return true
	}
	return false
}

// validate rejects settings that cannot recover through a retry.
func validate(c *common.ObjectStorage) error {
	switch c.GetType() {
	case oss.OSS_TYPE_S3, "s3", "aws-s3":
		settings := c.GetS3()
		if strings.TrimSpace(c.GetBucket()) == "" || strings.TrimSpace(settings.GetRegion()) == "" {
			return fmt.Errorf("%w: S3 bucket and region are required", ErrInvalidConfig)
		}
		if endpoint := settings.GetEndpoint(); endpoint != "" {
			parsed, err := url.Parse(endpoint)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return fmt.Errorf("%w: S3 endpoint must be an HTTP or HTTPS URL", ErrInvalidConfig)
			}
		}
	case oss.OSS_TYPE_GCS, "google-storage", "google_storage":
		if strings.TrimSpace(c.GetBucket()) == "" {
			return fmt.Errorf("%w: GCS bucket is required", ErrInvalidConfig)
		}
		if encoded := c.GetGcs().GetCredentialsB64(); encoded != "" {
			credentials, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil || !json.Valid(credentials) {
				return fmt.Errorf("%w: GCS credentials must be base64-encoded JSON", ErrInvalidConfig)
			}
		}
	case oss.OSS_TYPE_LOCAL, "local_file":
		if strings.TrimSpace(c.GetLocal().GetPath()) == "" {
			return fmt.Errorf("%w: local storage path is required", ErrInvalidConfig)
		}
	}
	return nil
}

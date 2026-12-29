package shader

import (
	"log/slog"
	"strings"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

// logger is used throughout the shader package
var logger = slog.Default()

func parseBucketAndObj(ctxPath string) (string, string) {
	if ctxPath == "" {
		return "", ""
	}
	ctxPath = strings.TrimPrefix(ctxPath, "/")
	ss := strings.Split(ctxPath, "/")
	return ss[0], strings.Join(ss[1:], "/")
}

// areS3ConfigsEqual checks if two S3 configurations point to the same storage
func areS3ConfigsEqual(local, remote plugincrdv1.S3) bool {
	// Compare regions
	if local.Region != remote.Region {
		return false
	}

	// Compare buckets
	if local.Bucket != remote.Bucket {
		return false
	}

	// Normalize and compare endpoints
	localEndpoint := normalizeEndpoint(local.Endpoint)
	remoteEndpoint := normalizeEndpoint(remote.Endpoint)

	// If both are empty (AWS S3) or both are the same endpoint
	if localEndpoint != remoteEndpoint {
		return false
	}

	// If using IAM roles, credentials don't matter
	if local.UseIamRole && remote.UseIamRole {
		return true
	}

	// Otherwise, compare credentials
	if local.AccessKey != remote.AccessKey || local.SecretKey != remote.SecretKey {
		return false
	}

	return true
}

// normalizeEndpoint removes protocol prefix and trailing slashes from endpoint
func normalizeEndpoint(endpoint string) string {
	if endpoint == "" {
		return ""
	}

	// Remove protocol prefixes
	endpoint = strings.TrimPrefix(endpoint, "https://")
	endpoint = strings.TrimPrefix(endpoint, "http://")

	// Remove trailing slashes
	endpoint = strings.TrimSuffix(endpoint, "/")

	return endpoint
}

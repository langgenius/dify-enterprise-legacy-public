package biz

import (
	"path"
	"strings"
	"time"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
)

// ColdFailurePolicy controls how non-retryable cold-suspension failures are
// handled once an uncommitted archive attempt has been revoked.
type ColdFailurePolicy string

const (
	ColdFailurePolicyRetain ColdFailurePolicy = "RETAIN"
	ColdFailurePolicyDelete ColdFailurePolicy = "DELETE"
)

const (
	// Hot Claim & reaper defaults (backend-agnostic).
	DefaultSandboxTTL   = 30 * time.Minute
	DefaultInactiveTTL  = 6 * time.Minute
	DefaultReapInterval = 30 * time.Second

	// Cold archive defaults.
	DefaultColdSandboxTTL          = 2 * time.Hour
	DefaultColdInactiveTTL         = 15 * time.Minute
	DefaultColdKeyPrefix           = "workspace-cold/"
	DefaultColdMaxSize             = int64(1 << 30)
	DefaultColdTimeout             = 180 * time.Second
	DefaultColdMaxConcurrent       = int32(4)
	DefaultColdOrphanSweepInterval = 30 * time.Minute
)

// OSSColdConfig is the resolved, side-effect-free effective configuration for
// the object-storage cold archive backend.
type OSSColdConfig struct {
	Enabled             bool
	Storage             *common.ObjectStorage
	KeyPrefix           string
	MaxSizeBytes        int64
	Timeout             time.Duration
	MaxConcurrent       int32
	RetentionTTL        time.Duration
	OrphanSweepInterval time.Duration
}

// ResolveWorkspaceColdFailurePolicy returns the effective backend-agnostic
// non-retryable suspension failure policy without mutating gw. Only an explicit
// "DELETE" returns ColdFailurePolicyDelete; nil, "RETAIN", or any other value
// defaults to ColdFailurePolicyRetain.
func ResolveWorkspaceColdFailurePolicy(gw *conf.Server_SandboxGateway) ColdFailurePolicy {
	if gw.GetWorkspaceCold().GetFailurePolicy() == string(ColdFailurePolicyDelete) {
		return ColdFailurePolicyDelete
	}
	return ColdFailurePolicyRetain
}

// ResolveOSSColdConfig computes the effective OSS cold archive configuration
// without mutating gw. Archiving behavior fields are read from workspace_cold.*
// and OSS-specific backend fields from workspace_cold.oss.*; every unset (nil)
// field uses its built-in default (or home_snapshot.storage / effective
// provision.sandbox_ttl).
func ResolveOSSColdConfig(gw *conf.Server_SandboxGateway) OSSColdConfig {
	cfg := OSSColdConfig{
		Enabled:             false,
		Storage:             gw.GetHomeSnapshot().GetStorage(),
		KeyPrefix:           DefaultColdKeyPrefix,
		MaxSizeBytes:        DefaultColdMaxSize,
		Timeout:             DefaultColdTimeout,
		MaxConcurrent:       DefaultColdMaxConcurrent,
		OrphanSweepInterval: DefaultColdOrphanSweepInterval,
	}

	cold := gw.GetWorkspaceCold()
	if cold != nil {
		if cold.Enabled != nil {
			cfg.Enabled = *cold.Enabled
		}
		if cold.MaxSizeBytes != nil {
			cfg.MaxSizeBytes = *cold.MaxSizeBytes
		}
		if cold.Timeout != nil {
			cfg.Timeout = cold.Timeout.AsDuration()
		}
		if cold.MaxConcurrent != nil {
			cfg.MaxConcurrent = *cold.MaxConcurrent
		}
		if cold.OrphanSweepInterval != nil {
			cfg.OrphanSweepInterval = cold.OrphanSweepInterval.AsDuration()
		}
		if ossCfg := cold.GetOss(); ossCfg != nil {
			if ossCfg.Storage != nil {
				cfg.Storage = ossCfg.Storage
			}
			if ossCfg.KeyPrefix != nil {
				cfg.KeyPrefix = NormalizeColdKeyPrefix(*ossCfg.KeyPrefix)
			}
		}
	}

	if cold != nil && cold.RetentionTtl != nil {
		cfg.RetentionTTL = cold.RetentionTtl.AsDuration()
	} else {
		cfg.RetentionTTL = EffectiveSandboxTTL(gw)
	}

	return cfg
}

// EffectiveSandboxTTL returns the hot Claim sliding shutdown TTL, preserving
// the legacy 0s sentinel semantics (2h when cold storage is enabled, 30m
// otherwise).
func EffectiveSandboxTTL(gw *conf.Server_SandboxGateway) time.Duration {
	if ttl := gw.GetProvision().GetSandboxTtl().AsDuration(); ttl > 0 {
		return ttl
	}
	if gw.GetWorkspaceCold().GetEnabled() {
		return DefaultColdSandboxTTL
	}
	return DefaultSandboxTTL
}

// EffectiveInactiveTTL returns the inactivity TTL, preserving the legacy 0s
// sentinel semantics (15m when cold storage is enabled, 6m otherwise).
func EffectiveInactiveTTL(gw *conf.Server_SandboxGateway) time.Duration {
	if ttl := gw.GetInactiveTtl().AsDuration(); ttl > 0 {
		return ttl
	}
	if gw.GetWorkspaceCold().GetEnabled() {
		return DefaultColdInactiveTTL
	}
	return DefaultInactiveTTL
}

// EffectiveMaxHotLifetime returns the configured continuous hot Claim lifetime
// cap, or (0, false) when unset (unlimited).
func EffectiveMaxHotLifetime(gw *conf.Server_SandboxGateway) (time.Duration, bool) {
	if maxHot := gw.GetProvision().GetMaxHotLifetime(); maxHot != nil {
		return maxHot.AsDuration(), true
	}
	return 0, false
}

// NormalizeColdKeyPrefix appends a trailing slash to a non-empty prefix.
// Empty or whitespace-only prefixes are returned untouched so callers fail
// validation instead of silently falling back.
func NormalizeColdKeyPrefix(prefix string) string {
	if strings.TrimSpace(prefix) == "" {
		return prefix
	}
	if !strings.HasSuffix(prefix, "/") {
		return prefix + "/"
	}
	return prefix
}

// IsValidRelativeColdKeyPrefix reports whether prefix is a non-empty relative
// object key prefix that does not traverse outside the bucket root.
func IsValidRelativeColdKeyPrefix(prefix string) bool {
	if strings.TrimSpace(prefix) == "" {
		return false
	}
	cleaned := path.Clean(prefix)
	return cleaned != "." && cleaned != ".." && !strings.HasPrefix(cleaned, "../") && !path.IsAbs(cleaned)
}

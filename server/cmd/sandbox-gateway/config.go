package main

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	defaultSnapshotKeyPrefix     = "home-snapshots/"
	defaultSnapshotMaxSize       = int64(sandboxruntime.DefaultMaxSaveBytes)
	defaultSnapshotTimeout       = 30 * time.Second
	defaultSnapshotMaxConcurrent = int32(4)
)

const (
	// Canonical environment variables loaded via os.LookupEnv so unset (nil) is
	// strictly distinguished from explicit empty/zero/invalid values.
	envMaxHotLifetime          = "SANDBOX_MAX_HOT_LIFETIME"
	envColdEnabled             = "SANDBOX_WORKSPACE_COLD_ENABLED"
	envColdFailurePolicy       = "SANDBOX_WORKSPACE_COLD_FAILURE_POLICY"
	envColdMaxSizeBytes        = "SANDBOX_WORKSPACE_COLD_MAX_SIZE_BYTES"
	envColdTimeout             = "SANDBOX_WORKSPACE_COLD_TIMEOUT"
	envColdMaxConcurrent       = "SANDBOX_WORKSPACE_COLD_MAX_CONCURRENT"
	envColdRetentionTTL        = "SANDBOX_WORKSPACE_COLD_RETENTION_TTL"
	envColdOrphanSweepInterval = "SANDBOX_WORKSPACE_COLD_ORPHAN_SWEEP_INTERVAL"
	envColdOSSKeyPrefix        = "SANDBOX_WORKSPACE_COLD_OSS_KEY_PREFIX"
)

// initAndValidateConfig applies os.LookupEnv overrides for lifecycle,
// workspace_cold.*, and workspace_cold.oss.* settings, validates explicit
// values fail-fast, and materializes effective hot TTLs and snapshot defaults
// without mutating unset workspace_cold or workspace_cold.oss fields.
func initAndValidateConfig(config *conf.Bootstrap, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	if config == nil || config.Server == nil || config.Server.SandboxGateway == nil {
		return fmt.Errorf("server.sandbox_gateway configuration is required")
	}
	gw := config.Server.SandboxGateway
	if gw.Provision == nil {
		gw.Provision = &conf.Server_SandboxProvision{}
	}
	if gw.WorkspaceCold == nil {
		gw.WorkspaceCold = &conf.Server_WorkspaceCold{}
	}

	if err := applyLifecycleEnvOverrides(gw); err != nil {
		return err
	}
	if err := validateLifecycleConfig(gw); err != nil {
		return err
	}

	// Materialize effective hot TTLs (preserving legacy 0s sentinel semantics;
	// negative values already failed validation above).
	gw.Provision.SandboxTtl = durationpb.New(biz.EffectiveSandboxTTL(gw))
	gw.InactiveTtl = durationpb.New(biz.EffectiveInactiveTTL(gw))
	if gw.ReapInterval == nil {
		gw.ReapInterval = durationpb.New(biz.DefaultReapInterval)
	}
	initSnapshotConfig(gw)

	if gw.GetWorkspaceCold().GetEnabled() && gw.Provision.SandboxTtl.AsDuration() <= gw.InactiveTtl.AsDuration() {
		logger.Warn("provision.sandbox_ttl is less than or equal to inactive_ttl while cold storage is enabled; idle grace window may be insufficient for suspension retries",
			"sandbox_ttl", gw.Provision.SandboxTtl.AsDuration().String(),
			"inactive_ttl", gw.InactiveTtl.AsDuration().String(),
		)
	}
	return nil
}

func applyDurationEnv(name string, assign func(*durationpb.Duration)) error {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("invalid %s: empty duration", name)
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return fmt.Errorf("invalid %s %q: %w", name, raw, err)
	}
	assign(durationpb.New(d))
	return nil
}

func applyLifecycleEnvOverrides(gw *conf.Server_SandboxGateway) error {
	if err := applyDurationEnv(envMaxHotLifetime, func(d *durationpb.Duration) {
		gw.Provision.MaxHotLifetime = d
	}); err != nil {
		return err
	}

	if raw, ok := os.LookupEnv(envColdEnabled); ok {
		v, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("invalid %s %q: %w", envColdEnabled, raw, err)
		}
		gw.WorkspaceCold.Enabled = &v
	}

	if raw, ok := os.LookupEnv(envColdFailurePolicy); ok {
		switch strings.TrimSpace(raw) {
		case string(biz.ColdFailurePolicyRetain):
			v := string(biz.ColdFailurePolicyRetain)
			gw.WorkspaceCold.FailurePolicy = &v
		case string(biz.ColdFailurePolicyDelete):
			v := string(biz.ColdFailurePolicyDelete)
			gw.WorkspaceCold.FailurePolicy = &v
		default:
			return fmt.Errorf("invalid %s %q: must be RETAIN or DELETE", envColdFailurePolicy, raw)
		}
	}

	if raw, ok := os.LookupEnv(envColdMaxSizeBytes); ok {
		v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return fmt.Errorf("invalid %s %q: %w", envColdMaxSizeBytes, raw, err)
		}
		gw.WorkspaceCold.MaxSizeBytes = &v
	}

	if err := applyDurationEnv(envColdTimeout, func(d *durationpb.Duration) {
		gw.WorkspaceCold.Timeout = d
	}); err != nil {
		return err
	}

	if raw, ok := os.LookupEnv(envColdMaxConcurrent); ok {
		v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32)
		if err != nil {
			return fmt.Errorf("invalid %s %q: %w", envColdMaxConcurrent, raw, err)
		}
		v32 := int32(v)
		gw.WorkspaceCold.MaxConcurrent = &v32
	}

	if err := applyDurationEnv(envColdRetentionTTL, func(d *durationpb.Duration) {
		gw.WorkspaceCold.RetentionTtl = d
	}); err != nil {
		return err
	}

	if err := applyDurationEnv(envColdOrphanSweepInterval, func(d *durationpb.Duration) {
		gw.WorkspaceCold.OrphanSweepInterval = d
	}); err != nil {
		return err
	}

	if raw, ok := os.LookupEnv(envColdOSSKeyPrefix); ok {
		if gw.WorkspaceCold.Oss == nil {
			gw.WorkspaceCold.Oss = &conf.Server_WorkspaceColdOSS{}
		}
		gw.WorkspaceCold.Oss.KeyPrefix = &raw
	}

	return nil
}

func validateLifecycleConfig(gw *conf.Server_SandboxGateway) error {
	// Preserve legacy 0s sentinel for sandbox_ttl / inactive_ttl, but reject
	// explicit negative durations fail-fast.
	if gw.Provision.SandboxTtl != nil && gw.Provision.SandboxTtl.AsDuration() < 0 {
		return fmt.Errorf("provision.sandbox_ttl must not be negative (got %s)", gw.Provision.SandboxTtl.AsDuration())
	}
	if gw.InactiveTtl != nil && gw.InactiveTtl.AsDuration() < 0 {
		return fmt.Errorf("inactive_ttl must not be negative (got %s)", gw.InactiveTtl.AsDuration())
	}
	if gw.Provision.MaxHotLifetime != nil && gw.Provision.MaxHotLifetime.AsDuration() <= 0 {
		return fmt.Errorf("provision.max_hot_lifetime must be greater than 0 (got %s)", gw.Provision.MaxHotLifetime.AsDuration())
	}

	cold := gw.WorkspaceCold
	if cold == nil {
		return nil
	}
	if cold.FailurePolicy != nil {
		switch *cold.FailurePolicy {
		case string(biz.ColdFailurePolicyRetain), string(biz.ColdFailurePolicyDelete):
		default:
			return fmt.Errorf("workspace_cold.failure_policy must be RETAIN or DELETE (got %q)", *cold.FailurePolicy)
		}
	}
	if cold.MaxSizeBytes != nil && *cold.MaxSizeBytes <= 0 {
		return fmt.Errorf("workspace_cold.max_size_bytes must be greater than 0 (got %d)", *cold.MaxSizeBytes)
	}
	if cold.Timeout != nil && cold.Timeout.AsDuration() <= 0 {
		return fmt.Errorf("workspace_cold.timeout must be greater than 0 (got %s)", cold.Timeout.AsDuration())
	}
	if cold.MaxConcurrent != nil && *cold.MaxConcurrent <= 0 {
		return fmt.Errorf("workspace_cold.max_concurrent must be greater than 0 (got %d)", *cold.MaxConcurrent)
	}
	if cold.RetentionTtl != nil && cold.RetentionTtl.AsDuration() <= 0 {
		return fmt.Errorf("workspace_cold.retention_ttl must be greater than 0 (got %s)", cold.RetentionTtl.AsDuration())
	}
	if cold.OrphanSweepInterval != nil && cold.OrphanSweepInterval.AsDuration() <= 0 {
		return fmt.Errorf("workspace_cold.orphan_sweep_interval must be greater than 0 (got %s)", cold.OrphanSweepInterval.AsDuration())
	}

	if ossCfg := cold.GetOss(); ossCfg != nil && ossCfg.KeyPrefix != nil {
		if !biz.IsValidRelativeColdKeyPrefix(*ossCfg.KeyPrefix) {
			return fmt.Errorf("workspace_cold.oss.key_prefix must be a non-empty relative object key prefix (got %q)", *ossCfg.KeyPrefix)
		}
		normalized := biz.NormalizeColdKeyPrefix(*ossCfg.KeyPrefix)
		ossCfg.KeyPrefix = &normalized
	}
	return nil
}

func initSnapshotConfig(gw *conf.Server_SandboxGateway) {
	if gw.HomeSnapshot == nil {
		gw.HomeSnapshot = &conf.Server_HomeSnapshot{}
	}
	hs := gw.HomeSnapshot
	if hs.Enabled == nil {
		enabled := true
		hs.Enabled = &enabled
	}
	if hs.KeyPrefix == "" {
		hs.KeyPrefix = defaultSnapshotKeyPrefix
	} else {
		hs.KeyPrefix = biz.NormalizeColdKeyPrefix(hs.KeyPrefix)
	}
	if hs.MaxSizeBytes == 0 {
		hs.MaxSizeBytes = defaultSnapshotMaxSize
	}
	if hs.SnapshotTimeout == nil {
		hs.SnapshotTimeout = durationpb.New(defaultSnapshotTimeout)
	}
	if hs.MaxConcurrent <= 0 {
		hs.MaxConcurrent = defaultSnapshotMaxConcurrent
	}
}

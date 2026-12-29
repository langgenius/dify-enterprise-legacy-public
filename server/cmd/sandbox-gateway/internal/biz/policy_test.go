package biz

import (
	"testing"
	"time"

	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestResolveWorkspaceColdFailurePolicy(t *testing.T) {
	require.Equal(t, ColdFailurePolicyRetain, ResolveWorkspaceColdFailurePolicy(nil))
	require.Equal(t, ColdFailurePolicyRetain, ResolveWorkspaceColdFailurePolicy(&conf.Server_SandboxGateway{}))
	require.Equal(t, ColdFailurePolicyRetain, ResolveWorkspaceColdFailurePolicy(&conf.Server_SandboxGateway{
		WorkspaceCold: &conf.Server_WorkspaceCold{},
	}))
	require.Equal(t, ColdFailurePolicyRetain, ResolveWorkspaceColdFailurePolicy(&conf.Server_SandboxGateway{
		WorkspaceCold: &conf.Server_WorkspaceCold{
			FailurePolicy: proto.String("RETAIN"),
		},
	}))
	require.Equal(t, ColdFailurePolicyDelete, ResolveWorkspaceColdFailurePolicy(&conf.Server_SandboxGateway{
		WorkspaceCold: &conf.Server_WorkspaceCold{
			FailurePolicy: proto.String("DELETE"),
		},
	}))
	require.Equal(t, ColdFailurePolicyRetain, ResolveWorkspaceColdFailurePolicy(&conf.Server_SandboxGateway{
		WorkspaceCold: &conf.Server_WorkspaceCold{
			FailurePolicy: proto.String("UNKNOWN"),
		},
	}))
}

func TestResolveOSSColdConfigDefaultsOverridesAndNoMutation(t *testing.T) {
	homeStorage := &common.ObjectStorage{Type: "local", Local: &common.ObjectStorage_Local{Path: "/home"}}
	ossStorage := &common.ObjectStorage{Type: "local", Local: &common.ObjectStorage_Local{Path: "/oss"}}

	t.Run("defaults when everything unset", func(t *testing.T) {
		gw := &conf.Server_SandboxGateway{
			HomeSnapshot: &conf.Server_HomeSnapshot{Storage: homeStorage},
		}
		got := ResolveOSSColdConfig(gw)
		require.False(t, got.Enabled)
		require.Equal(t, homeStorage, got.Storage)
		require.Equal(t, DefaultColdKeyPrefix, got.KeyPrefix)
		require.Equal(t, DefaultColdMaxSize, got.MaxSizeBytes)
		require.Equal(t, DefaultColdTimeout, got.Timeout)
		require.Equal(t, DefaultColdMaxConcurrent, got.MaxConcurrent)
		require.Equal(t, DefaultSandboxTTL, got.RetentionTTL)
		require.Equal(t, DefaultColdOrphanSweepInterval, got.OrphanSweepInterval)
		require.Nil(t, gw.WorkspaceCold, "resolver must be side-effect-free")
	})

	t.Run("workspace_cold and workspace_cold.oss override defaults", func(t *testing.T) {
		gw := &conf.Server_SandboxGateway{
			Provision: &conf.Server_SandboxProvision{
				SandboxTtl: durationpb.New(4 * time.Hour),
			},
			HomeSnapshot: &conf.Server_HomeSnapshot{Storage: homeStorage},
			WorkspaceCold: &conf.Server_WorkspaceCold{
				Enabled:             proto.Bool(true),
				MaxSizeBytes:        proto.Int64(9999),
				Timeout:             durationpb.New(99 * time.Second),
				MaxConcurrent:       proto.Int32(9),
				RetentionTtl:        durationpb.New(48 * time.Hour),
				OrphanSweepInterval: durationpb.New(12 * time.Minute),
				Oss: &conf.Server_WorkspaceColdOSS{
					Storage:   ossStorage,
					KeyPrefix: proto.String("oss-prefix"),
				},
			},
		}
		got := ResolveOSSColdConfig(gw)
		require.True(t, got.Enabled)
		require.Equal(t, ossStorage, got.Storage)
		require.Equal(t, "oss-prefix/", got.KeyPrefix)
		require.Equal(t, int64(9999), got.MaxSizeBytes)
		require.Equal(t, 99*time.Second, got.Timeout)
		require.Equal(t, int32(9), got.MaxConcurrent)
		require.Equal(t, 48*time.Hour, got.RetentionTTL)
		require.Equal(t, 12*time.Minute, got.OrphanSweepInterval)
	})

	t.Run("workspace_cold behavior fields work with nil oss", func(t *testing.T) {
		gw := &conf.Server_SandboxGateway{
			HomeSnapshot: &conf.Server_HomeSnapshot{Storage: homeStorage},
			WorkspaceCold: &conf.Server_WorkspaceCold{
				Enabled:             proto.Bool(true),
				MaxSizeBytes:        proto.Int64(8192),
				Timeout:             durationpb.New(45 * time.Second),
				MaxConcurrent:       proto.Int32(3),
				RetentionTtl:        durationpb.New(6 * time.Hour),
				OrphanSweepInterval: durationpb.New(10 * time.Minute),
			},
		}
		got := ResolveOSSColdConfig(gw)
		require.True(t, got.Enabled)
		require.Equal(t, homeStorage, got.Storage)
		require.Equal(t, DefaultColdKeyPrefix, got.KeyPrefix)
		require.Equal(t, int64(8192), got.MaxSizeBytes)
		require.Equal(t, 45*time.Second, got.Timeout)
		require.Equal(t, int32(3), got.MaxConcurrent)
		require.Equal(t, 6*time.Hour, got.RetentionTTL)
		require.Equal(t, 10*time.Minute, got.OrphanSweepInterval)
		require.Nil(t, gw.WorkspaceCold.Oss, "resolver must not allocate workspace_cold.oss")
	})

	t.Run("retention_ttl nil falls back to explicit provision.sandbox_ttl", func(t *testing.T) {
		gw := &conf.Server_SandboxGateway{
			Provision: &conf.Server_SandboxProvision{
				SandboxTtl: durationpb.New(5 * time.Hour),
			},
			WorkspaceCold: &conf.Server_WorkspaceCold{
				Enabled: proto.Bool(true),
			},
		}
		got := ResolveOSSColdConfig(gw)
		require.Equal(t, 5*time.Hour, got.RetentionTTL)
	})

	t.Run("retention_ttl nil with enabled true and unset sandbox_ttl uses cold default", func(t *testing.T) {
		gw := &conf.Server_SandboxGateway{
			WorkspaceCold: &conf.Server_WorkspaceCold{
				Enabled: proto.Bool(true),
			},
		}
		got := ResolveOSSColdConfig(gw)
		require.Equal(t, DefaultColdSandboxTTL, got.RetentionTTL)
	})
}

func TestIsValidRelativeColdKeyPrefix(t *testing.T) {
	require.True(t, IsValidRelativeColdKeyPrefix("workspace-cold/"))
	require.True(t, IsValidRelativeColdKeyPrefix("a/b/c"))
	require.False(t, IsValidRelativeColdKeyPrefix(""))
	require.False(t, IsValidRelativeColdKeyPrefix("   "))
	require.False(t, IsValidRelativeColdKeyPrefix("."))
	require.False(t, IsValidRelativeColdKeyPrefix(".."))
	require.False(t, IsValidRelativeColdKeyPrefix("../escape"))
	require.False(t, IsValidRelativeColdKeyPrefix("/abs/prefix"))
}

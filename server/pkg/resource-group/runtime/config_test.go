package runtime

import (
	"testing"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestNewWorkerConfig_Defaults(t *testing.T) {
	cfg := NewWorkerConfig(&conf.Server{})
	if cfg.StateRefreshInterval != defaultStateRefreshInterval {
		t.Errorf("StateRefreshInterval = %v, want %v", cfg.StateRefreshInterval, defaultStateRefreshInterval)
	}
	if cfg.MetadataRefreshInterval != defaultMetadataRefreshInterval {
		t.Errorf("MetadataRefreshInterval = %v, want %v", cfg.MetadataRefreshInterval, defaultMetadataRefreshInterval)
	}
}

func TestNewWorkerConfig_CustomValues(t *testing.T) {
	s := &conf.Server{
		Enterprise: &conf.Server_Enterprise{
			ResourceGroupStateSamplingInterval:    durationpb.New(30 * time.Second),
			ResourceGroupMetadataSamplingInterval: durationpb.New(5 * time.Minute),
		},
	}
	cfg := NewWorkerConfig(s)
	if cfg.StateRefreshInterval != 30*time.Second {
		t.Errorf("StateRefreshInterval = %v, want 30s", cfg.StateRefreshInterval)
	}
	if cfg.MetadataRefreshInterval != 5*time.Minute {
		t.Errorf("MetadataRefreshInterval = %v, want 5m", cfg.MetadataRefreshInterval)
	}
}

func TestNewWorkerConfig_NilServer(t *testing.T) {
	cfg := NewWorkerConfig(nil)
	if cfg.StateRefreshInterval != defaultStateRefreshInterval {
		t.Errorf("StateRefreshInterval = %v, want %v", cfg.StateRefreshInterval, defaultStateRefreshInterval)
	}
	if cfg.MetadataRefreshInterval != defaultMetadataRefreshInterval {
		t.Errorf("MetadataRefreshInterval = %v, want %v", cfg.MetadataRefreshInterval, defaultMetadataRefreshInterval)
	}
}

func TestNewWorkerConfig_ZeroDurationIgnored(t *testing.T) {
	s := &conf.Server{
		Enterprise: &conf.Server_Enterprise{
			ResourceGroupStateSamplingInterval: durationpb.New(0),
		},
	}
	cfg := NewWorkerConfig(s)
	if cfg.StateRefreshInterval != defaultStateRefreshInterval {
		t.Errorf("zero duration should fall back to default, got %v", cfg.StateRefreshInterval)
	}
}

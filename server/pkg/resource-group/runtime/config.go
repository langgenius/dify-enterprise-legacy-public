package runtime

import (
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
)

const (
	defaultStateRefreshInterval    = 20 * time.Second
	defaultMetadataRefreshInterval = 10 * time.Minute
)

type WorkerConfig struct {
	Enabled                 bool
	StateRefreshInterval    time.Duration
	MetadataRefreshInterval time.Duration
}

func NewWorkerConfig(s *conf.Server) WorkerConfig {
	cfg := WorkerConfig{
		StateRefreshInterval:    defaultStateRefreshInterval,
		MetadataRefreshInterval: defaultMetadataRefreshInterval,
	}
	if e := s.GetEnterprise(); e != nil {
		cfg.Enabled = e.GetResourceGroupEnabled()
		if d := e.GetResourceGroupStateSamplingInterval(); d != nil && d.AsDuration() > 0 {
			cfg.StateRefreshInterval = d.AsDuration()
		}
		if d := e.GetResourceGroupMetadataSamplingInterval(); d != nil && d.AsDuration() > 0 {
			cfg.MetadataRefreshInterval = d.AsDuration()
		}
	}
	return cfg
}

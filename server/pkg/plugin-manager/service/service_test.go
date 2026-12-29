package service

import (
	"testing"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
)

func TestNewMarketplaceConfig_ZeroValueIsDisabled(t *testing.T) {
	data := &conf.Data{
		Marketplace: &conf.Data_Marketplace{
			Url: "https://example.test",
		},
	}

	cfg := NewMarketplaceConfig(data)

	if cfg.Enabled {
		t.Fatalf("expected proto3 zero-value Enabled to be false, got true")
	}
}

func TestNewMarketplaceConfig_PropagatesEnabled(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
	}{
		{"enabled true", true},
		{"enabled false", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := &conf.Data{
				Marketplace: &conf.Data_Marketplace{
					Url:     "https://example.test",
					Enabled: tt.enabled,
				},
			}

			cfg := NewMarketplaceConfig(data)

			if cfg.Url != "https://example.test" {
				t.Fatalf("Url = %q, want %q", cfg.Url, "https://example.test")
			}
			if cfg.Enabled != tt.enabled {
				t.Fatalf("Enabled = %v, want %v", cfg.Enabled, tt.enabled)
			}
		})
	}
}

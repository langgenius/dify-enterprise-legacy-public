package dsl_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func TestParseProviderIdentity(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
		plugin  string
		provND  string
	}{
		{name: "valid", raw: "langgenius/openai/openai", plugin: "langgenius/openai", provND: "openai"},
		{name: "trims", raw: "  langgenius/tavily/tavily  ", plugin: "langgenius/tavily", provND: "tavily"},
		{name: "two segments", raw: "langgenius/openai", wantErr: true},
		{name: "four segments", raw: "a/b/c/d", wantErr: true},
		{name: "blank segment", raw: "langgenius//openai", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := dsl.ParseProviderIdentity(tt.raw)
			if tt.wantErr {
				require.Error(t, err)
				assert.True(t, errors.Is(err, dsl.ErrProviderIDInvalid))
				var invalid *dsl.ProviderIDInvalidError
				require.True(t, errors.As(err, &invalid))
				assert.Equal(t, tt.raw, invalid.ProviderID)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.plugin, got.PluginID)
			assert.Equal(t, tt.provND, got.ProviderName)
		})
	}
}

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
)

type fakePluginResourceManager struct {
	plugincrd.PluginResourceManager
	dp *plugincrdv1.DifyPlugin
}

func (f *fakePluginResourceManager) GetPlugin(ctx context.Context, namespace, name string) (*plugincrdv1.DifyPlugin, error) {
	return f.dp, nil
}

type fakePluginInstanceConfigRepo struct {
	plugin.PluginInstanceConfigRepository
	configs []*plugin.PluginInstanceConfig
}

func (f *fakePluginInstanceConfigRepo) GetByPluginInstanceID(ctx context.Context, pluginInstanceId string) ([]*plugin.PluginInstanceConfig, error) {
	return f.configs, nil
}

func TestGetPluginInstanceConfig_DirtyFlag(t *testing.T) {
	dp := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "inst-1"},
	}

	tests := []struct {
		name      string
		configs   []*plugin.PluginInstanceConfig
		wantDirty bool
	}{
		{
			name:      "no configs",
			configs:   nil,
			wantDirty: false,
		},
		{
			name: "committed config is not dirty",
			configs: []*plugin.PluginInstanceConfig{
				{
					PluginInstanceID: "inst-1",
					Key:              plugin.KeyCpuLimit,
					Value:            "750m",
					SavedValue:       "750m",
					ConfigType:       plugin.ConfigTypeResource.String(),
					IsDirty:          false,
				},
			},
			wantDirty: false,
		},
		{
			name: "uncommitted config is dirty",
			configs: []*plugin.PluginInstanceConfig{
				{
					PluginInstanceID: "inst-1",
					Key:              plugin.KeyCpuLimit,
					Value:            "751m",
					SavedValue:       "750m",
					ConfigType:       plugin.ConfigTypeResource.String(),
					IsDirty:          true,
				},
			},
			wantDirty: true,
		},
		{
			name: "globally deleted config ignored",
			configs: []*plugin.PluginInstanceConfig{
				{
					PluginInstanceID: "inst-1",
					Key:              "OLD_GLOBAL_ENV",
					Value:            plugin.ValueGloballyDeleted,
					SavedValue:       plugin.ValueGloballyDeleted,
					ConfigType:       plugin.ConfigTypeEnv.String(),
					IsDirty:          true,
				},
			},
			wantDirty: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &pluginInstanceService{
				conf:       &conf.Server{PluginManager: &conf.Server_PluginManager{Namespace: "default"}},
				rm:         &fakePluginResourceManager{dp: dp},
				configRepo: &fakePluginInstanceConfigRepo{configs: tc.configs},
			}
			reply, err := svc.GetPluginInstanceConfig(context.Background(), &v1.PluginInstanceSimpleRequest{Id: "inst-1"})
			require.NoError(t, err)
			assert.Equal(t, tc.wantDirty, reply.Dirty)
		})
	}
}

func TestPluginInstanceStatusConverter(t *testing.T) {
	tests := []struct {
		name  string
		state plugincrdv1.PluginState
		want  v1.PluginInstanceStatus
	}{
		{"waiting image maps to init", plugincrdv1.PluginStateWaitingImage, v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_INIT},
		{"running maps to running", plugincrdv1.PluginStateRunning, v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_RUNNING},
		{"unmapped state falls back to unknown", plugincrdv1.PluginState("Bogus"), v1.PluginInstanceStatus_PLUGIN_INSTANCE_STATUS_UNKNOWN},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, pluginInstanceStatusConverter(tc.state))
		})
	}
}

package plugin

import (
	"context"
	"log/slog"
	"testing"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	appsv1 "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

var _ plugincrd.PluginResourceManager = &fakePluginResourceManager{}

type fakePluginResourceManager struct {
}

// AnnotatePlugin implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) AnnotatePlugin(ctx context.Context, p *plugincrdv1.DifyPlugin, key string, value string) error {
	return nil
}

// DeleteDifyPlugin implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) DeleteDifyPlugin(ctx context.Context, namespace string, pluginInstance string) error {
	return nil
}

// DeleteDifyPlugins implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) DeleteDifyPlugins(ctx context.Context, pluginUniqueIdentifier string) error {
	return nil
}

// GetDeployment implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) GetDeployment(ctx context.Context, p *plugincrdv1.DifyPlugin) (*appsv1.Deployment, error) {
	return nil, nil
}

// GetPlugin implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) GetPlugin(ctx context.Context, namespace string, pluginInstance string) (*plugincrdv1.DifyPlugin, error) {
	return nil, nil
}

// ListBuilderPods implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) ListBuilderPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	return nil, nil
}

// ListDifyPlugins implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) ListDifyPlugins(pluginUniqueIdentifier string) ([]*plugincrdv1.DifyPlugin, error) {
	return nil, nil
}

// ListRunnerPods implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) ListRunnerPods(p *plugincrdv1.DifyPlugin) ([]*v1.Pod, error) {
	return nil, nil
}

// PatchPluginConfig implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) PatchPluginConfig(ctx context.Context, p *plugincrdv1.DifyPlugin, config plugincrd.PluginConfig) error {
	return nil
}

// RestartPlugin implements plugincrd.PluginResourceManager.
func (f *fakePluginResourceManager) RestartPlugin(ctx context.Context, p *plugincrdv1.DifyPlugin) error {
	return nil
}

func (f *fakePluginResourceManager) ListAllDifyPlugins() ([]*plugincrdv1.DifyPlugin, error) {
	return []*plugincrdv1.DifyPlugin{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name: "dp-1",
				Annotations: map[string]string{
					plugincrd.AnnoKeyPluginUniqueIdentifier: "dp-1",
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name: "dp-2",
				Annotations: map[string]string{
					plugincrd.AnnoKeyPluginUniqueIdentifier: "dp-2",
				},
			},
		},
	}, nil
}

func prepareUsecase(t *testing.T) *PluginInstanceConfigUsecase {
	client, err := data.NewEnterpriseClientWithMigrateForTest(testdb.NewTestDataSource())
	assert.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(client).Close() })
	// clean up all plugin instance configs before each test
	client.PluginInstanceConfigs.Delete().Exec(t.Context())
	return NewPluginInstanceConfigUsecase(
		NewPluginInstanceConfigRepository(
			client,
		),
		slog.Default(),
		&fakePluginResourceManager{},
	)
}

func TestDeleteGlobalEnv(t *testing.T) {
	// deleting global env will not affect plugin instances that have their own env

	usecase := prepareUsecase(t)
	err := usecase.repo.CreateOrUpdateGlobalEnv(t.Context(), "A", "1")
	assert.NoError(t, err)

	err = usecase.SetEnv(t.Context(), "dp-1", "dp-1", "A", "2")
	assert.NoError(t, err)

	err = usecase.Commit(t.Context(), "dp-1")
	assert.NoError(t, err)

	err = usecase.DeleteGlobalEnv(t.Context(), "A")
	assert.NoError(t, err)

	dp1_A, err := usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, "2", dp1_A.Value)

	dp2_A, err := usecase.repo.GetByKey(t.Context(), "dp-2", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, ValueGloballyDeleted, dp2_A.Value)
}

func TestAbort(t *testing.T) {
	usecase := prepareUsecase(t)

	err := usecase.SetEnv(t.Context(), "dp-1", "dp-1", "A", "2")
	assert.NoError(t, err)

	usecase.Commit(t.Context(), "dp-1")
	assert.NoError(t, err)

	err = usecase.Abort(t.Context(), "dp-1")
	assert.NoError(t, err)

	dp1_A, err := usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, "2", dp1_A.Value)

	// set and abort without commit
	err = usecase.SetEnv(t.Context(), "dp-1", "dp-1", "A", "3")
	assert.NoError(t, err)

	err = usecase.Abort(t.Context(), "dp-1")
	assert.NoError(t, err)

	dp1_A, err = usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, "2", dp1_A.Value)

	// create and abort
	err = usecase.SetEnv(t.Context(), "dp-1", "dp-1", "B", "4")
	assert.NoError(t, err)
	assert.NoError(t, usecase.Abort(t.Context(), "dp-1"))

	dp1_B, err := usecase.repo.GetByKey(t.Context(), "dp-1", "B", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Nil(t, dp1_B)

	// create, commit and abort
	err = usecase.SetEnv(t.Context(), "dp-1", "dp-1", "C", "5")
	assert.NoError(t, err)
	assert.NoError(t, usecase.Commit(t.Context(), "dp-1"))
	assert.NoError(t, usecase.Abort(t.Context(), "dp-1"))

	dp1_C, err := usecase.repo.GetByKey(t.Context(), "dp-1", "C", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, "5", dp1_C.Value)
}

func TestEditAfterGlobalDeletion(t *testing.T) {
	usecase := prepareUsecase(t)

	// value marked as globally deleted are not aborted
	assert.NoError(t, usecase.DeleteGlobalEnv(t.Context(), "A"))

	assert.NoError(t, usecase.Abort(t.Context(), "dp-1"))

	dp1_A, err := usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, ValueGloballyDeleted, dp1_A.Value)

	// only deleted after commit
	usecase.Commit(t.Context(), "dp-1")
	assert.NoError(t, err)

	dp1_A, err = usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Nil(t, dp1_A)

	// Set value and abort after globally deleted
	// should be globally deleted
	assert.NoError(t, usecase.DeleteGlobalEnv(t.Context(), "A"))
	err = usecase.SetEnv(t.Context(), "dp-1", "dp-1", "A", "2")
	assert.NoError(t, err)
	assert.NoError(t, usecase.Abort(t.Context(), "dp-1"))

	dp1_A, err = usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, ValueGloballyDeleted, dp1_A.Value)

	// set value and commit after globally deleted
	// custom value should override globally deleted value
	assert.NoError(t, usecase.DeleteGlobalEnv(t.Context(), "A"))
	err = usecase.SetEnv(t.Context(), "dp-1", "dp-1", "A", "2")
	assert.NoError(t, err)
	assert.NoError(t, usecase.Commit(t.Context(), "dp-1"))

	dp1_A, err = usecase.repo.GetByKey(t.Context(), "dp-1", "A", ConfigTypeEnv.String())
	assert.NoError(t, err)
	assert.Equal(t, "2", dp1_A.Value)
}

func TestApplyTo_NormalEnvValues(t *testing.T) {
	// Test applying normal environment values
	dp := &plugincrdv1.DifyPlugin{
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{},
			},
		},
	}

	configSet := ConfigSet{
		NewEnvConfig("dp-1", "dp-1", "API_KEY", "secret123"),
		NewEnvConfig("dp-1", "dp-1", "DB_HOST", "localhost"),
		NewEnvConfig("dp-1", "dp-1", "PORT", "8080"),
	}

	err := configSet.ApplyTo(dp)
	assert.NoError(t, err)

	// Verify all envs are applied
	assert.Len(t, dp.Spec.Runner.K8sPod.Env, 3)

	envMap := make(map[string]string)
	for _, env := range dp.Spec.Runner.K8sPod.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "secret123", envMap["API_KEY"])
	assert.Equal(t, "localhost", envMap["DB_HOST"])
	assert.Equal(t, "8080", envMap["PORT"])
}

func TestApplyTo_DeletedEnvValue(t *testing.T) {
	// Test that __deleted__ value removes the env var
	dp := &plugincrdv1.DifyPlugin{
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{
					Env: []v1.EnvVar{
						{Name: "API_KEY", Value: "old_value"},
						{Name: "DB_HOST", Value: "localhost"},
					},
				},
			},
		},
	}

	configSet := ConfigSet{
		NewEnvConfig("dp-1", "dp-1", "API_KEY", ValueDeleted),
	}

	err := configSet.ApplyTo(dp)
	assert.NoError(t, err)

	// Verify API_KEY is removed
	assert.Len(t, dp.Spec.Runner.K8sPod.Env, 1)
	assert.Equal(t, "DB_HOST", dp.Spec.Runner.K8sPod.Env[0].Name)
	assert.Equal(t, "localhost", dp.Spec.Runner.K8sPod.Env[0].Value)
}

func TestApplyTo_GloballyDeletedEnvValue(t *testing.T) {
	// Test that __globally_deleted__ value removes the env var
	dp := &plugincrdv1.DifyPlugin{
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{
					Env: []v1.EnvVar{
						{Name: "GLOBAL_KEY", Value: "global_value"},
						{Name: "OTHER_KEY", Value: "other_value"},
					},
				},
			},
		},
	}

	configSet := ConfigSet{
		NewEnvConfig("dp-1", "dp-1", "GLOBAL_KEY", ValueGloballyDeleted),
	}

	err := configSet.ApplyTo(dp)
	assert.NoError(t, err)

	// Verify GLOBAL_KEY is removed
	assert.Len(t, dp.Spec.Runner.K8sPod.Env, 1)
	assert.Equal(t, "OTHER_KEY", dp.Spec.Runner.K8sPod.Env[0].Name)
	assert.Equal(t, "other_value", dp.Spec.Runner.K8sPod.Env[0].Value)
}

func TestApplyTo_OverrideExistingEnv(t *testing.T) {
	// Test overriding existing environment variables
	dp := &plugincrdv1.DifyPlugin{
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{
					Env: []v1.EnvVar{
						{Name: "API_KEY", Value: "old_secret"},
						{Name: "DB_HOST", Value: "old_host"},
					},
				},
			},
		},
	}

	configSet := ConfigSet{
		NewEnvConfig("dp-1", "dp-1", "API_KEY", "new_secret"),
		NewEnvConfig("dp-1", "dp-1", "NEW_VAR", "new_value"),
	}

	err := configSet.ApplyTo(dp)
	assert.NoError(t, err)

	// Verify envs are updated/added correctly
	assert.Len(t, dp.Spec.Runner.K8sPod.Env, 3)

	envMap := make(map[string]string)
	for _, env := range dp.Spec.Runner.K8sPod.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "new_secret", envMap["API_KEY"])
	assert.Equal(t, "old_host", envMap["DB_HOST"])
	assert.Equal(t, "new_value", envMap["NEW_VAR"])
}

func TestApplyTo_MixedOperations(t *testing.T) {
	// Test mixed operations: add, update, delete
	dp := &plugincrdv1.DifyPlugin{
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{
					Env: []v1.EnvVar{
						{Name: "KEEP_ME", Value: "keep_value"},
						{Name: "UPDATE_ME", Value: "old_value"},
						{Name: "DELETE_ME", Value: "delete_value"},
					},
				},
			},
		},
	}

	configSet := ConfigSet{
		NewEnvConfig("dp-1", "dp-1", "UPDATE_ME", "new_value"),
		NewEnvConfig("dp-1", "dp-1", "DELETE_ME", ValueDeleted),
		NewEnvConfig("dp-1", "dp-1", "ADD_ME", "added_value"),
	}

	err := configSet.ApplyTo(dp)
	assert.NoError(t, err)

	// Verify final state
	assert.Len(t, dp.Spec.Runner.K8sPod.Env, 3)

	envMap := make(map[string]string)
	for _, env := range dp.Spec.Runner.K8sPod.Env {
		envMap[env.Name] = env.Value
	}

	assert.Equal(t, "keep_value", envMap["KEEP_ME"])
	assert.Equal(t, "new_value", envMap["UPDATE_ME"])
	assert.Equal(t, "added_value", envMap["ADD_ME"])
	_, exists := envMap["DELETE_ME"]
	assert.False(t, exists, "DELETE_ME should not exist")
}

func TestApplyTo_DirtyVsClean(t *testing.T) {
	// Test that ApplyTo uses SavedValue when IsDirty=false and Value when IsDirty=true
	dp := &plugincrdv1.DifyPlugin{
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				K8sPod: plugincrdv1.K8sPod{},
			},
		},
	}

	// Create configs with different dirty states
	cleanConfig := &PluginInstanceConfig{
		PluginInstanceID:       "dp-1",
		PluginUniqueIdentifier: "dp-1",
		Key:                    "CLEAN_VAR",
		Value:                  "uncommitted_value", // This should NOT be applied
		SavedValue:             "committed_value",   // This SHOULD be applied
		ConfigType:             ConfigTypeEnv.String(),
		IsDirty:                false, // Clean - use SavedValue
	}

	dirtyConfig := &PluginInstanceConfig{
		PluginInstanceID:       "dp-1",
		PluginUniqueIdentifier: "dp-1",
		Key:                    "DIRTY_VAR",
		Value:                  "new_uncommitted_value", // This SHOULD be applied
		SavedValue:             "old_committed_value",   // This should NOT be applied
		ConfigType:             ConfigTypeEnv.String(),
		IsDirty:                true, // Dirty - use Value
	}

	configSet := ConfigSet{cleanConfig, dirtyConfig}

	err := configSet.ApplyTo(dp)
	assert.NoError(t, err)

	// Verify the correct values are applied
	assert.Len(t, dp.Spec.Runner.K8sPod.Env, 2)

	envMap := make(map[string]string)
	for _, env := range dp.Spec.Runner.K8sPod.Env {
		envMap[env.Name] = env.Value
	}

	// Clean config should use SavedValue
	assert.Equal(t, "committed_value", envMap["CLEAN_VAR"],
		"Clean config (IsDirty=false) should use SavedValue")

	// Dirty config should use Value
	assert.Equal(t, "new_uncommitted_value", envMap["DIRTY_VAR"],
		"Dirty config (IsDirty=true) should use Value")
}

package dr

import (
	"context"
	"log/slog"
	"sync"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/data"
	plugin_ent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// coordinatorSchemaCreateMu serialises Schema.Create calls across parallel tests.
var coordinatorSchemaCreateMu sync.Mutex

type testCoordinatorEnv struct {
	C  *Coordinator
	DB *plugin_ent.Client
}

func newTestCoordinator(t *testing.T) *testCoordinatorEnv {
	t.Helper()

	dataClient, err := data.NewPluginClient(testdb.NewUniqueTestDataSource())
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*plugin_ent.Client)(dataClient).Close() })

	coordinatorSchemaCreateMu.Lock()
	err = dataClient.Schema.Create(context.Background())
	coordinatorSchemaCreateMu.Unlock()
	require.NoError(t, err)

	stateRepo := NewDesiredStateRepo(dataClient)
	configRepo := NewDesiredConfigRepo(dataClient)
	seqRepo := NewInstanceSeqRepo(dataClient)

	c := NewCoordinator(stateRepo, configRepo, seqRepo, slog.Default(), true)
	return &testCoordinatorEnv{C: c, DB: dataClient}
}

func TestCoordinator_Install(t *testing.T) {
	t.Parallel()

	t.Run("first_install_allocates_seq1_and_plain_instance_name", func(t *testing.T) {
		env := newTestCoordinator(t)
		ctx := context.Background()

		pluginID := "my-plugin"
		pluginUID := "uid-001"
		displayName := "My Plugin"
		builder := "default"

		result, err := env.C.Install(ctx, pluginID, pluginUID, displayName, builder)
		require.NoError(t, err)
		require.NotNil(t, result)

		assert.Equal(t, pluginID, result.InstanceName)
		assert.Equal(t, int64(1), result.Seq)

		// Desired state row must exist.
		state, err := env.DB.PluginDesiredState.Get(ctx, pluginID)
		require.NoError(t, err)
		assert.Equal(t, pluginUID, state.PluginUID)
		assert.Equal(t, pluginID, state.PluginID)
		assert.Equal(t, displayName, state.DisplayName)
		assert.Equal(t, builder, state.Builder)
		assert.Nil(t, state.DeletedAt)

		// Desired config row must exist.
		config, err := env.DB.PluginDesiredConfig.Get(ctx, pluginID)
		require.NoError(t, err)
		assert.Equal(t, pluginUID, config.PluginUID)
	})

	t.Run("second_install_allocates_seq2_with_double_dash_suffix", func(t *testing.T) {
		env := newTestCoordinator(t)
		ctx := context.Background()

		pluginID := "my-plugin"
		pluginUID1 := "uid-001"
		pluginUID2 := "uid-002"

		first, err := env.C.Install(ctx, pluginID, pluginUID1, "First", "default")
		require.NoError(t, err)
		require.NotNil(t, first)
		assert.Equal(t, pluginID, first.InstanceName)
		assert.Equal(t, int64(1), first.Seq)

		second, err := env.C.Install(ctx, pluginID, pluginUID2, "Second", "default")
		require.NoError(t, err)
		require.NotNil(t, second)
		assert.Equal(t, "my-plugin--2", second.InstanceName)
		assert.Equal(t, int64(2), second.Seq)

		// Both desired state rows must exist with distinct instance names.
		state1, err := env.DB.PluginDesiredState.Get(ctx, pluginID)
		require.NoError(t, err)
		assert.Equal(t, pluginUID1, state1.PluginUID)

		state2, err := env.DB.PluginDesiredState.Get(ctx, "my-plugin--2")
		require.NoError(t, err)
		assert.Equal(t, pluginUID2, state2.PluginUID)
	})

	t.Run("partial_failure_rolls_back_state_and_seq", func(t *testing.T) {
		// Pre-seed a PluginDesiredConfig row whose ID matches the first instance
		// name that Install will try to create (pluginID when seq=1). This makes
		// txConfig.Create fail with a unique constraint error, exercising the
		// transactional rollback path.
		env := newTestCoordinator(t)
		ctx := context.Background()

		pluginID := "atomic-plugin"
		pluginUID := "uid-atomic"

		// Seed a conflicting config row so txConfig.Create will get a duplicate-key error.
		require.NoError(t, env.DB.PluginDesiredConfig.Create().
			SetID(pluginID).
			SetPluginUID("pre-existing").
			Exec(ctx),
		)

		_, err := env.C.Install(ctx, pluginID, pluginUID, "Atomic Plugin", "default")
		require.Error(t, err, "Install must fail when txConfig.Create hits a duplicate key")

		// Rollback must have undone txState.Insert — no desired_state row.
		_, stateErr := env.DB.PluginDesiredState.Get(ctx, pluginID)
		assert.True(t, plugin_ent.IsNotFound(stateErr), "desired_state row must be absent after rollback")

		// Rollback must have undone txSeq.AllocateInstanceName — no seq row.
		_, seqErr := env.DB.PluginInstanceSeq.Get(ctx, pluginID)
		assert.True(t, plugin_ent.IsNotFound(seqErr), "seq row must be absent after rollback")

		// After removing the conflicting config, a fresh Install must succeed
		// with seq=1 — confirming the sequence counter was truly rolled back.
		require.NoError(t, env.DB.PluginDesiredConfig.DeleteOneID(pluginID).Exec(ctx))

		result, err := env.C.Install(ctx, pluginID, pluginUID, "Atomic Plugin", "default")
		require.NoError(t, err)
		require.NotNil(t, result)
		assert.Equal(t, pluginID, result.InstanceName, "instance name must be plain pluginID for seq=1")
		assert.Equal(t, int64(1), result.Seq)
	})

	t.Run("disabled_coordinator_returns_nil", func(t *testing.T) {
		env := newTestCoordinator(t)
		// Disable after setup to share the same DB wiring.
		env.C.enabled = false
		ctx := context.Background()

		result, err := env.C.Install(ctx, "plugin-x", "uid-x", "X", "default")
		require.NoError(t, err)
		assert.Nil(t, result)
	})
}

func TestCoordinator_Uninstall(t *testing.T) {
	t.Parallel()

	t.Run("soft_deletes_state_and_config_by_plugin_uid", func(t *testing.T) {
		t.Parallel()
		env := newTestCoordinator(t)
		ctx := context.Background()

		// Install two distinct plugins sharing the same pluginUID.
		_, err := env.C.Install(ctx, "plugin-a", "shared-uid", "Plugin A", "default")
		require.NoError(t, err)
		_, err = env.C.Install(ctx, "plugin-b", "shared-uid", "Plugin B", "default")
		require.NoError(t, err)

		require.NoError(t, env.C.Uninstall(ctx, "shared-uid"))

		// Both state rows must be soft-deleted.
		stateA, err := env.DB.PluginDesiredState.Get(ctx, "plugin-a")
		require.NoError(t, err)
		assert.NotNil(t, stateA.DeletedAt, "state for plugin-a must be soft-deleted")

		stateB, err := env.DB.PluginDesiredState.Get(ctx, "plugin-b")
		require.NoError(t, err)
		assert.NotNil(t, stateB.DeletedAt, "state for plugin-b must be soft-deleted")

		// Both config rows must be soft-deleted.
		cfgA, err := env.DB.PluginDesiredConfig.Get(ctx, "plugin-a")
		require.NoError(t, err)
		assert.NotNil(t, cfgA.DeletedAt, "config for plugin-a must be soft-deleted")

		cfgB, err := env.DB.PluginDesiredConfig.Get(ctx, "plugin-b")
		require.NoError(t, err)
		assert.NotNil(t, cfgB.DeletedAt, "config for plugin-b must be soft-deleted")
	})

	t.Run("noop_for_unknown_plugin_uid", func(t *testing.T) {
		t.Parallel()
		env := newTestCoordinator(t)
		ctx := context.Background()

		// No rows exist for this UID — must succeed without error.
		require.NoError(t, env.C.Uninstall(ctx, "nonexistent-uid"))
	})

	t.Run("disabled_coordinator_returns_nil", func(t *testing.T) {
		t.Parallel()
		env := newTestCoordinator(t)
		env.C.enabled = false
		ctx := context.Background()

		require.NoError(t, env.C.Uninstall(ctx, "any-uid"))
	})
}

func TestCoordinator_DeleteInstance(t *testing.T) {
	t.Parallel()

	t.Run("soft_deletes_state_and_config_for_instance", func(t *testing.T) {
		t.Parallel()
		env := newTestCoordinator(t)
		ctx := context.Background()

		result, err := env.C.Install(ctx, "del-plugin", "uid-del", "Del Plugin", "default")
		require.NoError(t, err)
		require.NotNil(t, result)

		require.NoError(t, env.C.DeleteInstance(ctx, result.InstanceName))

		state, err := env.DB.PluginDesiredState.Get(ctx, result.InstanceName)
		require.NoError(t, err)
		assert.NotNil(t, state.DeletedAt, "state must be soft-deleted")

		cfg, err := env.DB.PluginDesiredConfig.Get(ctx, result.InstanceName)
		require.NoError(t, err)
		assert.NotNil(t, cfg.DeletedAt, "config must be soft-deleted")
	})

	t.Run("noop_for_missing_instance", func(t *testing.T) {
		t.Parallel()
		env := newTestCoordinator(t)
		ctx := context.Background()

		// SoftDelete on a nonexistent row is a no-op; must not return an error.
		require.NoError(t, env.C.DeleteInstance(ctx, "ghost-instance"))
	})

	t.Run("disabled_coordinator_returns_nil", func(t *testing.T) {
		t.Parallel()
		env := newTestCoordinator(t)
		env.C.enabled = false
		ctx := context.Background()

		require.NoError(t, env.C.DeleteInstance(ctx, "any-instance"))
	})
}

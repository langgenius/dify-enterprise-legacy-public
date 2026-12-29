package dr

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

// InstallResult holds the output of a successful Install call.
type InstallResult struct {
	InstanceName string
	Seq          int64
}

// Coordinator orchestrates writes to the desired_state and desired_config
// tables. All methods are no-ops when plugin DR is disabled.
type Coordinator struct {
	stateRepo  DesiredStateRepo
	configRepo DesiredConfigRepo
	seqRepo    InstanceSeqRepo
	logger     *slog.Logger
	enabled    bool
}

// NewCoordinator creates a Coordinator.
func NewCoordinator(
	stateRepo DesiredStateRepo,
	configRepo DesiredConfigRepo,
	seqRepo InstanceSeqRepo,
	logger *slog.Logger,
	enabled bool,
) *Coordinator {
	return &Coordinator{
		stateRepo:  stateRepo,
		configRepo: configRepo,
		seqRepo:    seqRepo,
		logger:     logger.With("component", "dr.Coordinator"),
		enabled:    enabled,
	}
}

// Enabled returns whether plugin DR is active.
func (c *Coordinator) Enabled() bool {
	return c.enabled
}

// Install allocates an instance name and inserts desired state + config inside
// a transaction. Returns the allocated instance name.
func (c *Coordinator) Install(ctx context.Context, pluginID, pluginUID, displayName, builder string) (*InstallResult, error) {
	if !c.enabled {
		return nil, nil
	}

	// NOTE: tx.Client() returns a new ent client that does NOT inherit hooks
	// registered on the original client (e.g. version-guard). This is
	// acceptable because Install only performs Create operations, which the
	// version-guard explicitly skips (OpCreate). If future transaction code
	// adds Update calls, hooks must be re-registered on txClient.

	var instanceName string
	var seq int64
	err := data.WithTx3(
		ctx,
		c.seqRepo,
		c.stateRepo,
		c.configRepo,
		func(ctx context.Context, txSeq InstanceSeqRepo, txState DesiredStateRepo, txConfig DesiredConfigRepo) error {
			innerInstanceName, innerSeq, err := txSeq.AllocateInstanceName(ctx, pluginID)
			if err != nil {
				return err
			}
			if err = txState.Insert(ctx, InsertStateInput{
				InstanceName: innerInstanceName,
				PluginUID:    pluginUID,
				PluginID:     pluginID,
				DisplayName:  displayName,
				Builder:      builder,
			}); err != nil {
				return err
			}

			if err = txConfig.Create(ctx, innerInstanceName, pluginUID); err != nil {
				return err
			}

			instanceName = innerInstanceName
			seq = innerSeq
			return nil
		},
	)
	if err != nil {
		return nil, fmt.Errorf("dr install: %w", err)
	}
	c.logger.Info("DR install completed",
		"instance_name", instanceName,
		"plugin_id", pluginID,
		"plugin_uid", pluginUID,
		"seq", seq,
	)

	return &InstallResult{
		InstanceName: instanceName,
		Seq:          seq,
	}, nil
}

// Uninstall soft-deletes both desired state and config rows for the given
// plugin UID inside a transaction.
func (c *Coordinator) Uninstall(ctx context.Context, pluginUID string) error {
	if !c.enabled {
		return nil
	}

	var stateCount, configCount int
	err := data.WithTx2(
		ctx,
		c.stateRepo,
		c.configRepo,
		func(ctx context.Context, txState DesiredStateRepo, txConfig DesiredConfigRepo) error {
			var err error
			stateCount, err = txState.SoftDeleteByPluginUID(ctx, pluginUID)
			if err != nil {
				return fmt.Errorf("soft delete state: %w", err)
			}
			configCount, err = txConfig.SoftDeleteByPluginUID(ctx, pluginUID)
			if err != nil {
				return fmt.Errorf("soft delete config: %w", err)
			}
			return nil
		},
	)
	if err != nil {
		return fmt.Errorf("dr uninstall: %w", err)
	}

	c.logger.Info("DR uninstall completed",
		"plugin_uid", pluginUID,
		"state_count", stateCount,
		"config_count", configCount,
	)
	return nil
}

// DeleteInstance soft-deletes both desired state and config rows for a single
// instance by instance name inside a transaction. Called when a plugin CRD is
// manually deleted.
func (c *Coordinator) DeleteInstance(ctx context.Context, instanceName string) error {
	if !c.enabled {
		return nil
	}

	err := data.WithTx2(
		ctx,
		c.stateRepo,
		c.configRepo,
		func(ctx context.Context, txState DesiredStateRepo, txConfig DesiredConfigRepo) error {
			if err := txState.SoftDelete(ctx, instanceName); err != nil {
				return fmt.Errorf("soft delete state: %w", err)
			}
			if err := txConfig.SoftDelete(ctx, instanceName); err != nil {
				return fmt.Errorf("soft delete config: %w", err)
			}
			return nil
		},
	)
	if err != nil {
		return fmt.Errorf("dr delete instance %s: %w", instanceName, err)
	}

	c.logger.Info("DR delete instance completed", "instance_name", instanceName)
	return nil
}

// Restart bumps the generation on the desired state for the given instance.
func (c *Coordinator) Restart(ctx context.Context, instanceName string) error {
	if !c.enabled {
		return nil
	}

	if err := c.stateRepo.TouchRestart(ctx, instanceName); err != nil {
		return fmt.Errorf("dr restart %s: %w", instanceName, err)
	}

	c.logger.Info("DR restart completed", "instance_name", instanceName)
	return nil
}

// ConfigChange performs a CAS update on the desired config for the given instance.
func (c *Coordinator) ConfigChange(ctx context.Context, instanceName string, expectedVer int64, envJSON, resourceJSON string, replica int) error {
	if !c.enabled {
		return nil
	}

	if err := c.configRepo.CASUpdate(ctx, instanceName, expectedVer, envJSON, resourceJSON, replica); err != nil {
		return fmt.Errorf("dr config change %s: %w", instanceName, err)
	}

	c.logger.Info("DR config change completed", "instance_name", instanceName)
	return nil
}

// SyncConfig reads the current desired_config version and overwrites env,
// resource, and replica fields. Used during restart to sync the committed
// config snapshot to the DR desired_config table.
func (c *Coordinator) SyncConfig(ctx context.Context, instanceName, envJSON, resourceJSON string, replica int) error {
	if !c.enabled {
		return nil
	}

	cfg, err := c.configRepo.Get(ctx, instanceName)
	if err != nil {
		return fmt.Errorf("dr sync config %s: get current: %w", instanceName, err)
	}
	if cfg == nil {
		// No config row means DR wasn't set up for this instance (pre-DR install).
		c.logger.Debug("DR sync config skipped: no config row", "instance_name", instanceName)
		return nil
	}

	if err := c.configRepo.CASUpdate(ctx, instanceName, cfg.ConfigVersion, envJSON, resourceJSON, replica); err != nil {
		return fmt.Errorf("dr sync config %s: %w", instanceName, err)
	}

	c.logger.Info("DR sync config completed", "instance_name", instanceName)
	return nil
}

// UpdateReplica reads the current desired_config and updates only the replica
// count. Used by ScalePluginInstance.
func (c *Coordinator) UpdateReplica(ctx context.Context, instanceName string, replica int) error {
	if !c.enabled {
		return nil
	}

	cfg, err := c.configRepo.Get(ctx, instanceName)
	if err != nil {
		return fmt.Errorf("dr update replica %s: get current: %w", instanceName, err)
	}
	if cfg == nil {
		c.logger.Debug("DR update replica skipped: no config row", "instance_name", instanceName)
		return nil
	}

	if err := c.configRepo.CASUpdate(ctx, instanceName, cfg.ConfigVersion, cfg.EnvJSON, cfg.ResourceJSON, replica); err != nil {
		return fmt.Errorf("dr update replica %s: %w", instanceName, err)
	}

	c.logger.Info("DR update replica completed", "instance_name", instanceName, "replica", replica)
	return nil
}

// SetImageRef sets the image reference on the desired state and increments
// the generation. Called when a plugin build completes successfully.
func (c *Coordinator) SetImageRef(ctx context.Context, instanceName, imageRef string) error {
	if !c.enabled {
		return nil
	}

	if err := c.stateRepo.SetImageRef(ctx, instanceName, imageRef); err != nil {
		return fmt.Errorf("dr set image ref %s: %w", instanceName, err)
	}

	c.logger.Info("DR set image ref completed", "instance_name", instanceName, "image_ref", imageRef)
	return nil
}

// MarkFailed soft-deletes the desired state for the given instance.
// Called when a plugin build fails or times out.
func (c *Coordinator) MarkFailed(ctx context.Context, instanceName string) error {
	if !c.enabled {
		return nil
	}

	if err := c.stateRepo.SoftDelete(ctx, instanceName); err != nil {
		return fmt.Errorf("dr mark failed %s: %w", instanceName, err)
	}

	c.logger.Info("DR mark failed completed", "instance_name", instanceName)
	return nil
}

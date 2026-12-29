package plugin

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"entgo.io/ent/dialect/sql"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/plugininstanceconfigs"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// convertEntToBizConfig converts ent PluginInstanceConfigs to biz PluginInstanceConfig
func convertEntToBizConfig(entConfig *ent.PluginInstanceConfigs) *PluginInstanceConfig {
	return &PluginInstanceConfig{
		PluginInstanceID:       entConfig.PluginInstanceID,
		PluginUniqueIdentifier: entConfig.PluginUniqueIdentifier,
		Key:                    entConfig.Key,
		Value:                  entConfig.Value,
		ConfigType:             string(entConfig.ConfigType),
		CreatedAt:              entConfig.CreatedAt,
		IsDirty:                entConfig.IsDirty,
		SavedValue:             entConfig.SavedValue,
	}
}

type PluginInstanceConfigRepository interface {
	data.TransactionalRepository[PluginInstanceConfigRepository]
	// CreateOrUpdate will create or update the config of given plugin instance id, config key and config type.
	CreateOrUpdate(ctx context.Context, config ...*PluginInstanceConfig) error
	// DeleteAll will delete all the configs of given plugin instance id.
	DeleteAll(ctx context.Context, pluginInstanceID string) error
	DeleteAllByPluginUniqueIdentifier(ctx context.Context, pluginUniqueIdentifier string) error
	DeleteByType(ctx context.Context, pluginInstanceID string, configType ConfigType) error
	// GetByPluginInstanceID retrieves all configs for a given plugin instance ID
	GetByPluginInstanceID(ctx context.Context, pluginInstanceID string) ([]*PluginInstanceConfig, error)
	// GetByKey retrieves a specific config by plugin instance ID, key, and config type
	GetByKey(ctx context.Context, pluginInstanceID, key, configType string) (*PluginInstanceConfig, error)
	DeleteByKey(ctx context.Context, pluginInstanceID, key, configType string) error

	ListGlobalEnv(ctx context.Context) ([]*PluginInstanceConfig, error)
	CreateOrUpdateGlobalEnv(ctx context.Context, name, value string) error
	DeleteGlobalEnv(ctx context.Context, name string) error
}

func (c ConfigSet) ApplyTo(dp *plugincrdv1.DifyPlugin) error {
	if dp == nil {
		return fmt.Errorf("dify plugin is nil")
	}
	for _, config := range c {
		if config == nil {
			continue // Skip nil configs
		}
		// Use SavedValue if not dirty (committed), otherwise use Value (uncommitted)
		valueToApply := config.Value
		if !config.IsDirty {
			valueToApply = config.SavedValue
		}
		if config.ConfigType == ConfigTypeEnv.String() {
			if err := applyEnv(dp, config.Key, valueToApply); err != nil {
				return fmt.Errorf("failed to apply env config %s: %w", config.Key, err)
			}
		} else if config.ConfigType == ConfigTypeResource.String() {
			if err := applyResource(dp, config.Key, valueToApply); err != nil {
				return fmt.Errorf("failed to apply resource config %s: %w", config.Key, err)
			}
		}
	}
	return nil
}

func applyResource(dp *plugincrdv1.DifyPlugin, key, value string) error {
	if key == "" {
		return nil
	}
	if value == "" {
		return nil
	}

	quantity, err := resource.ParseQuantity(value)
	if err != nil {
		return fmt.Errorf("failed to parse resource quantity '%s': %w", value, err)
	}

	// Initialize ResourceList maps if they are nil
	if dp.Spec.Resources.Limits == nil {
		dp.Spec.Resources.Limits = make(v1.ResourceList)
	}
	if dp.Spec.Resources.Requests == nil {
		dp.Spec.Resources.Requests = make(v1.ResourceList)
	}

	// Apply resource values using direct assignment to ResourceList
	switch key {
	case KeyCpuLimit:
		dp.Spec.Resources.Limits[v1.ResourceCPU] = quantity
	case KeyMemoryLimit:
		dp.Spec.Resources.Limits[v1.ResourceMemory] = quantity
	case KeyCpuRequest:
		dp.Spec.Resources.Requests[v1.ResourceCPU] = quantity
	case KeyMemoryRequest:
		dp.Spec.Resources.Requests[v1.ResourceMemory] = quantity
	default:
		return fmt.Errorf("unknown resource key: %s", key)
	}

	return nil
}

func applyEnv(dp *plugincrdv1.DifyPlugin, key, value string) error {
	if key == "" {
		return nil
	}

	if value == ValueDeleted || value == ValueGloballyDeleted {
		dp.Spec.Runner.K8sPod.Env = slice.Filter(dp.Spec.Runner.K8sPod.Env, func(env v1.EnvVar) bool {
			return env.Name != key
		})
	} else {
		// remove, then append
		dp.Spec.Runner.K8sPod.Env = slice.Filter(dp.Spec.Runner.K8sPod.Env, func(env v1.EnvVar) bool {
			return env.Name != key
		})
		dp.Spec.Runner.K8sPod.Env = append(dp.Spec.Runner.K8sPod.Env, v1.EnvVar{
			Name:  key,
			Value: value,
		})
	}

	return nil
}

// Factory functions for creating PluginInstanceConfig

// NewEnvConfig creates a new environment configuration
func NewEnvConfig(pluginInstanceID, pluginUniqueIdentifier, key, value string) *PluginInstanceConfig {
	return &PluginInstanceConfig{
		PluginInstanceID:       pluginInstanceID,
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Key:                    key,
		Value:                  value,
		ConfigType:             ConfigTypeEnv.String(),
		CreatedAt:              time.Now(),
		IsDirty:                true,
	}
}

// NewCpuRequestConfig creates a new CPU request resource configuration
func NewCpuRequestConfig(pluginInstanceID, pluginUniqueIdentifier, value string) *PluginInstanceConfig {
	return &PluginInstanceConfig{
		PluginInstanceID:       pluginInstanceID,
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Key:                    KeyCpuRequest,
		Value:                  value,
		ConfigType:             ConfigTypeResource.String(),
		CreatedAt:              time.Now(),
		IsDirty:                true,
	}
}

// NewCpuLimitConfig creates a new CPU limit resource configuration
func NewCpuLimitConfig(pluginInstanceID, pluginUniqueIdentifier, value string) *PluginInstanceConfig {
	return &PluginInstanceConfig{
		PluginInstanceID:       pluginInstanceID,
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Key:                    KeyCpuLimit,
		Value:                  value,
		ConfigType:             ConfigTypeResource.String(),
		CreatedAt:              time.Now(),
		IsDirty:                true,
	}
}

// NewMemoryRequestConfig creates a new memory request resource configuration
func NewMemoryRequestConfig(pluginInstanceID, pluginUniqueIdentifier, value string) *PluginInstanceConfig {
	return &PluginInstanceConfig{
		PluginInstanceID:       pluginInstanceID,
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Key:                    KeyMemoryRequest,
		Value:                  value,
		ConfigType:             ConfigTypeResource.String(),
		CreatedAt:              time.Now(),
		IsDirty:                true,
	}
}

// NewMemoryLimitConfig creates a new memory limit resource configuration
func NewMemoryLimitConfig(pluginInstanceID, pluginUniqueIdentifier, value string) *PluginInstanceConfig {
	return &PluginInstanceConfig{
		PluginInstanceID:       pluginInstanceID,
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Key:                    KeyMemoryLimit,
		Value:                  value,
		ConfigType:             ConfigTypeResource.String(),
		CreatedAt:              time.Now(),
	}
}

type pluginInstanceConfigRepository struct {
	client *ent.Client
	tx     *ent.Tx
}

// CreateOrUpdateGlobalEnv implements PluginInstanceConfigRepository.
func (p *pluginInstanceConfigRepository) CreateOrUpdateGlobalEnv(ctx context.Context, name string, value string) error {
	config := NewEnvConfig(globalPluginInstanceId, globalPluginUniqueIdentifier, name, value)
	// delete all globally deleted record with same name
	_, err := p.client.
		PluginInstanceConfigs.
		Delete().
		Where(
			plugininstanceconfigs.ConfigTypeEQ(plugininstanceconfigs.ConfigType(ConfigTypeEnv.String())),
			plugininstanceconfigs.KeyEQ(name),
			plugininstanceconfigs.ValueEQ(ValueGloballyDeleted),
		).Exec(ctx)
	if err != nil {
		return err
	}
	return p.CreateOrUpdate(ctx, config)
}

// DeleteGlobalEnv implements PluginInstanceConfigRepository.
func (p *pluginInstanceConfigRepository) DeleteGlobalEnv(ctx context.Context, name string) error {
	return p.DeleteByKey(ctx, globalPluginInstanceId, name, ConfigTypeEnv.String())
}

// ListGlobalEnv implements PluginInstanceConfigRepository.
func (p *pluginInstanceConfigRepository) ListGlobalEnv(ctx context.Context) ([]*PluginInstanceConfig, error) {
	return p.GetByPluginInstanceID(ctx, globalPluginInstanceId)
}

// CreateOrUpdate implements biz.PluginInstanceConfigRepository.
func (p *pluginInstanceConfigRepository) CreateOrUpdate(ctx context.Context, configs ...*PluginInstanceConfig) error {
	for _, config := range configs {
		if err := config.Verify(); err != nil {
			return err
		}
	}

	for _, config := range configs {
		// Check if config exists
		existing, err := p.client.PluginInstanceConfigs.
			Query().
			Where(
				plugininstanceconfigs.PluginInstanceIDEQ(config.PluginInstanceID),
				plugininstanceconfigs.KeyEQ(config.Key),
				plugininstanceconfigs.ConfigTypeEQ(plugininstanceconfigs.ConfigType(config.ConfigType)),
			).
			First(ctx)

		if err != nil && !ent.IsNotFound(err) {
			return err
		}

		if existing != nil {
			// Update existing config
			_, err = existing.Update().
				SetValue(config.Value).
				SetSavedValue(config.SavedValue).
				SetIsDirty(config.IsDirty).
				SetPluginUniqueIdentifier(config.PluginUniqueIdentifier).
				Save(ctx)
			if err != nil {
				return err
			}
		} else {
			// Create new config
			_, err = p.client.PluginInstanceConfigs.
				Create().
				SetPluginInstanceID(config.PluginInstanceID).
				SetPluginUniqueIdentifier(config.PluginUniqueIdentifier).
				SetKey(config.Key).
				SetValue(config.Value).
				SetSavedValue(config.SavedValue).
				SetIsDirty(config.IsDirty).
				SetConfigType(plugininstanceconfigs.ConfigType(config.ConfigType)).
				SetCreatedAt(time.Now()).
				Save(ctx)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteAll implements biz.PluginInstanceConfigRepository.
func (p *pluginInstanceConfigRepository) DeleteAll(ctx context.Context, pluginInstanceID string) error {
	_, err := p.client.PluginInstanceConfigs.
		Delete().
		Where(plugininstanceconfigs.PluginInstanceIDEQ(pluginInstanceID)).
		Exec(ctx)
	return err
}

// DeleteAllByPluginUniqueIdentifier will delete all the configs of given plugin unique identifier.
func (p *pluginInstanceConfigRepository) DeleteAllByPluginUniqueIdentifier(ctx context.Context, pluginUniqueIdentifier string) error {
	_, err := p.client.PluginInstanceConfigs.
		Delete().
		Where(plugininstanceconfigs.PluginUniqueIdentifierEQ(pluginUniqueIdentifier)).
		Exec(ctx)
	return err
}

// GetByPluginInstanceID retrieves all configs for a given plugin instance ID
func (p *pluginInstanceConfigRepository) GetByPluginInstanceID(ctx context.Context, pluginInstanceID string) ([]*PluginInstanceConfig, error) {
	entConfigs, err := p.client.PluginInstanceConfigs.
		Query().
		Where(plugininstanceconfigs.PluginInstanceIDEQ(pluginInstanceID)).
		Order(plugininstanceconfigs.ByCreatedAt(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		return nil, err
	}

	configs := make([]*PluginInstanceConfig, 0, len(entConfigs))
	for _, entConfig := range entConfigs {
		configs = append(configs, convertEntToBizConfig(entConfig))
	}
	return configs, nil
}

// GetByKey retrieves a specific config by plugin instance ID, key, and config type
func (p *pluginInstanceConfigRepository) GetByKey(ctx context.Context, pluginInstanceID, key, configType string) (*PluginInstanceConfig, error) {
	entConfig, err := p.client.PluginInstanceConfigs.
		Query().
		Where(
			plugininstanceconfigs.PluginInstanceIDEQ(pluginInstanceID),
			plugininstanceconfigs.KeyEQ(key),
			plugininstanceconfigs.ConfigTypeEQ(plugininstanceconfigs.ConfigType(configType)),
		).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return convertEntToBizConfig(entConfig), nil
}

func (p *pluginInstanceConfigRepository) DeleteByKey(ctx context.Context, pluginInstanceID, key, configType string) error {
	_, err := p.client.PluginInstanceConfigs.
		Delete().
		Where(
			plugininstanceconfigs.PluginInstanceIDEQ(pluginInstanceID),
			plugininstanceconfigs.KeyEQ(key),
			plugininstanceconfigs.ConfigTypeEQ(plugininstanceconfigs.ConfigType(configType)),
		).
		Exec(ctx)
	return err
}

func (p *pluginInstanceConfigRepository) DeleteByType(ctx context.Context, pluginInstanceID string, configType ConfigType) error {
	_, err := p.client.PluginInstanceConfigs.
		Delete().
		Where(
			plugininstanceconfigs.PluginInstanceIDEQ(pluginInstanceID),
			plugininstanceconfigs.ConfigTypeEQ(plugininstanceconfigs.ConfigType(configType)),
		).
		Exec(ctx)
	return err
}

func (p *pluginInstanceConfigRepository) Begin(ctx context.Context) (data.TransactionalRepository[PluginInstanceConfigRepository], error) {
	tx, err := p.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	cloned := &pluginInstanceConfigRepository{
		client: tx.Client(),
		tx:     tx,
	}
	return cloned, nil
}

func (p *pluginInstanceConfigRepository) GetTx() data.Transaction {
	return p.tx
}

func (p *pluginInstanceConfigRepository) Unwrap() PluginInstanceConfigRepository {
	return p
}

/*
# Instance-Level Config State Transitions

	                                ┌─────────────────────────────────────────────────┐
	                                │                                                 │
	                                ▼                                                 │
	┌──────────────┐  SetValue()  ┌──────────────┐  Commit()   ┌──────────────┐       │
	│              │─────────────▶│              │────────────▶│              │       │
	│   Clean      │              │    Dirty     │             │    Clean     │       │
	│  (IsDirty=   │              │  (IsDirty=   │             │  (IsDirty=   │       │
	│    false)    │              │    true)     │             │    false)    │       │
	│              │◀─────────────│              │             │              │       │
	└──────────────┘   Abort()    └──────────────┘             └──────────────┘       │
	       │                             │                            │               │
	       │                             │                            │               │
	       │                             │ Delete()                   │               │
	       │                             ▼                            │               │
	       │                      ┌──────────────┐                    │               │
	       │                      │    Dirty     │                    │               │
	       │                      │   (Value=    │                    │               │
	       │                      │  __deleted__)│                    │               │
	       │                      └──────┬───────┘                    │               │
	       │                             │                            │               │
	       │                             │ Commit()                   │               │
	       │                             ▼                            │               │
	       │                      ┌──────────────┐                    │               │
	       │                      │   DELETED    │                    │               │
	       │                      │ (record is   │                    │               │
	       │                      │  removed)    │                    │               │
	       │                      └──────────────┘                    │               │
	       │                                                          │               │
	       └──────────────────────────────────────────────────────────┴───────────────┘
	                                (SetValue() restarts the cycle)

Special state transitions:
1. Aborting a globally deleted env will be no-op.
2. Aborting a newly created env will delete the record.
3. Globally deleting env will not affect plugin instances that have their own env.

# Patching logics
1. Global envs are applied first, then instance envs. This means instance envs can override global envs.
*/
type PluginInstanceConfigUsecase struct {
	repo   PluginInstanceConfigRepository
	logger *slog.Logger
	rm     plugincrd.PluginResourceManager
}

func (u *PluginInstanceConfigUsecase) SetEnv(ctx context.Context, pluginUniqueIdentifier, pluginInstanceID, key, value string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		config, err := repo.GetByKey(ctx, pluginInstanceID, key, ConfigTypeEnv.String())
		if err != nil {
			return err
		}
		if config == nil {
			config = NewEnvConfig(pluginInstanceID, pluginUniqueIdentifier, key, value)
			// when first added, the env should be deleted on rollback
			config.SavedValue = ValueDeleted
		}
		config.SetValue(value)
		return repo.CreateOrUpdate(ctx, config)
	})
}

func (u *PluginInstanceConfigUsecase) DeleteEnv(ctx context.Context, pluginUniqueIdentifier, pluginInstanceID, key string) error {
	return u.SetEnv(ctx, pluginUniqueIdentifier, pluginInstanceID, key, ValueDeleted)
}

func (u *PluginInstanceConfigUsecase) SetCpuRequest(ctx context.Context, pluginUniqueIdentifier, pluginInstanceID, value string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		config, err := repo.GetByKey(ctx, pluginInstanceID, KeyCpuRequest, ConfigTypeResource.String())
		if err != nil {
			return err
		}
		if config == nil {
			config = NewCpuRequestConfig(pluginInstanceID, pluginUniqueIdentifier, value)
		}
		config.SetValue(value)
		return repo.CreateOrUpdate(ctx, config)
	})
}

func (u *PluginInstanceConfigUsecase) SetMemoryRequest(ctx context.Context, pluginUniqueIdentifier, pluginInstanceID, value string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		config, err := repo.GetByKey(ctx, pluginInstanceID, KeyMemoryRequest, ConfigTypeResource.String())
		if err != nil {
			return err
		}
		if config == nil {
			config = NewMemoryRequestConfig(pluginInstanceID, pluginUniqueIdentifier, value)
		}
		config.SetValue(value)
		return repo.CreateOrUpdate(ctx, config)
	})
}

func (u *PluginInstanceConfigUsecase) SetMemoryLimit(ctx context.Context, pluginUniqueIdentifier, pluginInstanceID, value string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		config, err := repo.GetByKey(ctx, pluginInstanceID, KeyMemoryLimit, ConfigTypeResource.String())
		if err != nil {
			return err
		}
		if config == nil {
			config = NewMemoryLimitConfig(pluginInstanceID, pluginUniqueIdentifier, value)
		}
		config.SetValue(value)
		return repo.CreateOrUpdate(ctx, config)
	})
}

func (u *PluginInstanceConfigUsecase) SetCpuLimit(ctx context.Context, pluginUniqueIdentifier, pluginInstanceID, value string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		config, err := repo.GetByKey(ctx, pluginInstanceID, KeyCpuLimit, ConfigTypeResource.String())
		if err != nil {
			return err
		}
		if config == nil {
			config = NewCpuLimitConfig(pluginInstanceID, pluginUniqueIdentifier, value)
		}
		config.SetValue(value)
		return repo.CreateOrUpdate(ctx, config)
	})
}

func (u *PluginInstanceConfigUsecase) Commit(ctx context.Context, pluginInstanceId string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		configs, err := repo.GetByPluginInstanceID(ctx, pluginInstanceId)
		if err != nil {
			return err
		}
		toUpdate := make([]*PluginInstanceConfig, 0, len(configs))
		for _, config := range configs {
			config.Commit()
			if config.IsDeleted() {
				err := repo.DeleteByKey(ctx, pluginInstanceId, config.Key, config.ConfigType)
				if err != nil {
					return err
				}
			} else {
				toUpdate = append(toUpdate, config)
			}
		}
		return repo.CreateOrUpdate(ctx, toUpdate...)
	})
}

func (u *PluginInstanceConfigUsecase) Abort(ctx context.Context, pluginInstanceId string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		configs, err := repo.GetByPluginInstanceID(ctx, pluginInstanceId)
		if err != nil {
			return err
		}
		toUpdate := make([]*PluginInstanceConfig, 0, len(configs))
		for _, config := range configs {
			if config.IsDirty {
				config.Abort()
				// we don't delete globally deleted envs on abort
				if config.Value == ValueDeleted {
					err := repo.DeleteByKey(ctx, pluginInstanceId, config.Key, config.ConfigType)
					if err != nil {
						return err
					}
				} else {
					toUpdate = append(toUpdate, config)
				}
			}
		}
		return repo.CreateOrUpdate(ctx, toUpdate...)
	})
}

func (u *PluginInstanceConfigUsecase) DeleteGlobalEnv(ctx context.Context, key string) error {
	return data.WithTx(ctx, u.repo, func(ctx context.Context, repo PluginInstanceConfigRepository) error {
		// insert a global env config with the value ValueGloballyDeleted for all installed plugin instances
		pluginInstances, err := u.rm.ListAllDifyPlugins()
		if err != nil {
			return err
		}
		toUpdate := make([]*PluginInstanceConfig, 0, len(pluginInstances))
		for _, pluginInstance := range pluginInstances {
			if _, ok := pluginInstance.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]; !ok {
				continue
			}
			c, _ := repo.GetByKey(ctx, pluginInstance.Name, key, ConfigTypeEnv.String())
			if c == nil {
				// once plugin defines it's own env, it will not be deleted
				config := NewEnvConfig(pluginInstance.Name, pluginInstance.Annotations[plugincrd.AnnoKeyPluginUniqueIdentifier], key, ValueGloballyDeleted)
				config.SavedValue = ValueGloballyDeleted
				toUpdate = append(toUpdate, config)
			}
		}
		if err := repo.CreateOrUpdate(ctx, toUpdate...); err != nil {
			return err
		}
		return repo.DeleteGlobalEnv(ctx, key)
	})
}

func NewPluginInstanceConfigUsecase(repo PluginInstanceConfigRepository, logger *slog.Logger, rm plugincrd.PluginResourceManager) *PluginInstanceConfigUsecase {
	return &PluginInstanceConfigUsecase{repo: repo, logger: logger, rm: rm}
}

func NewPluginInstanceConfigRepository(client data.EnterpriseClient) PluginInstanceConfigRepository {
	return &pluginInstanceConfigRepository{client: client}
}

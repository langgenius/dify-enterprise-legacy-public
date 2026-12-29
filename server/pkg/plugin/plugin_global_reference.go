package plugin

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pluginglobalreference"
)

// PluginGlobalReferenceRepository is the repository for the plugin global reference.
// it is used to keep a global reference (mock tenant id) to prevent plugins from being garbage collected.
type PluginGlobalReferenceRepository interface {
	data.TransactionalRepository[PluginGlobalReferenceRepository]
	Get(ctx context.Context, pluginUniqueIdentifier string) (*PluginGlobalReference, error)
	GetOrCreate(ctx context.Context, pluginUniqueIdentifier string) (*PluginGlobalReference, error)
	Delete(ctx context.Context, pluginUniqueIdentifier string) error
	GetByPluginUniqueIdentifiers(ctx context.Context, pluginUniqueIdentifiers []string) (map[string]*PluginGlobalReference, error)
}

type pluginGlobalReferenceRepository struct {
	client *ent.Client
	tx     *ent.Tx
}

// Delete implements PluginGlobalReferenceRepository.
func (p *pluginGlobalReferenceRepository) Delete(ctx context.Context, pluginUniqueIdentifier string) error {
	_, err := p.client.PluginGlobalReference.Delete().Where(pluginglobalreference.PluginUniqueIdentifier(pluginUniqueIdentifier)).Exec(ctx)
	return err
}

// Get implements PluginGlobalReferenceRepository.
func (p *pluginGlobalReferenceRepository) Get(ctx context.Context, pluginUniqueIdentifier string) (*PluginGlobalReference, error) {
	reference, err := p.client.PluginGlobalReference.Query().Where(pluginglobalreference.PluginUniqueIdentifier(pluginUniqueIdentifier)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &PluginGlobalReference{
		PluginUniqueIdentifier: reference.PluginUniqueIdentifier,
		GlobalTenantId:         reference.GlobalTenantID,
	}, nil
}

// GetOrCreate implements PluginGlobalReferenceRepository.
func (p *pluginGlobalReferenceRepository) GetOrCreate(ctx context.Context, pluginUniqueIdentifier string) (*PluginGlobalReference, error) {
	reference, err := p.client.PluginGlobalReference.Query().Where(pluginglobalreference.PluginUniqueIdentifier(pluginUniqueIdentifier)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			tenantId := uuid.New().String()
			err = p.client.PluginGlobalReference.Create().SetPluginUniqueIdentifier(pluginUniqueIdentifier).SetGlobalTenantID(tenantId).Exec(ctx)
			if err != nil {
				return nil, err
			}
			return &PluginGlobalReference{
				PluginUniqueIdentifier: pluginUniqueIdentifier,
				GlobalTenantId:         tenantId,
			}, nil
		}
		return nil, err
	}
	return &PluginGlobalReference{
		PluginUniqueIdentifier: reference.PluginUniqueIdentifier,
		GlobalTenantId:         reference.GlobalTenantID,
	}, nil
}

func (p *pluginGlobalReferenceRepository) GetByPluginUniqueIdentifiers(ctx context.Context, pluginUniqueIdentifiers []string) (map[string]*PluginGlobalReference, error) {
	references, err := p.client.PluginGlobalReference.Query().Where(pluginglobalreference.PluginUniqueIdentifierIn(pluginUniqueIdentifiers...)).All(ctx)
	if err != nil {
		return nil, err
	}
	referencesMap := make(map[string]*PluginGlobalReference)
	for _, reference := range references {
		referencesMap[reference.PluginUniqueIdentifier] = &PluginGlobalReference{
			PluginUniqueIdentifier: reference.PluginUniqueIdentifier,
			GlobalTenantId:         reference.GlobalTenantID,
		}
	}
	return referencesMap, nil
}

func (p *pluginGlobalReferenceRepository) Begin(ctx context.Context) (data.TransactionalRepository[PluginGlobalReferenceRepository], error) {
	tx, err := p.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &pluginGlobalReferenceRepository{client: tx.Client(), tx: tx}, nil
}

func (p *pluginGlobalReferenceRepository) GetTx() data.Transaction {
	return p.tx
}

func (p *pluginGlobalReferenceRepository) Unwrap() PluginGlobalReferenceRepository {
	return p
}

type PluginGlobalReferenceUsecase struct {
	repo                    PluginGlobalReferenceRepository
	pluginInstallUsecase    PluginInstallUsecase
	pluginAggregationUsecase PluginAggregationUsecase
}

// EnsureGlobalReferenced ensures the plugin has both a global reference record and is installed
// on the global tenant. This prevents the plugin daemon from garbage collecting the plugin.
func (u *PluginGlobalReferenceUsecase) EnsureGlobalReferenced(ctx context.Context, pluginUniqueIdentifier string) error {
	reference, err := u.GetOrCreate(ctx, pluginUniqueIdentifier)
	if err != nil {
		return err
	}

	pluginAggregation, err := u.pluginAggregationUsecase.GetPluginAggregation(ctx, pluginUniqueIdentifier)
	if err != nil {
		return err
	}

	globalInstalled := false
	for _, installation := range pluginAggregation.Installations {
		if installation.TenantId == reference.GlobalTenantId {
			globalInstalled = true
			break
		}
	}
	if globalInstalled {
		return nil
	}

	_, err = u.pluginInstallUsecase.InstallPluginToTenant(
		ctx,
		reference.GlobalTenantId,
		pluginUniqueIdentifier,
		types.PluginSource(pluginAggregation.Source),
	)
	if err != nil {
		return errors.Join(err, errors.New("failed to install plugin to global tenant"))
	}
	return nil
}

func (u *PluginGlobalReferenceUsecase) GetOrCreate(ctx context.Context, pluginUniqueIdentifier string) (*PluginGlobalReference, error) {
	var reference *PluginGlobalReference
	var err error
	data.WithTx(ctx, u.repo, func(ctx context.Context, tx PluginGlobalReferenceRepository) error {
		reference, err = tx.GetOrCreate(ctx, pluginUniqueIdentifier)
		return err
	})
	return reference, err
}

func (u *PluginGlobalReferenceUsecase) GetByPluginUniqueIdentifiers(ctx context.Context, pluginUniqueIdentifiers []string) (map[string]*PluginGlobalReference, error) {
	return u.repo.GetByPluginUniqueIdentifiers(ctx, pluginUniqueIdentifiers)
}

func (u *PluginGlobalReferenceUsecase) Delete(ctx context.Context, pluginUniqueIdentifier string) error {
	return u.repo.Delete(ctx, pluginUniqueIdentifier)
}

func (u *PluginGlobalReferenceUsecase) Get(ctx context.Context, pluginUniqueIdentifier string) (*PluginGlobalReference, error) {
	return u.repo.Get(ctx, pluginUniqueIdentifier)
}

func NewPluginGlobalReferenceRepository(client data.EnterpriseClient) PluginGlobalReferenceRepository {
	return &pluginGlobalReferenceRepository{
		client: client,
	}
}

func NewPluginGlobalReferenceUsecase(
	repo PluginGlobalReferenceRepository,
	pluginInstallUsecase PluginInstallUsecase,
	pluginAggregationUsecase PluginAggregationUsecase,
) *PluginGlobalReferenceUsecase {
	return &PluginGlobalReferenceUsecase{
		repo:                     repo,
		pluginInstallUsecase:     pluginInstallUsecase,
		pluginAggregationUsecase: pluginAggregationUsecase,
	}
}

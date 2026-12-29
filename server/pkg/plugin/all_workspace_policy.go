package plugin

import (
	"context"
	"errors"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pluginallworkspacepolicy"
	"github.com/langgenius/dify-enterprise/pkg/data/schemautil"
)

var ErrAllWorkspacePolicyNotFound = errors.New("plugin all-workspace policy not found")

type AllWorkspacePolicy struct {
	PluginID               string
	PluginUniqueIdentifier string
	Source                 string
}

type InstalledPluginRef struct {
	PluginUniqueIdentifier string
	Source                 string
}

type AllWorkspacePolicyRepository interface {
	List(ctx context.Context) ([]*AllWorkspacePolicy, error)
	Get(ctx context.Context, pluginID string) (*AllWorkspacePolicy, error)
	Upsert(ctx context.Context, p *AllWorkspacePolicy) error
	Delete(ctx context.Context, pluginID string) error
}

type allWorkspacePolicyRepository struct {
	client *ent.Client
}

func NewAllWorkspacePolicyRepository(client data.EnterpriseClient) AllWorkspacePolicyRepository {
	return &allWorkspacePolicyRepository{client: client}
}

func (r *allWorkspacePolicyRepository) List(ctx context.Context) ([]*AllWorkspacePolicy, error) {
	rows, err := r.client.PluginAllWorkspacePolicy.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	policies := make([]*AllWorkspacePolicy, 0, len(rows))
	for _, row := range rows {
		policies = append(policies, toAllWorkspacePolicy(row))
	}
	return policies, nil
}

func (r *allWorkspacePolicyRepository) Get(ctx context.Context, pluginID string) (*AllWorkspacePolicy, error) {
	row, err := r.client.PluginAllWorkspacePolicy.Query().
		Where(pluginallworkspacepolicy.PluginID(pluginID)).
		First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, ErrAllWorkspacePolicyNotFound
		}
		return nil, err
	}
	return toAllWorkspacePolicy(row), nil
}

func (r *allWorkspacePolicyRepository) Upsert(ctx context.Context, p *AllWorkspacePolicy) error {
	return r.client.PluginAllWorkspacePolicy.Create().
		SetPluginID(p.PluginID).
		SetPluginUniqueIdentifier(p.PluginUniqueIdentifier).
		SetSource(p.Source).
		OnConflictColumns(pluginallworkspacepolicy.FieldPluginID).
		Update(func(u *ent.PluginAllWorkspacePolicyUpsert) {
			u.SetPluginUniqueIdentifier(p.PluginUniqueIdentifier)
			u.SetSource(p.Source)
			u.SetUpdatedAt(schemautil.CurrentUTC())
		}).
		Exec(ctx)
}

func (r *allWorkspacePolicyRepository) Delete(ctx context.Context, pluginID string) error {
	_, err := r.client.PluginAllWorkspacePolicy.Delete().
		Where(pluginallworkspacepolicy.PluginID(pluginID)).
		Exec(ctx)
	return err
}

func toAllWorkspacePolicy(row *ent.PluginAllWorkspacePolicy) *AllWorkspacePolicy {
	return &AllWorkspacePolicy{
		PluginID:               row.PluginID,
		PluginUniqueIdentifier: row.PluginUniqueIdentifier,
		Source:                 row.Source,
	}
}

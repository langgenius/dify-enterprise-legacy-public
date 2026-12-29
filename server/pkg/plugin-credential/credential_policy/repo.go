package credentialpolicy

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential_policy"
)

// Repo is the repository interface for credential policies.
type Repo interface {
	Create(ctx context.Context, policy *Policy) error
	Get(ctx context.Context, id string) (*Policy, error)
	Update(ctx context.Context, policy *Policy) error
	Delete(ctx context.Context, id string) error
}

type repo struct {
	client data.EnterpriseClient
	logger *slog.Logger
}

// NewRepo creates a new credential policy repository.
func NewRepo(client data.EnterpriseClient, logger *slog.Logger) Repo {
	return &repo{client: client, logger: logger}
}

func (c *repo) Create(ctx context.Context, policy *Policy) error {
	return c.client.Credential_Policy.Create().
		SetAllowToolsUseCustomToken(policy.AllowToolsUseCustomToken).
		SetExceptToolPlugins(policy.ExceptToolPlugins).
		SetAllowModelsUseCustomToken(policy.AllowModelsUseCustomToken).
		SetExceptModelPlugins(policy.ExceptModelPlugins).
		Exec(ctx)
}

func (c *repo) Get(ctx context.Context, id string) (*Policy, error) {
	if id == "" {
		policy, err := c.getFirst(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return &Policy{
					AllowToolsUseCustomToken:  true,
					AllowModelsUseCustomToken: true,
					ExceptToolPlugins:         []string{},
					ExceptModelPlugins:        []string{},
				}, nil
			}
			return nil, err
		}
		return convertEntToPolicy(policy), nil
	}
	policy, err := c.client.Credential_Policy.Query().Where(credential_policy.ID(uuid.MustParse(id))).First(ctx)
	if err != nil {
		return nil, err
	}
	return convertEntToPolicy(policy), nil
}

func (c *repo) getFirst(ctx context.Context) (*ent.Credential_Policy, error) {
	policy, err := c.client.Credential_Policy.Query().First(ctx)
	if err != nil {
		return nil, err
	}
	return policy, nil
}

func (c *repo) Update(ctx context.Context, policy *Policy) error {
	policyEnt, err := c.getFirst(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return c.Create(ctx, policy)
		}
		return err
	}

	return c.client.Credential_Policy.UpdateOneID(policyEnt.ID).
		SetAllowToolsUseCustomToken(policy.AllowToolsUseCustomToken).
		SetExceptToolPlugins(policy.ExceptToolPlugins).
		SetAllowModelsUseCustomToken(policy.AllowModelsUseCustomToken).
		SetExceptModelPlugins(policy.ExceptModelPlugins).
		Exec(ctx)
}

func (c *repo) Delete(ctx context.Context, id string) error {
	return c.client.Credential_Policy.DeleteOneID(uuid.MustParse(id)).Exec(ctx)
}

func convertEntToPolicy(policy *ent.Credential_Policy) *Policy {
	return &Policy{
		ID:                        policy.ID.String(),
		AllowToolsUseCustomToken:  policy.AllowToolsUseCustomToken,
		ExceptToolPlugins:         policy.ExceptToolPlugins,
		AllowModelsUseCustomToken: policy.AllowModelsUseCustomToken,
		ExceptModelPlugins:        policy.ExceptModelPlugins,
		UpdatedAt:                 policy.UpdatedAt,
		CreatedAt:                 policy.CreatedAt,
	}
}

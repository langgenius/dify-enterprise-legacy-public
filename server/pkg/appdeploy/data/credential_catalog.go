package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	appdeploy "github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	difytool "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difybuiltintoolprovider"
	difymodel "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyprovidercredential"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type credentialCatalogReader struct {
	difyClient *dify_ent.Client
	credMgr    *credentialregistry.CredentialManager
}

func NewCredentialCatalogReader(difyClient basedata.DifyClient, redis *redisutil.DifyRedis) *credentialCatalogReader {
	return &credentialCatalogReader{
		difyClient: (*dify_ent.Client)(difyClient),
		credMgr:    credentialregistry.NewCredentialManager(redis),
	}
}

func (r *credentialCatalogReader) ListResolvable(ctx context.Context, tenantID uuid.UUID, slot appdeploy.CredentialSlot) ([]biz.VisibleCredential, error) {
	var items []biz.VisibleCredential
	var err error
	switch slot.Category {
	case appdeploy.PluginCategoryModel:
		items, err = r.listModelCredentials(ctx, tenantID, slot)
	case appdeploy.PluginCategoryTool:
		items, err = r.listToolCredentials(ctx, tenantID, slot)
	default:
		return nil, fmt.Errorf("unsupported credential category %q", slot.Category)
	}
	if err != nil {
		return nil, err
	}
	if err := r.tagFromEnterprise(ctx, items); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *credentialCatalogReader) CustomCredentialAllowed(ctx context.Context, slot appdeploy.CredentialSlot) (bool, error) {
	patternType, ok := credentialPolicyPatternOf(slot.Category)
	if !ok {
		return false, fmt.Errorf("unsupported credential category %q", slot.Category)
	}
	policy, err := r.credMgr.GetCredentialPolicy(ctx, patternType)
	if err != nil {
		return false, fmt.Errorf("get credential policy: %w", err)
	}
	return policy.IsPluginAllowedToUseCustomToken(slot.ProviderID), nil
}

func (r *credentialCatalogReader) listModelCredentials(ctx context.Context, tenantID uuid.UUID, slot appdeploy.CredentialSlot) ([]biz.VisibleCredential, error) {
	rows, err := r.difyClient.DifyProviderCredential.Query().
		Where(difymodel.TenantID(tenantID.String())).
		Order(dify_ent.Desc(difymodel.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list model credentials: %w", err)
	}
	items := make([]biz.VisibleCredential, 0, len(rows))
	for _, row := range rows {
		if !biz.CredentialMatchesSlot(row.ProviderName, appdeploy.PluginCategoryModel, slot) {
			continue
		}
		items = append(items, biz.VisibleCredential{
			ID:          row.ID,
			ProviderID:  row.ProviderName,
			Category:    appdeploy.PluginCategoryModel,
			DisplayName: row.CredentialName,
		})
	}
	return items, nil
}

func (r *credentialCatalogReader) listToolCredentials(ctx context.Context, tenantID uuid.UUID, slot appdeploy.CredentialSlot) ([]biz.VisibleCredential, error) {
	rows, err := r.difyClient.DifyBuiltinToolProvider.Query().
		Where(difytool.TenantID(tenantID.String()), difytool.Provider(slot.ProviderID)).
		Order(dify_ent.Desc(difytool.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tool credentials: %w", err)
	}
	items := make([]biz.VisibleCredential, 0, len(rows))
	for _, row := range rows {
		items = append(items, biz.VisibleCredential{
			ID:          row.ID,
			ProviderID:  row.Provider,
			Category:    appdeploy.PluginCategoryTool,
			DisplayName: row.Name,
		})
	}
	return items, nil
}

func (r *credentialCatalogReader) tagFromEnterprise(ctx context.Context, items []biz.VisibleCredential) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID.String())
	}
	exists, err := r.credMgr.BatchIsCredentialExists(ctx, ids)
	if err != nil {
		return fmt.Errorf("check enterprise credential ownership: %w", err)
	}
	for i := range items {
		items[i].FromEnterprise = exists[items[i].ID.String()]
	}
	return nil
}

func credentialPolicyPatternOf(c appdeploy.PluginCategory) (credentialregistry.PatternType, bool) {
	switch c {
	case appdeploy.PluginCategoryModel:
		return credentialregistry.PatternTypeModelProvider, true
	case appdeploy.PluginCategoryTool:
		return credentialregistry.PatternTypeToolProvider, true
	default:
		return "", false
	}
}

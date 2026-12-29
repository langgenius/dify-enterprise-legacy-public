package data

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
)

// Keep plugin_args and encrypted_token out of both credential list queries.
func credentialSummaryColumns() []string {
	return []string{
		credential.FieldID, credential.FieldType, credential.FieldDisplayName,
		credential.FieldPluginID, credential.FieldPluginVersion, credential.FieldUpdatedAt,
		credential.FieldGeneralModel, credential.FieldCustomModelArgs, credential.FieldIsAllTenant,
	}
}

func credentialSummary(row *ent.Credential, workspaceCount int) biz.EnterpriseCredentialSummary {
	summary := biz.EnterpriseCredentialSummary{
		CredentialID: row.ID, Name: row.DisplayName, PluginID: row.PluginID,
		PluginVersion: row.PluginVersion, Revision: row.UpdatedAt, WorkspaceCount: workspaceCount,
		IsAllTenant: row.IsAllTenant, IsShared: row.IsAllTenant || workspaceCount > 1,
	}
	if row.Type == credential.TypePlugin {
		summary.Type = "tool"
		return summary
	}
	summary.Type, summary.Scope = "model", "provider"
	if row.GeneralModel == credential.GeneralModelCustomer {
		summary.Scope = "model"
		summary.ModelName, _ = row.CustomModelArgs["model"].(string)
		summary.ModelType, _ = row.CustomModelArgs["model_type"].(string)
	}
	return summary
}

func (s *modelCredentialJobStore) ListEnterpriseCredentials(ctx context.Context, filter biz.EnterpriseCredentialFilter) ([]biz.EnterpriseCredentialSummary, error) {
	// Start from enterprise credentials so unallocated keys are discoverable
	// and each ID occupies one page position regardless of workspace count.
	query := s.client.Credential.Query()
	switch filter.Type {
	case "":
		query.Where(credential.TypeIn(credential.TypeModel, credential.TypePlugin))
	case "model":
		query.Where(credential.TypeEQ(credential.TypeModel))
	case "tool":
		query.Where(credential.TypeEQ(credential.TypePlugin))
	default:
		return nil, errors.New("invalid enterprise credential type")
	}
	if filter.PluginID != "" {
		query.Where(credential.PluginIDEQ(filter.PluginID))
	}
	if filter.Keyword != "" {
		query.Where(credential.DisplayNameContainsFold(filter.Keyword))
	}
	if filter.Cursor != uuid.Nil {
		query.Where(credential.IDGT(filter.Cursor))
	}
	rows, err := query.Order(ent.Asc(credential.FieldID)).Limit(filter.Limit).
		Select(credentialSummaryColumns()...).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	counts, err := s.workspaceCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make([]biz.EnterpriseCredentialSummary, len(rows))
	for i, row := range rows {
		result[i] = credentialSummary(row, counts[row.ID])
	}
	return result, nil
}

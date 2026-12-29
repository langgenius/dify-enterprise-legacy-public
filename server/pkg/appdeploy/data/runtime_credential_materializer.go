package data

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

type runtimeCredentialMaterializer struct {
	runtimeCredentials apiv1.RuntimeCredentials
}

func NewDifyRuntimeCredentials(dify difyclient.DifyInterface) apiv1.RuntimeCredentials {
	return dify.APIV1().RuntimeCredentials()
}

func NewRuntimeCredentialMaterializer(runtimeCredentials apiv1.RuntimeCredentials) *runtimeCredentialMaterializer {
	return &runtimeCredentialMaterializer{runtimeCredentials: runtimeCredentials}
}

func (m *runtimeCredentialMaterializer) Materialize(ctx context.Context, tenantID uuid.UUID, requests []biz.CredentialMaterializationQuery) ([]biz.MaterializedCredential, error) {
	if len(requests) == 0 {
		return nil, nil
	}
	credentials := make([]gen.InnerRuntimeCredentialResolveItem, 0, len(requests))
	for _, item := range requests {
		kind, ok := credentialKindOf(item.Category)
		if !ok {
			return nil, fmt.Errorf("unsupported credential category %q", item.Category)
		}
		credentials = append(credentials, gen.InnerRuntimeCredentialResolveItem{
			CredentialId: item.CredentialID.String(),
			Provider:     item.ProviderID,
			Kind:         kind,
		})
	}
	out, err := m.runtimeCredentials.ResolveCredentials(ctx, gen.InnerRuntimeCredentialsResolvePayload{
		TenantId:    tenantID.String(),
		Credentials: &credentials,
	})
	if err != nil {
		return nil, fmt.Errorf("dify resolve runtime credentials: %w", err)
	}
	items := ptr.Deref(out.Credentials)
	resolved := make([]biz.MaterializedCredential, 0, len(items))
	for _, item := range items {
		credentialID, err := uuid.Parse(item.CredentialId)
		if err != nil {
			return nil, fmt.Errorf("dify returned invalid credential id %q: %w", item.CredentialId, err)
		}
		category, ok := credentialCategoryOf(item.Kind)
		if !ok {
			return nil, fmt.Errorf("dify returned unknown credential kind %q", item.Kind)
		}
		plaintext, err := json.Marshal(item.Values)
		if err != nil {
			return nil, fmt.Errorf("marshal resolved credential %s values: %w", item.CredentialId, err)
		}
		resolved = append(resolved, biz.MaterializedCredential{
			CredentialID: credentialID,
			ProviderID:   item.Provider,
			Category:     category,
			Plaintext:    plaintext,
		})
	}
	return resolved, nil
}

func credentialKindOf(c appdeploy.PluginCategory) (string, bool) {
	switch c {
	case appdeploy.PluginCategoryModel:
		return "model", true
	case appdeploy.PluginCategoryTool:
		return "tool", true
	default:
		return "", false
	}
}

func credentialCategoryOf(kind string) (appdeploy.PluginCategory, bool) {
	switch kind {
	case "model":
		return appdeploy.PluginCategoryModel, true
	case "tool":
		return appdeploy.PluginCategoryTool, true
	default:
		return "", false
	}
}

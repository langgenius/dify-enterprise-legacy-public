package data

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"

	pmv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type fakePluginClient struct {
	tools         []*pmv1.GetInstalledToolItem
	models        []*pmv1.GetInstalledModelItem
	toolTenantID  uuid.UUID
	toolPluginID  string
	modelTenantID uuid.UUID
	modelPluginID string
}

func (f *fakePluginClient) Tool(_ context.Context, tenantID uuid.UUID, pluginID string) (*pmv1.GetInstalledToolReply, error) {
	f.toolTenantID = tenantID
	f.toolPluginID = pluginID
	return &pmv1.GetInstalledToolReply{Data: f.tools}, nil
}

func (f *fakePluginClient) Model(_ context.Context, tenantID uuid.UUID, pluginID string) (*pmv1.GetInstalledModelReply, error) {
	f.modelTenantID = tenantID
	f.modelPluginID = pluginID
	return &pmv1.GetInstalledModelReply{Data: f.models}, nil
}

func mustProvider(t *testing.T, raw string) dsl.ProviderIdentity {
	t.Helper()
	p, err := dsl.ParseProviderIdentity(raw)
	if err != nil {
		t.Fatalf("ParseProviderIdentity(%q): %v", raw, err)
	}
	return p
}

func TestPluginDeclarations_MapsTool(t *testing.T) {
	provider := mustProvider(t, "langgenius/google/google")
	tenantID := uuid.New()
	client := &fakePluginClient{tools: []*pmv1.GetInstalledToolItem{
		{
			ProviderName:      provider.ProviderName,
			CredentialsSchema: structpb.NewStringValue("x"),
			Icon:              "google.svg",
			IconDark:          "google-dark.svg",
		},
	}}
	declarations := newPluginDeclarations(client)
	decl, err := declarations.Tool(context.Background(), tenantID, provider)
	if err != nil {
		t.Fatalf("Tool: %v", err)
	}
	if decl == nil || !decl.HasCredentialsSchema || decl.HasOAuthCredentialsSchema {
		t.Fatalf("tool declaration: got %+v want credentials schema present, oauth absent", decl)
	}
	if decl.ProviderID != provider.FullID {
		t.Fatalf("provider id: got %q want %q", decl.ProviderID, provider.FullID)
	}
	if decl.Icon != "google.svg" || decl.IconDark != "google-dark.svg" {
		t.Fatalf("icons: got %q/%q want google.svg/google-dark.svg", decl.Icon, decl.IconDark)
	}
	if client.toolPluginID != provider.PluginID {
		t.Fatalf("plugin id: got %q want %q", client.toolPluginID, provider.PluginID)
	}
	if client.toolTenantID != tenantID {
		t.Fatalf("tenant id: got %s want %s", client.toolTenantID, tenantID)
	}
}

func TestPluginDeclarations_MissingProviderIsNil(t *testing.T) {
	provider := mustProvider(t, "langgenius/openai/openai")
	declarations := newPluginDeclarations(&fakePluginClient{})
	decl, err := declarations.Model(context.Background(), uuid.Nil, provider)
	if err != nil {
		t.Fatalf("Model: unexpected error %v", err)
	}
	if decl != nil {
		t.Fatalf("missing provider: got %+v want nil declaration", decl)
	}
}

func TestPluginDeclarations_MapsModel(t *testing.T) {
	provider := mustProvider(t, "langgenius/openai/openai")
	types, err := structpb.NewValue([]any{"llm", "text-embedding"})
	if err != nil {
		t.Fatalf("structpb: %v", err)
	}
	credForms, err := structpb.NewValue(map[string]any{"credential_form_schemas": []any{map[string]any{"variable": "api_key"}}})
	if err != nil {
		t.Fatalf("structpb: %v", err)
	}
	client := &fakePluginClient{models: []*pmv1.GetInstalledModelItem{
		{
			PluginUniqueIdentifier:   "langgenius/openai:0.0.1@0123456789abcdef0123456789abcdef",
			ProviderName:             provider.ProviderName,
			SupportedModelTypes:      types,
			ProviderCredentialSchema: credForms,
			Icon:                     "openai.svg",
			IconDark:                 "openai-dark.svg",
		},
	}}
	declarations := newPluginDeclarations(client)
	decl, err := declarations.Model(context.Background(), uuid.Nil, provider)
	if err != nil {
		t.Fatalf("Model: %v", err)
	}
	if len(decl.SupportedModelTypes) != 2 || !decl.HasProviderCredentialSchema {
		t.Fatalf("model declaration: got %+v want 2 model types and provider credential schema", decl)
	}
	if decl.PluginUniqueIdentifier != "langgenius/openai:0.0.1@0123456789abcdef0123456789abcdef" {
		t.Fatalf("plugin unique identifier: got %q", decl.PluginUniqueIdentifier)
	}
	if decl.Icon != "openai.svg" || decl.IconDark != "openai-dark.svg" {
		t.Fatalf("icons: got %q/%q want openai.svg/openai-dark.svg", decl.Icon, decl.IconDark)
	}
	if client.modelPluginID != provider.PluginID {
		t.Fatalf("plugin id: got %q want %q", client.modelPluginID, provider.PluginID)
	}
}

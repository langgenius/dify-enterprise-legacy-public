package data

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
)

type runtimeCredentialsStub struct {
	response *gen.InnerRuntimeCredentialsResolveResponse
	err      error
	calls    int
}

func (s *runtimeCredentialsStub) ResolveCredentials(context.Context, gen.InnerRuntimeCredentialsResolvePayload) (*gen.InnerRuntimeCredentialsResolveResponse, error) {
	s.calls++
	return s.response, s.err
}

func TestRuntimeCredentialMaterializerMaterializeBatchesAndMapsValues(t *testing.T) {
	modelCredentialID := uuid.New()
	toolCredentialID := uuid.New()
	var gotRequest gen.InnerRuntimeCredentialsResolvePayload
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		require.Equal(t, "/inner/api/enterprise/credentials/resolve", request.URL.Path)
		require.NoError(t, json.NewDecoder(request.Body).Decode(&gotRequest))
		writer.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(writer).Encode(gen.InnerRuntimeCredentialsResolveResponse{
			Credentials: &[]gen.InnerRuntimeCredentialResponse{
				{CredentialId: toolCredentialID.String(), Kind: "tool", Provider: "langgenius/google/google", Values: map[string]any{"endpoint": "https://tool.example.invalid", "label": "synthetic-tool-value"}},
				{CredentialId: modelCredentialID.String(), Kind: "model", Provider: "openai", Values: map[string]any{"endpoint": "https://model.example.invalid/v1", "model": "synthetic-model-value"}},
			},
		}))
	}))
	defer server.Close()

	dify, err := difyclient.NewForConfig(&difyclient.DifyConfig{Endpoint: server.URL, ApiKey: "test"})
	require.NoError(t, err)
	materializer := NewRuntimeCredentialMaterializer(dify.APIV1().RuntimeCredentials())
	tenantID := uuid.New()

	credentials, err := materializer.Materialize(t.Context(), tenantID, []biz.CredentialMaterializationQuery{
		{CredentialID: modelCredentialID, ProviderID: "openai", Category: appdeploy.PluginCategoryModel},
		{CredentialID: toolCredentialID, ProviderID: "langgenius/google/google", Category: appdeploy.PluginCategoryTool},
	})

	require.NoError(t, err)
	require.Equal(t, tenantID.String(), gotRequest.TenantId)
	require.Equal(t, &[]gen.InnerRuntimeCredentialResolveItem{
		{CredentialId: modelCredentialID.String(), Provider: "openai", Kind: "model"},
		{CredentialId: toolCredentialID.String(), Provider: "langgenius/google/google", Kind: "tool"},
	}, gotRequest.Credentials)
	require.Len(t, credentials, 2)
	require.Equal(t, toolCredentialID, credentials[0].CredentialID)
	require.Equal(t, appdeploy.PluginCategoryTool, credentials[0].Category)
	require.Equal(t, []byte(`{"endpoint":"https://tool.example.invalid","label":"synthetic-tool-value"}`), credentials[0].Plaintext)
	require.Equal(t, modelCredentialID, credentials[1].CredentialID)
	require.Equal(t, appdeploy.PluginCategoryModel, credentials[1].Category)
	require.Equal(t, []byte(`{"endpoint":"https://model.example.invalid/v1","model":"synthetic-model-value"}`), credentials[1].Plaintext)
}

func TestRuntimeCredentialMaterializerMaterializeRejectsUnsupportedCategory(t *testing.T) {
	materializer := &runtimeCredentialMaterializer{}
	_, err := materializer.Materialize(t.Context(), uuid.New(), []biz.CredentialMaterializationQuery{{
		CredentialID: uuid.New(),
		ProviderID:   "provider",
		Category:     appdeploy.PluginCategory("unsupported"),
	}})
	require.ErrorContains(t, err, "unsupported credential category")
}

func TestRuntimeCredentialMaterializerMaterializeRejectsMalformedResponse(t *testing.T) {
	credentialID := uuid.New()
	tests := map[string]struct {
		response *gen.InnerRuntimeCredentialsResolveResponse
		wantText string
	}{
		"invalid credential id": {
			response: &gen.InnerRuntimeCredentialsResolveResponse{
				Credentials: &[]gen.InnerRuntimeCredentialResponse{{CredentialId: "invalid", Kind: "model", Provider: "openai", Values: map[string]any{}}},
			},
			wantText: "dify returned invalid credential id",
		},
		"unknown credential kind": {
			response: &gen.InnerRuntimeCredentialsResolveResponse{
				Credentials: &[]gen.InnerRuntimeCredentialResponse{{CredentialId: credentialID.String(), Kind: "unknown", Provider: "openai", Values: map[string]any{}}},
			},
			wantText: "dify returned unknown credential kind",
		},
		"unencodable values": {
			response: &gen.InnerRuntimeCredentialsResolveResponse{
				Credentials: &[]gen.InnerRuntimeCredentialResponse{{CredentialId: credentialID.String(), Kind: "model", Provider: "openai", Values: map[string]any{"number": math.Inf(1)}}},
			},
			wantText: "marshal resolved credential",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			client := &runtimeCredentialsStub{response: test.response}
			materializer := NewRuntimeCredentialMaterializer(client)
			_, err := materializer.Materialize(t.Context(), uuid.New(), []biz.CredentialMaterializationQuery{{
				CredentialID: credentialID,
				ProviderID:   "openai",
				Category:     appdeploy.PluginCategoryModel,
			}})
			require.Error(t, err)
			require.ErrorContains(t, err, test.wantText)
		})
	}
}

func TestRuntimeCredentialMaterializerMaterializePreservesDifyClientError(t *testing.T) {
	wantErr := errors.New("unavailable")
	client := &runtimeCredentialsStub{err: wantErr}
	materializer := NewRuntimeCredentialMaterializer(client)

	_, err := materializer.Materialize(t.Context(), uuid.New(), []biz.CredentialMaterializationQuery{{
		CredentialID: uuid.New(),
		ProviderID:   "openai",
		Category:     appdeploy.PluginCategoryModel,
	}})

	require.ErrorIs(t, err, wantErr)
	require.ErrorContains(t, err, "dify resolve runtime credentials")
}

func TestRuntimeCredentialMaterializerMaterializeSkipsDifyForEmptyRequest(t *testing.T) {
	client := &runtimeCredentialsStub{}
	materializer := NewRuntimeCredentialMaterializer(client)

	credentials, err := materializer.Materialize(t.Context(), uuid.New(), nil)

	require.NoError(t, err)
	require.Nil(t, credentials)
	require.Zero(t, client.calls)
}

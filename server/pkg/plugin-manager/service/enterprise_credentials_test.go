package service

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/middleware/validate"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential"
)

const enterpriseCredentialsPath = "/admin-api/v1/credentials"

func TestEnterpriseCredentialDirectoryHTTP(t *testing.T) {
	service, db := newCredentialJobTestService(t)
	server := khttp.NewServer(khttp.Middleware(validate.Validator()))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service)
	ctx := t.Context()
	list := func(query string) *adminapi.ListEnterpriseCredentialsReply {
		t.Helper()
		raw := credentialJobRequest(t, server, enterpriseCredentialsPath+query, "", nil, http.StatusOK)
		for _, secret := range []string{"sensitive-fixture", "plugin_args", "custom_model_args", "encrypted_token", "provisioning_hash", "dify_credential_id"} {
			require.NotContains(t, string(raw), secret)
		}
		var reply adminapi.ListEnterpriseCredentialsReply
		require.NoError(t, json.Unmarshal(raw, &reply))
		return &reply
	}
	require.Empty(t, list("").Credentials)
	create := func(id string, kind credential.Type, plugin, name string) uuid.UUID {
		t.Helper()
		return db.Credential.Create().SetID(uuid.MustParse(id)).SetType(kind).SetPluginName("fixture").
			SetPluginID(plugin).SetPluginVersion("1.2.3").SetDisplayName(name).
			SetPluginArgs(map[string]any{"api_key": "sensitive-fixture"}).SetEncryptedToken("sensitive-fixture").
			SetProvisioningHash("sensitive-fixture").SaveX(ctx).ID
	}
	model := create("00000000-0000-4000-8000-000000000001", credential.TypeModel, "school/model", "Example Lab")
	tool := create("00000000-0000-4000-8000-000000000002", credential.TypePlugin, "school/search", "Example Lab")
	custom := create("00000000-0000-4000-8000-000000000003", credential.TypeModel, "school/model", "Student model")
	global := create("00000000-0000-4000-8000-000000000004", credential.TypePlugin, "school/search", "All workspaces")
	db.Credential.UpdateOneID(global).SetIsAllTenant(true).SaveX(ctx)
	updated := db.Credential.UpdateOneID(custom).SetGeneralModel(credential.GeneralModelCustomer).
		SetCustomModelArgs(map[string]any{"model": "example", "model_type": "llm", "private": "sensitive-fixture"}).SaveX(ctx)
	a, b := uuid.NewString(), uuid.NewString()
	for _, ws := range []string{a, a, b} {
		db.Credential_Tenant_Joins.Create().SetCredentialID(custom).SetAllocatedTenant(ws).
			SetDisplayName("Student model").SetDifyCredentialID(uuid.NewString()).SaveX(ctx)
	}
	first := list("?limit=2")
	require.Len(t, first.Credentials, 2)
	require.Equal(t, tool.String(), first.NextCursor)
	for i, expected := range []struct{ id, kind, scope, path string }{
		{model.String(), "model", "provider", modelJobsPath},
		{tool.String(), "tool", "", toolJobsPath},
	} {
		c := first.Credentials[i]
		require.Equal(t, expected.id, c.CredentialId)
		require.Equal(t, expected.kind, c.Type)
		require.Equal(t, expected.scope, c.CredentialScope)
		require.Equal(t, "Example Lab", c.CredentialName)
		require.Zero(t, c.WorkspaceCount)
		require.False(t, c.IsShared)
		// An unallocated credential can be submitted using only directory metadata.
		payload := map[string]any{
			"operation": "assign_existing", "plugin_id": c.PluginId, "plugin_version": c.PluginVersion,
			"items": []adminapi.ModelCredentialJobInput{{ItemRef: "student", WorkspaceId: a, CredentialId: c.CredentialId}},
		}
		credentialJobRequest(t, server, expected.path, "from-directory-"+expected.kind, payload, http.StatusOK)
	}
	second := list("?limit=2&cursor=" + first.NextCursor)
	require.Len(t, second.Credentials, 2)
	require.Empty(t, second.NextCursor)
	item := second.Credentials[0]
	require.Equal(t, custom.String(), item.CredentialId)
	require.Equal(t, "model", item.CredentialScope)
	require.Equal(t, "llm", item.ModelType)
	require.Equal(t, "example", item.ModelName)
	require.Equal(t, updated.UpdatedAt.UTC().Format(time.RFC3339Nano), item.Revision)
	require.True(t, item.IsShared)
	require.False(t, item.IsAllTenant)
	require.EqualValues(t, 2, item.WorkspaceCount)
	require.Equal(t, global.String(), second.Credentials[1].CredentialId)
	require.True(t, second.Credentials[1].IsShared)
	require.True(t, second.Credentials[1].IsAllTenant)
	require.Zero(t, second.Credentials[1].WorkspaceCount)
	require.Empty(t, list("?cursor="+global.String()).Credentials)
	require.Len(t, list("?keyword=amPLE+lA").Credentials, 2)
	require.Len(t, list("?type=model").Credentials, 2)
	require.Len(t, list("?plugin_id=school%2Fsearch").Credentials, 2)
	filtered := list("?type=tool&plugin_id=school%2Fsearch&keyword=lab")
	require.Len(t, filtered.Credentials, 1)
	require.Equal(t, tool.String(), filtered.Credentials[0].CredentialId)
	require.Empty(t, list("?type=model&plugin_id=school%2Fsearch").Credentials)
	require.Equal(t, 4, db.Credential.Query().CountX(ctx))
	require.Equal(t, 3, db.Credential_Tenant_Joins.Query().CountX(ctx))

	// Two rows for the same workspace must not turn one credential into
	// two directory entries or inflate its distinct workspace count.
	for range 2 {
		db.Credential_Tenant_Joins.Create().SetCredentialID(model).SetAllocatedTenant(a).
			SetDisplayName("Example Lab").SaveX(ctx)
	}
	single := list("?type=model&keyword=lab")
	require.Len(t, single.Credentials, 1)
	require.EqualValues(t, 1, single.Credentials[0].WorkspaceCount)
	require.False(t, single.Credentials[0].IsShared)
}

func TestEnterpriseCredentialDirectoryRejectsInvalidFilters(t *testing.T) {
	service, _ := newCredentialJobTestService(t)
	server := khttp.NewServer(khttp.Middleware(validate.Validator()))
	adminapi.RegisterModelCredentialServiceHTTPServer(server, service)
	for _, query := range []string{
		"type=plugin", "type=other", "cursor=invalid", "cursor=" + uuid.Nil.String(),
		"limit=101", "limit=-1", "keyword=" + strings.Repeat("x", 256), "plugin_id=" + strings.Repeat("x", 256),
	} {
		credentialJobRequest(t, server, enterpriseCredentialsPath+"?"+query, "", nil, http.StatusBadRequest)
	}
}

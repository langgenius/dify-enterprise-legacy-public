package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	toolprovider "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/tool_provider"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func testToolAssignmentHandler(t *testing.T) (*ToolHandler, *difyent.Client, *miniredis.Miniredis) {
	t.Helper()
	client := testdb.NewDifyCredentialClient(t)
	cache := miniredis.RunT(t)
	redisClient := goredis.NewClient(&goredis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	sync := pc.NewCredentialSyncHelper(nil, redisutil.NewDifyRedis(redisClient), slog.Default())
	return &ToolHandler{BaseHandler: &BaseHandler{syncHelper: sync}, builtinToolProviderRepo: toolprovider.NewRepo(client, slog.Default())}, client, cache
}

func TestWorkspaceProjectionID(t *testing.T) {
	credential := &pc.Credential{ID: uuid.NewString()}
	join := &pc.CredentialTenantJoin{AllocatedTenant: uuid.NewString()}
	require.Empty(t, workspaceProjectionID(credential, join))
	credential.ProvisioningHash = "provisioned"
	expected := uuid.NewSHA1(uuid.NameSpaceOID, []byte(credential.ID+":"+join.AllocatedTenant)).String()
	require.Equal(t, expected, workspaceProjectionID(credential, join))
	join.UseStableProjectionID = true
	require.Equal(t, expected, workspaceProjectionID(credential, join))
	credential.ProvisioningHash = ""
	require.Equal(t, expected, workspaceProjectionID(credential, join))
	join.AllocatedTenant = uuid.NewString()
	require.NotEqual(t, expected, workspaceProjectionID(credential, join))
}

func TestCreateToolProjectionRetriesOnlyWithinScope(t *testing.T) {
	h, db, _ := testToolAssignmentHandler(t)
	ctx := t.Context()
	tenantID := uuid.NewString()
	input := CreateInput{
		ID: uuid.NewString(), TenantID: tenantID, Provider: "acme/tool/foo", Name: "first", EncryptedConfig: "original",
		Join: &pc.CredentialTenantJoin{AllocatedTenant: tenantID, Workspace: &workspace.Workspace{ID: tenantID, Owner: &account.Account{ID: uuid.NewString()}}},
	}
	id, err := h.CreateInDify(ctx, &input)
	require.NoError(t, err)
	require.Equal(t, input.ID, id)
	input.EncryptedConfig = "retry"
	retried, err := h.CreateInDify(ctx, &input)
	require.NoError(t, err)
	require.Equal(t, id, retried)
	row, err := h.builtinToolProviderRepo.Get(ctx, &pc.BuiltinToolProviderSelector{ID: &id})
	require.NoError(t, err)
	require.Equal(t, "original", row.EncryptedCredentials)
	require.False(t, row.IsDefault)
	for _, scope := range [][2]string{{uuid.NewString(), input.Provider}, {tenantID, "acme/tool/bar"}, {"", input.Provider}, {tenantID, ""}} {
		other := input
		other.TenantID, other.Provider = scope[0], scope[1]
		_, err = h.CreateInDify(ctx, &other)
		require.Error(t, err)
	}
	require.NoError(t, db.DifyBuiltinToolProvider.UpdateOneID(uuid.MustParse(id)).SetCredentialType("oauth2").Exec(ctx))
	_, err = h.CreateInDify(ctx, &input)
	require.Error(t, err)
	input.ID, input.Name = "", "legacy"
	generated, err := h.CreateInDify(ctx, &input)
	require.NoError(t, err)
	require.NotEmpty(t, generated)
	require.NotEqual(t, id, generated)
}

func TestSetToolDefaultIsScopedAndAtomic(t *testing.T) {
	h, db, cache := testToolAssignmentHandler(t)
	ctx := t.Context()
	tenantID, provider := uuid.NewString(), "acme/tool/foo"
	add := func(tenant, tool, name, kind string, selected bool) string {
		t.Helper()
		user := uuid.NewString()
		config := "{}"
		row, err := h.builtinToolProviderRepo.Create(ctx, &pc.BuiltinToolProviderFields{
			TenantID: &tenant, Provider: &tool, Name: &name, UserID: &user, EncryptedCredentials: &config,
			CredentialType: &kind, IsDefault: &selected,
		})
		require.NoError(t, err)
		return row.ID
	}
	old := add(tenantID, provider, "old", "api-key", true)
	next := add(tenantID, provider, "next", "api-key", false)
	oauth := add(tenantID, provider, "oauth", "oauth2", false)
	otherTenant := add(uuid.NewString(), provider, "other", "api-key", true)
	otherTool := add(tenantID, "acme/tool/bar", "another", "api-key", true)
	assertDefaults := func(selected string) {
		t.Helper()
		for _, id := range []string{old, next, oauth, otherTenant, otherTool} {
			row, err := h.builtinToolProviderRepo.Get(ctx, &pc.BuiltinToolProviderSelector{ID: &id})
			require.NoError(t, err)
			require.Equal(t, id == selected || id == otherTenant || id == otherTool, row.IsDefault, row.Name)
		}
	}
	key := fmt.Sprintf("tool_credentials:tenant_id:%s:provider:%s:credential_id:%s", tenantID, provider, next)
	require.NoError(t, cache.Set(key, "legacy"))
	require.NoError(t, cache.Set(key+":snapshot", "snapshot"))
	set := func(id string) error { return h.SetDefaultInWorkspace(ctx, tenantID, provider, id) }
	require.ErrorIs(t, set(oauth), pcerrors.ErrUnsupportedCredentialType)
	require.ErrorIs(t, set(otherTool), pcerrors.ErrBuiltinToolProviderNotFound)
	require.ErrorIs(t, set(otherTenant), pcerrors.ErrBuiltinToolProviderNotFound)
	require.ErrorIs(t, set("bad"), pcerrors.ErrInvalidID)
	assertDefaults(old)

	blockSelection := true
	blocked := errors.New("fixture rejected the default selection")
	db.DifyBuiltinToolProvider.Use(func(next difyent.Mutator) difyent.Mutator {
		return difyent.MutateFunc(func(ctx context.Context, mutation difyent.Mutation) (difyent.Value, error) {
			m := mutation.(*difyent.DifyBuiltinToolProviderMutation)
			selected, changed := m.IsDefault()
			if blockSelection && changed && selected {
				return nil, blocked
			}
			return next.Mutate(ctx, mutation)
		})
	})
	require.ErrorIs(t, set(next), blocked)
	assertDefaults(old)
	require.True(t, cache.Exists(key))
	require.True(t, cache.Exists(key+":snapshot"))
	blockSelection = false
	require.NoError(t, set(next))
	assertDefaults(next)
	require.False(t, cache.Exists(key))
	require.False(t, cache.Exists(key+":snapshot"))
	require.NoError(t, set(next))
	assertDefaults(next)
}

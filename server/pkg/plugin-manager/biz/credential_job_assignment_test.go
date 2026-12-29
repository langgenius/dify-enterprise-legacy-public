package biz

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient"
	"github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difybuiltintoolprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyprovidercredential"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providermodelcredential"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	pluginent "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/allocation"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	customermodel "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/customer_model"
	modelcredential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/model_credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/provider"
	toolprovider "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify/tool_provider"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
	"github.com/langgenius/dify-enterprise/pkg/util/redact"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// Use a tenant-specific test envelope to catch projections copied between tenants.
type assignmentKeys struct{ kms.KeyProvider }

func (assignmentKeys) Encrypt(_ context.Context, tenant, raw string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(tenant + ":" + raw)), nil
}

func (assignmentKeys) Decrypt(_ context.Context, tenant, value string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil || !strings.HasPrefix(string(raw), tenant+":") {
		return "", errors.New("wrong tenant key")
	}
	return strings.TrimPrefix(string(raw), tenant+":"), nil
}

type assignmentWorkspaces struct {
	workspace.WorkspaceRepo
	owner string
}

func (w assignmentWorkspaces) FindByID(_ context.Context, id string) (*workspace.Workspace, error) {
	return &workspace.Workspace{ID: id, Status: "normal", Owner: &account.Account{ID: w.owner}}, nil
}

type assignmentActivator struct {
	calls [][]string
	fail  bool
}

func (*assignmentActivator) Enabled() bool { return true }
func (a *assignmentActivator) Activate(_ context.Context, workspaceID, provider, credentialID, modelType, modelName string) error {
	a.calls = append(a.calls, []string{workspaceID, provider, credentialID, modelType, modelName})
	if a.fail {
		return errors.New("temporarily unavailable")
	}
	return nil
}

type assignmentStore struct {
	ModelCredentialJobStore
	job ModelCredentialJob
	db  *difyent.Client
}

func (s *assignmentStore) Job(context.Context, uuid.UUID) (ModelCredentialJob, error) {
	return s.job, nil
}

func (s *assignmentStore) ProjectionExists(ctx context.Context, tenant, id string, custom bool) (bool, error) {
	credentialID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	if custom {
		return s.db.ProviderModelCredential.Query().
			Where(providermodelcredential.TenantID(tenant), providermodelcredential.ID(credentialID)).Exist(ctx)
	}
	return s.db.DifyProviderCredential.Query().
		Where(difyprovidercredential.TenantID(tenant), difyprovidercredential.ID(credentialID)).Exist(ctx)
}

func (s *assignmentStore) ToolProjectionExists(ctx context.Context, tenant, id, provider string) (bool, error) {
	credentialID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	return s.db.DifyBuiltinToolProvider.Query().Where(
		difybuiltintoolprovider.TenantID(tenant), difybuiltintoolprovider.ID(credentialID),
		difybuiltintoolprovider.Provider(provider), difybuiltintoolprovider.CredentialType("api-key"),
	).Exist(ctx)
}

func TestCredentialJobAssignExisting(t *testing.T) {
	ctx := t.Context()
	logger := slog.Default()
	enterprise, err := data.NewEnterpriseClientWithMigrateForTest(testdb.New(t))
	require.NoError(t, err)
	ee := (*ent.Client)(enterprise)
	t.Cleanup(func() { _ = ee.Close() })
	pluginDB, err := data.NewPluginClient(testdb.New(t))
	require.NoError(t, err)
	plugins := (*pluginent.Client)(pluginDB)
	t.Cleanup(func() { _ = plugins.Close() })
	require.NoError(t, plugins.Schema.Create(ctx))
	dify := testdb.NewDifyCredentialClient(t)
	cache := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: cache.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	redis := redisutil.NewDifyRedis(client)
	keys := assignmentKeys{}
	creds := credential.NewRepo(ee, logger)
	joins := allocation.NewRepo(ee, logger)
	declarations := plugin.NewPluginDeclarationUsecase(plugins, logger)
	base := handler.NewBaseHandler(creds, pc.NewEncryptionHelper(keys, keys), pc.NewDeclarationHelper(declarations),
		pc.NewCredentialSyncHelper(credentialregistry.NewCredentialManager(redis), redis, logger), logger)
	tool := handler.NewToolHandler(base, nil, toolprovider.NewRepo(dify, logger), nil, nil, nil, nil)
	// A nil providerModelRepo is intentional. Scheduling an implicit switch
	// instead of using the opt-in activation API must fail this test.
	model := handler.NewCustomerModelHandler(base, nil, customermodel.NewRepo(dify, logger), nil, nil, plugin.NewModelInstallationRepo(plugins))
	validation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"code\":0,\"data\":{\"result\":true}}\n\n"))
	}))
	t.Cleanup(validation.Close)
	daemon, err := daemonclient.NewDaemonClientset(&daemonclient.Config{Endpoint: validation.URL, ServerKey: "test"})
	require.NoError(t, err)
	general := handler.NewModelHandler(base, daemon, modelcredential.NewRepo(dify, logger), provider.NewRepo(dify, logger), nil, plugin.NewModelInstallationRepo(plugins))
	registry := handler.NewHandlerRegistry(tool, general, model)
	store := &assignmentStore{db: dify}
	activator := &assignmentActivator{}
	owner := uuid.NewString()
	u := &ModelCredentialJobs{
		credentials: &CredentialUsecase{credentialRepo: creds, credentialTenantJoinRepo: joins, handlerRegistry: registry,
			credentialUsecase: credential.NewCommonUsecase(creds, logger),
			workspaceUsecase:  workspace.NewWorkspaceCommonUsecase(assignmentWorkspaces{owner: owner}, nil, logger)},
		joins:   &CredentialTenantJoinUsecase{syncHelper: NewSyncHelper(registry, nil, logger)},
		plugins: declarations, activator: activator, store: store, key: keys, redis: redis,
	}
	a, b := uuid.New(), uuid.New()
	const modelID = "school/model"
	const toolID = "school/search"
	const version = "1.0"
	const modelPackage = modelID + ":" + version + "@hash"
	const toolPackage = toolID + ":" + version + "@hash"
	plugins.PluginDeclaration.Create().SetPluginID(modelID).SetPluginUniqueIdentifier(modelPackage).
		SetDeclaration(`{"model":{"provider":"model","models":[],
			"provider_credential_schema":{"credential_form_schemas":[{"variable":"key","type":"secret-input"}]},
			"model_credential_schema":{"credential_form_schemas":[{"variable":"key","type":"secret-input"}]}}}`).SaveX(ctx)
	plugins.PluginDeclaration.Create().SetPluginID(toolID).SetPluginUniqueIdentifier(toolPackage).
		SetDeclaration(`{"tool":{"identity":{"name":"search"},"credentials_schema":[{"name":"key","type":"secret-input","required":true}]}}`).SaveX(ctx)
	for _, ws := range []uuid.UUID{a, b} {
		plugins.AIModelInstallation.Create().SetTenantID(ws).SetPluginID(modelID).SetPluginUniqueIdentifier(modelPackage).SetProvider("model").SaveX(ctx)
		plugins.ToolInstallation.Create().SetTenantID(ws).SetPluginID(toolID).SetPluginUniqueIdentifier(toolPackage).SaveX(ctx)
	}
	encrypted, err := keys.Encrypt(ctx, "", "fixture")
	require.NoError(t, err)
	existing, err := creds.Create(ctx, &pc.Credential{DisplayName: "model", PluginID: modelID, PluginVersion: version,
		Type: v1.CredentialType_CREDENTIAL_TYPE_MODEL, GeneralModel: v1.GeneralModel_GENERAL_MODEL_CUSTOMER,
		CustomModelArgs: map[string]any{"model": "example", "model_type": "llm"}, PluginArgs: map[string]any{"key": encrypted}})
	require.NoError(t, err)
	// Compare future rotation and assignment results against the stored revision.
	existing, err = creds.Get(ctx, existing.ID)
	require.NoError(t, err)
	search, err := creds.Create(ctx, &pc.Credential{DisplayName: "tool", PluginID: toolID, PluginVersion: version,
		Type: v1.CredentialType_CREDENTIAL_TYPE_PLUGIN, PluginArgs: map[string]any{"key": encrypted}})
	require.NoError(t, err)

	run := func(ws uuid.UUID, credID string, activate bool) *credentialItemFailure {
		t.Helper()
		input := ModelCredentialInput{WorkspaceID: ws.String(), ItemRef: "item", CredentialID: credID, Activate: activate}
		raw, err := json.Marshal(input)
		require.NoError(t, err)
		sealed, err := keys.Encrypt(ctx, "", string(raw))
		require.NoError(t, err)
		item := &ModelCredentialJobItem{WorkspaceID: ws, EncryptedInput: sealed}
		result := u.runItem(ctx, item)
		if result == nil {
			require.Equal(t, credID, item.CredentialID)
			if activate {
				require.Equal(t, "activate", item.Stage)
			} else {
				require.Equal(t, "assign", item.Stage)
			}
		}
		return result
	}
	store.job = ModelCredentialJob{Operation: assignExisting, PluginID: modelID, PluginVersion: version}
	require.Equal(t, "MODEL_PLUGIN_VERSION_NOT_INSTALLED", run(uuid.New(), existing.ID, false).code)
	require.Equal(t, "CREDENTIAL_PLUGIN_MISMATCH", run(a, search.ID, false).code)
	require.Equal(t, "CREDENTIAL_NOT_FOUND", run(a, uuid.NewString(), false).code)
	// Simulate a rotation in A holding the credential lock while B tries to share it.
	unlock, blocked := u.lockCredential(ctx, existing.ID)
	require.Nil(t, blocked)
	busy := run(b, existing.ID, false)
	unlock()
	require.Equal(t, &credentialItemFailure{code: "CREDENTIAL_BUSY", retryable: true}, busy)
	require.Equal(t, 0, ee.Credential_Tenant_Joins.Query().CountX(ctx))
	require.Nil(t, run(a, existing.ID, false))
	require.Nil(t, run(b, existing.ID, false))
	require.Empty(t, activator.calls)
	rows := dify.ProviderModelCredential.Query().AllX(ctx)
	require.Len(t, rows, 2)
	require.NotEqual(t, rows[0].ID, rows[1].ID)
	for _, row := range rows {
		var args map[string]string
		require.NoError(t, json.Unmarshal([]byte(row.EncryptedConfig), &args))
		got, err := keys.Decrypt(ctx, row.TenantID, args["key"])
		require.NoError(t, err)
		require.Equal(t, "fixture", got)
	}
	activator.fail = true
	require.Equal(t, "ACTIVATION_FAILED", run(b, existing.ID, true).code)
	activator.fail = false
	require.Nil(t, run(b, existing.ID, true))
	require.Len(t, activator.calls, 2)
	allocated, err := joins.ListByCredentialIDsAndTenantIDs(ctx, []string{existing.ID}, []string{b.String()})
	require.NoError(t, err)
	require.Len(t, allocated, 1)
	require.Equal(t, []string{b.String(), modelID + "/model", allocated[0].DifyCredentialId, "llm", "example"}, activator.calls[1])
	require.Equal(t, 2, dify.ProviderModelCredential.Query().CountX(ctx))
	rotateJob := store.job
	rotateJob.Operation = rotate
	failed := u.rotateCredential(ctx, rotateJob, &ModelCredentialJobItem{WorkspaceID: a}, ModelCredentialInput{CredentialID: existing.ID})
	require.Equal(t, "SHARED_CREDENTIAL_ROTATION_NOT_SUPPORTED", failed.code)
	require.False(t, failed.retryable)
	unchanged, err := creds.Get(ctx, existing.ID)
	require.NoError(t, err)
	require.Equal(t, existing.PluginArgs, unchanged.PluginArgs)
	require.True(t, existing.UpdatedAt.Equal(unchanged.UpdatedAt))

	// Assigning a provider credential must preserve a previous explicit choice.
	previous := uuid.New()
	dify.Provider.Create().SetID(uuid.New()).SetTenantID(a.String()).SetProviderName(modelID + "/model").
		SetProviderType("custom").SetIsValid(true).SetCredentialID(previous).SaveX(ctx)
	generalKey, err := creds.Create(ctx, &pc.Credential{DisplayName: "general", PluginID: modelID, PluginVersion: version,
		Type: v1.CredentialType_CREDENTIAL_TYPE_MODEL, GeneralModel: v1.GeneralModel_GENERAL_MODEL_GENERAL,
		PluginArgs: map[string]any{"key": encrypted}})
	require.NoError(t, err)
	require.Nil(t, run(a, generalKey.ID, false))
	require.Equal(t, &previous, dify.Provider.Query().OnlyX(ctx).CredentialID)
	require.Len(t, activator.calls, 2)
	// Reproduce a lost join update after the workspace write.
	generalJoins, err := joins.GetByCredentialId(ctx, generalKey.ID)
	require.NoError(t, err)
	require.Len(t, generalJoins, 1)
	require.NoError(t, joins.UpdateDifyCredentialId(ctx, generalJoins[0].ID, ""))
	require.Nil(t, run(a, generalKey.ID, true))
	require.Equal(t, 1, dify.DifyProviderCredential.Query().CountX(ctx))
	require.Len(t, activator.calls, 3)
	require.Equal(t, []string{a.String(), modelID + "/model", generalJoins[0].DifyCredentialId, "", ""}, activator.calls[2])

	store.job = ModelCredentialJob{Operation: assignExistingTool, PluginID: toolID, PluginVersion: version}
	u.activator = nil // No model activation service is needed for tools.
	require.Equal(t, "CREDENTIAL_PLUGIN_MISMATCH", run(b, existing.ID, false).code)
	require.Nil(t, run(a, search.ID, false))
	require.Nil(t, run(b, search.ID, true))
	require.Nil(t, run(b, search.ID, false))
	tools := dify.DifyBuiltinToolProvider.Query().AllX(ctx)
	require.Len(t, tools, 2)
	for _, row := range tools {
		require.Equal(t, owner, row.UserID)
		require.Equal(t, toolID+"/search", row.Provider)
		require.Equal(t, "api-key", row.CredentialType)
		require.Equal(t, row.TenantID == b.String(), row.IsDefault)
	}
	require.Equal(t, 3, ee.Credential.Query().CountX(ctx))
	require.Equal(t, 5, ee.Credential_Tenant_Joins.Query().CountX(ctx))

	// A duplicate enterprise binding is ambiguous even if both rows point
	// at the same workspace. Never rotate or write a third binding.
	ee.Credential_Tenant_Joins.Create().SetCredentialID(uuid.MustParse(generalKey.ID)).
		SetAllocatedTenant(a.String()).SetDisplayName("duplicate").SaveX(ctx)
	store.job = ModelCredentialJob{Operation: assignExisting, PluginID: modelID, PluginVersion: version}
	require.Equal(t, &credentialItemFailure{code: "CREDENTIAL_WORKSPACE_MISMATCH"}, run(a, generalKey.ID, false))
	failed = u.rotateCredential(ctx, rotateJob, &ModelCredentialJobItem{WorkspaceID: a}, ModelCredentialInput{CredentialID: generalKey.ID})
	require.Equal(t, &credentialItemFailure{code: "SHARED_CREDENTIAL_ROTATION_NOT_SUPPORTED"}, failed)
	require.Equal(t, 6, ee.Credential_Tenant_Joins.Query().CountX(ctx))
	require.Equal(t, 1, dify.DifyProviderCredential.Query().CountX(ctx))

	// A batch-created provider must retain an empty object for the Dashboard
	// when the same credential is assigned to another workspace.
	job := ModelCredentialJob{Operation: createAndAssign, PluginID: modelID, PluginVersion: version}
	item := &ModelCredentialJobItem{OperationID: uuid.New(), WorkspaceID: b, PayloadHash: "provider-test"}
	input := ModelCredentialInput{Scope: "provider", Credentials: map[string]any{"key": "fixture"}}
	require.Nil(t, u.createAndAssign(ctx, job, item, input))
	require.Nil(t, run(a, item.CredentialID, false))
	detail, err := u.credentials.GetCredential(ctx, item.CredentialID)
	require.NoError(t, err)
	require.Equal(t, map[string]any{}, detail.CustomModelArgs)
	require.Equal(t, redact.RedactedDynamic, detail.PluginArgs["key"])
}

func TestCredentialJobOnlyAssignsStaticToolCredentials(t *testing.T) {
	tool := &plugin_entities.ToolProviderDeclaration{Identity: plugin_entities.ToolProviderIdentity{Name: "example"}, OAuthSchema: &plugin_entities.OAuthSchema{}}
	require.False(t, supportsToolAPIKey(tool, map[string]any{"access_token": "oauth"}))
	tool.CredentialsSchema = []plugin_entities.ProviderConfig{{Name: "token", Type: plugin_entities.CONFIG_TYPE_SECRET_INPUT, Required: true}}
	require.True(t, supportsToolAPIKey(tool, map[string]any{"token": "encrypted"}))
	require.False(t, supportsToolAPIKey(tool, map[string]any{"access_token": "oauth", "token": "encrypted"}))
	require.False(t, supportsToolAPIKey(tool, map[string]any{"token": ""}))
}

package biz

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	apiv1 "github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

// --- fakes for the Dify core HTTP client -------------------------------------

// fakeWorkspaceV1 records Workspace().Create calls. It returns a synthetic
// workspace without touching the DB, which is sufficient to drive the
// "create personal workspace" branch of SSOLoginWithEmail.
type fakeWorkspaceV1 struct {
	created []gen.WorkspaceCreatePayload
	joined  []gen.WorkspaceMemberPayload
	repo    workspace.WorkspaceRepo
	member  account.MemberRepo
}

func (f *fakeWorkspaceV1) Create(_ context.Context, req gen.WorkspaceCreatePayload) (*gen.WorkspaceResponse, error) {
	f.created = append(f.created, req)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return &gen.WorkspaceResponse{
		Id:        uuid.New().String(),
		Name:      req.Name,
		Status:    "normal",
		CreatedAt: &now,
		UpdatedAt: &now,
	}, nil
}

func (f *fakeWorkspaceV1) JoinMember(ctx context.Context, req gen.WorkspaceMemberPayload) error {
	f.joined = append(f.joined, req)
	if f.repo == nil {
		return nil
	}
	accountID := req.AccountId
	if accountID == "" && f.member != nil {
		acc, err := f.member.FindByEmail(ctx, req.Email)
		if err != nil {
			return err
		}
		accountID = acc.ID
	}
	return f.repo.Join(ctx, accountID, account.AccountInWorkspace{
		TenantID: req.WorkspaceId,
		Role:     ptr.Deref(req.Role),
		Current:  ptr.Deref(req.Current),
	})
}

func (f *fakeWorkspaceV1) CreateToolCredential(context.Context, *apiv1.CreateToolCredentialRequest) (*apiv1.CreateToolCredentialResponse, error) {
	return nil, nil
}

func (f *fakeWorkspaceV1) UpdateToolCredential(context.Context, *apiv1.UpdateToolCredentialRequest) (*apiv1.UpdateToolCredentialResponse, error) {
	return nil, nil
}

// fakeDifyClientset implements both difyclient.DifyInterface and apiv1.Interface.
// Only Workspace() is exercised by SSOLoginWithEmail; the rest are unused.
type fakeDifyClientset struct{ ws *fakeWorkspaceV1 }

func (f *fakeDifyClientset) APIV1() apiv1.Interface                       { return f }
func (f *fakeDifyClientset) Workspace() apiv1.Workspace                   { return f.ws }
func (f *fakeDifyClientset) Mail() apiv1.Mail                             { return nil }
func (f *fakeDifyClientset) AppDSL() apiv1.AppDSL                         { return nil }
func (f *fakeDifyClientset) Apps() apiv1.Apps                             { return nil }
func (f *fakeDifyClientset) RuntimeCredentials() apiv1.RuntimeCredentials { return nil }
func (f *fakeDifyClientset) FileGrants() apiv1.FileGrants                 { return nil }
func (f *fakeDifyClientset) HumanInput() humaninput.ControlPlane          { return nil }

var (
	_ difyclient.DifyInterface = (*fakeDifyClientset)(nil)
	_ apiv1.Interface          = (*fakeDifyClientset)(nil)
)

// --- fixture -----------------------------------------------------------------

type ssoLoginFixture struct {
	usecase   *MemberUsecase
	difyEnt   data.DifyClient
	wsRepo    workspace.WorkspaceRepo
	fakeWS    *fakeWorkspaceV1
	fakeRBAC  *fakeMemberRoleClient
	defaultID string // tenant id of the configured default workspace; "" when none
}

// newSSOLoginFixture builds a MemberUsecase backed by an in-memory SQLite DB
// (no external Postgres) and a miniredis instance. When setDefault is true a
// "normal" tenant is seeded and registered as the global default workspace.
func newSSOLoginFixture(t *testing.T, setDefault bool) *ssoLoginFixture {
	t.Helper()
	ctx := context.Background()

	testDS := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(testDS)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyEnt, err := data.NewDifyClientWithMigrateForTest(testDS)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyEnt).Close() })
	testdb.OpenWithDifyContactTable(t, testDS)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	wsRepo := workspace.NewWorkspaceRepo(enterpriseClient, difyEnt, logger)
	memberRepo := account.NewMemberRepo(difyEnt, enterpriseClient, testDS.GetDriver(), logger)
	sysConfigRepo := sysconf.NewSysConfigRepo(enterpriseClient)
	fakeRBAC := &fakeMemberRoleClient{
		roles: []*rbacclient.Role{{Id: "normal-role-id", RoleTag: "normal"}},
	}

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	fakeWS := &fakeWorkspaceV1{repo: wsRepo, member: memberRepo}
	defaultWS := &DefaultWorkspaceUsecase{
		sysConfigRepo:  sysConfigRepo,
		workspaceRepo:  wsRepo,
		memberRepo:     memberRepo,
		difyClient:     &fakeDifyClientset{ws: fakeWS},
		rbacMemberRole: fakeRBAC,
		logger:         logger,
	}
	uc := &MemberUsecase{
		repo:             memberRepo,
		workspaceRepo:    wsRepo,
		logger:           logger,
		difyClient:       &fakeDifyClientset{ws: fakeWS},
		secretKey:        []byte("test-secret-key-for-hs256-jwt"),
		difyRedis:        redisutil.NewDifyRedis(rdb),
		accessTokenTTL:   30 * time.Minute,
		defaultWorkspace: defaultWS,
		licenseUc:        unlimitedLicenseUc(t),
	}

	f := &ssoLoginFixture{usecase: uc, difyEnt: difyEnt, wsRepo: wsRepo, fakeWS: fakeWS, fakeRBAC: fakeRBAC}

	if setDefault {
		now := time.Now().UTC()
		tenant, err := difyEnt.Tenant.Create().
			SetName("Default Workspace").
			SetStatus("normal").
			SetPlan("basic").
			SetCreatedAt(now).
			SetEncryptPublicKey("").
			SetCustomConfig("{}").
			SetUpdatedAt(now).
			Save(ctx)
		require.NoError(t, err)
		f.defaultID = tenant.ID.String()
		require.NoError(t, defaultWS.SetDefaultWorkspace(ctx, f.defaultID))
	}
	return f
}

// ctxWithRemoteIP returns a context carrying an *http.Request, which is what
// getRemoteIP reads via contextkeys.CallbackRequestKey on the success path.
func ctxWithRemoteIP() context.Context {
	req := &http.Request{Header: http.Header{}, RemoteAddr: "203.0.113.7:5678"}
	return context.WithValue(context.Background(), contextkeys.CallbackRequestKey, req)
}

// seedAccount inserts an account (and optionally a membership in tenantID).
// When tenantID is non-empty the account is seeded as a normal member of that
// workspace with the given current flag.
func (f *ssoLoginFixture) seedAccount(t *testing.T, email, status, tenantID string, current bool) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	aid := uuid.New()

	_, err := f.difyEnt.DifyAccount.Create().
		SetID(aid).
		SetEmail(email).
		SetName(email).
		SetStatus(status).
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("UTC").
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetInitializedAt(now).
		SetNillableAvatar(nil).
		Save(ctx)
	require.NoError(t, err)

	if tenantID != "" {
		wid, err := uuid.Parse(tenantID)
		require.NoError(t, err)
		_, err = f.difyEnt.TenantAccountJoin.Create().
			SetAccountID(aid).
			SetTenantID(wid).
			SetRole(account.WorkspaceMemberRoleNormal.String()).
			SetCurrent(current).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			SetInvitedBy(uuid.Nil).
			Save(ctx)
		require.NoError(t, err)
	}
	return aid.String()
}

// --- tests -------------------------------------------------------------------

func TestSSOLoginWithEmail_EmptyEmail(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	_, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "", true, true, false, time.Hour)
	require.Error(t, err)
}

func TestSSOLoginWithEmail_UnknownAccount_NoRegister(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	_, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "nobody@example.com", false, false, false, time.Hour)
	require.Error(t, err)
	require.Contains(t, err.Error(), "account not found")
}

// allowCreate=false and NO default workspace configured: both the current
// (buggy) and fixed code return "workspace not found" — a control case.
func TestSSOLoginWithEmail_NewUser_DisabledCreate_NoDefault(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	_, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, false, false, time.Hour)
	require.Error(t, err)
	require.Contains(t, err.Error(), "workspace not found")
}

// FIXED behaviour (the customer bug): allowCreate=false with a default workspace
// configured must join the default workspace and succeed.
//
// This is RED against the current code, which returns "workspace not found"
// from the new-user early-return before TryAddToDefaultWorkspace is reachable.
// It turns GREEN once SSOLoginWithEmail routes this case through
// DefaultWorkspaceUsecase.JoinDefaultWorkspace.
func TestSSOLoginWithEmail_NewUser_DisabledCreate_WithDefault(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	f := newSSOLoginFixture(t, true)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, false, false, time.Hour)
	require.NoError(t, err)
	require.NotNil(t, res.Account)
	require.True(t, res.IsAccountNew)
	require.False(t, res.IsWorkspaceNew, "must not create a personal workspace")
	require.Empty(t, f.fakeWS.created, "difyClient.Workspace().Create must not be called")

	joins, err := f.wsRepo.FindByAccountID(context.Background(), res.Account.ID)
	require.NoError(t, err)
	require.Len(t, joins, 1)
	require.Equal(t, f.defaultID, joins[0].TenantID)
	require.True(t, joins[0].Current, "default workspace must become current")
	require.Len(t, f.fakeWS.joined, 1)
	require.Equal(t, f.defaultID, f.fakeWS.joined[0].WorkspaceId)
	require.Equal(t, res.Account.ID, f.fakeWS.joined[0].AccountId)
	require.Equal(t, "new@example.com", f.fakeWS.joined[0].Email)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(f.fakeWS.joined[0].Role))
	require.True(t, ptr.Deref(f.fakeWS.joined[0].Current))
	require.Equal(t, f.defaultID, f.fakeRBAC.replaceTenantID)
	require.Empty(t, f.fakeRBAC.replaceActorID)
	require.Equal(t, res.Account.ID, f.fakeRBAC.replaceTargetID)
	require.Equal(t, []string{"normal-role-id"}, f.fakeRBAC.replaceRoleIDs)
}

func TestSSOLoginWithEmail_NewUser_CreatePersonal(t *testing.T) {
	f := newSSOLoginFixture(t, false)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.NotNil(t, res.Account)
	require.True(t, res.IsAccountNew)
	require.True(t, res.IsWorkspaceNew)
	require.Len(t, f.fakeWS.created, 1)
}

func TestSSOLoginWithEmail_NewUser_CreatePersonalAndJoinDefaultWorkspace(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	f := newSSOLoginFixture(t, true)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, true, false, time.Hour)
	require.NoError(t, err)
	require.True(t, res.IsWorkspaceNew)
	require.Len(t, f.fakeWS.created, 1)
	require.Len(t, f.fakeWS.joined, 1)
	require.Equal(t, f.defaultID, f.fakeWS.joined[0].WorkspaceId)
	require.Equal(t, res.Account.ID, f.fakeWS.joined[0].AccountId)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(f.fakeWS.joined[0].Role))
	require.False(t, ptr.Deref(f.fakeWS.joined[0].Current))
	require.Equal(t, f.defaultID, f.fakeRBAC.replaceTenantID)
	require.Empty(t, f.fakeRBAC.replaceActorID)
	require.Equal(t, res.Account.ID, f.fakeRBAC.replaceTargetID)
	require.Equal(t, []string{"normal-role-id"}, f.fakeRBAC.replaceRoleIDs)
}

// allowCreate=true but the workspace-count limit is reached: the
// license-exhaustion signal must be preserved — it must NOT be silently
// downgraded to joining the default workspace.
func TestSSOLoginWithEmail_NewUser_CreateButLimitReached(t *testing.T) {
	f := newSSOLoginFixture(t, true)
	_, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, true, true, time.Hour)
	require.Error(t, err)
	require.Contains(t, err.Error(), "maximum workspace limit was exceeded")
	require.Empty(t, f.fakeWS.created, "must not create a workspace when the limit is reached")
}

// allowCreate=false + limit reached + a default workspace is configured:
// joining the default does not create a workspace, so the limit must not
// block the login.
func TestSSOLoginWithEmail_DisabledCreate_LimitReached_WithDefault(t *testing.T) {
	f := newSSOLoginFixture(t, true)
	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, false, true, time.Hour)
	require.NoError(t, err)
	require.Empty(t, f.fakeWS.created)

	joins, err := f.wsRepo.FindByAccountID(context.Background(), res.Account.ID)
	require.NoError(t, err)
	require.Len(t, joins, 1)
	require.Equal(t, f.defaultID, joins[0].TenantID)
	require.True(t, joins[0].Current)
}

// allowCreate=false + limit reached + no default workspace: nothing to fall
// back to, so the limit error surfaces.
func TestSSOLoginWithEmail_DisabledCreate_LimitReached_NoDefault(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	_, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), "new@example.com", true, false, true, time.Hour)
	require.Error(t, err)
	require.Contains(t, err.Error(), "maximum workspace limit was exceeded")
}

// FIXED behaviour: an existing account with no workspace ("orphan") and
// allowCreate=false must join the default workspace.
//
// RED against the current code (orphan branch returns "workspace not found"
// at the shouldCreateWorkspace else-clause).
func TestSSOLoginWithEmail_OrphanExisting_DisabledCreate_WithDefault(t *testing.T) {
	f := newSSOLoginFixture(t, true)
	email := "orphan@example.com"
	f.seedAccount(t, email, "active", "", false)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), email, true, false, false, time.Hour)
	require.NoError(t, err)
	require.False(t, res.IsAccountNew)
	require.False(t, res.IsWorkspaceNew)
	require.Empty(t, f.fakeWS.created)

	joins, err := f.wsRepo.FindByAccountID(context.Background(), res.Account.ID)
	require.NoError(t, err)
	require.Len(t, joins, 1)
	require.Equal(t, f.defaultID, joins[0].TenantID)
	require.True(t, joins[0].Current)
}

func TestSSOLoginWithEmail_ExistingWithWorkspace(t *testing.T) {
	f := newSSOLoginFixture(t, true)
	email := "existing@example.com"
	f.seedAccount(t, email, "active", f.defaultID, true)

	res, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), email, true, false, false, time.Hour)
	require.NoError(t, err)
	require.False(t, res.IsWorkspaceNew)
	require.Empty(t, f.fakeWS.created)
}

func TestSSOLoginWithEmail_Banned(t *testing.T) {
	f := newSSOLoginFixture(t, false)
	email := "banned@example.com"
	f.seedAccount(t, email, "banned", "", false)

	_, err := f.usecase.SSOLoginWithEmail(ctxWithRemoteIP(), email, true, false, false, time.Hour)
	require.Error(t, err)
	require.Contains(t, err.Error(), "banned")
}

func (f *fakeWorkspaceV1) CleanupResources(context.Context, string) error { return nil }

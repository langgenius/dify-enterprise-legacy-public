package biz

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	enterpriseerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/require"
)

type fakeMemberRoleClient struct {
	roles           []*rbacclient.Role
	replaceTenantID string
	replaceActorID  string
	replaceTargetID string
	replaceRoleIDs  []string
}

var (
	_ rbacclient.MemberRoleClient     = (*fakeMemberRoleClient)(nil)
	_ rbacclient.WorkspaceOwnerClient = (*fakeMemberRoleClient)(nil)
)

func (f *fakeMemberRoleClient) ListRoles(context.Context, string, string) ([]*rbacclient.Role, error) {
	return f.roles, nil
}

func (f *fakeMemberRoleClient) BootstrapAndBindWorkspaceOwner(context.Context, string, string) error {
	return nil
}

func (f *fakeMemberRoleClient) TransferOwner(context.Context, string, string, string) error {
	return nil
}

func (f *fakeMemberRoleClient) IsWorkspaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}

func (f *fakeMemberRoleClient) IsOwnerRole(_ context.Context, _, roleID string) (bool, error) {
	for _, r := range f.roles {
		if r != nil && r.Id == roleID {
			return strings.EqualFold(r.RoleTag, "owner"), nil
		}
	}
	return false, nil
}

func (f *fakeMemberRoleClient) ListMemberRoles(context.Context, string, string, string) ([]*rbacclient.Role, error) {
	return nil, nil
}

func (f *fakeMemberRoleClient) BatchListMemberRoles(context.Context, string, string, []string) (map[string][]*rbacclient.Role, error) {
	return nil, nil
}

func (f *fakeMemberRoleClient) ListAccountRolesByTenants(context.Context, string, string, []string, string) (map[string][]*rbacclient.Role, error) {
	return nil, nil
}

func (f *fakeMemberRoleClient) DeleteMemberBindings(context.Context, string, string, string) error {
	return nil
}

func (f *fakeMemberRoleClient) ReplaceMemberRoles(_ context.Context, tenantID, actorAccountID, targetAccountID string, roleIDs []string) ([]*rbacclient.Role, error) {
	f.replaceTenantID = tenantID
	f.replaceActorID = actorAccountID
	f.replaceTargetID = targetAccountID
	f.replaceRoleIDs = append([]string(nil), roleIDs...)
	return []*rbacclient.Role{{Id: roleIDs[0]}}, nil
}

type fakeJoinDifyClient struct {
	workspace *fakeJoinWorkspaceClient
}

func (f *fakeJoinDifyClient) APIV1() apiv1.Interface { return f }
func (f *fakeJoinDifyClient) Workspace() apiv1.Workspace {
	return f.workspace
}
func (f *fakeJoinDifyClient) Mail() apiv1.Mail                             { return nil }
func (f *fakeJoinDifyClient) AppDSL() apiv1.AppDSL                         { return nil }
func (f *fakeJoinDifyClient) Apps() apiv1.Apps                             { return nil }
func (f *fakeJoinDifyClient) RuntimeCredentials() apiv1.RuntimeCredentials { return nil }
func (f *fakeJoinDifyClient) FileGrants() apiv1.FileGrants                 { return nil }
func (f *fakeJoinDifyClient) HumanInput() humaninput.ControlPlane          { return nil }

type fakeJoinWorkspaceClient struct {
	repo      workspace.WorkspaceRepo
	member    account.MemberRepo
	joinCalls []gen.WorkspaceMemberPayload
	joinErr   error
}

func (f *fakeJoinWorkspaceClient) Create(context.Context, gen.WorkspaceCreatePayload) (*gen.WorkspaceResponse, error) {
	return nil, nil
}

func (f *fakeJoinWorkspaceClient) JoinMember(ctx context.Context, req gen.WorkspaceMemberPayload) error {
	f.joinCalls = append(f.joinCalls, req)
	if f.joinErr != nil {
		return f.joinErr
	}
	acc, err := f.member.FindByEmail(ctx, req.Email)
	if err != nil {
		return err
	}
	return f.repo.Join(ctx, acc.ID, account.AccountInWorkspace{
		TenantID: req.WorkspaceId,
		Role:     ptr.Deref(req.Role),
		Current:  ptr.Deref(req.Current),
	})
}

func (f *fakeJoinWorkspaceClient) CreateToolCredential(context.Context, *apiv1.CreateToolCredentialRequest) (*apiv1.CreateToolCredentialResponse, error) {
	return nil, nil
}

func (f *fakeJoinWorkspaceClient) UpdateToolCredential(context.Context, *apiv1.UpdateToolCredentialRequest) (*apiv1.UpdateToolCredentialResponse, error) {
	return nil, nil
}

var (
	_ difyclient.DifyInterface = (*fakeJoinDifyClient)(nil)
	_ apiv1.Interface          = (*fakeJoinDifyClient)(nil)
	_ apiv1.Workspace          = (*fakeJoinWorkspaceClient)(nil)
)

type workspaceJoinFixture struct {
	usecase     *WorkspaceUsecase
	tenantID    uuid.UUID
	memberEmail string
	memberID    string
	fakeRBAC    *fakeMemberRoleClient
	fakeDify    *fakeJoinWorkspaceClient
}

func newWorkspaceJoinFixture(t *testing.T) *workspaceJoinFixture {
	t.Helper()

	ctx := context.Background()
	testDataSource := testdb.NewUniqueTestDataSource()

	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(testDataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(testDataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	workspaceRepo := workspace.NewWorkspaceRepo(enterpriseClient, difyClient, logger)
	memberRepo := account.NewMemberRepo(difyClient, enterpriseClient, common.EnginePostgres, logger)
	sysConfigRepo := sysconf.NewSysConfigRepo(enterpriseClient)

	now := time.Now().UTC()
	memberID := uuid.New()
	memberEmail := "member@example.com"
	_, err = difyClient.DifyAccount.Create().
		SetID(memberID).
		SetEmail(memberEmail).
		SetName("Member User").
		SetStatus("active").
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("America/New_York").
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetInitializedAt(now).
		SetNillableAvatar(nil).
		Save(ctx)
	require.NoError(t, err)

	tenant, err := difyClient.Tenant.Create().
		SetName("Test Workspace").
		SetStatus("normal").
		SetPlan("basic").
		SetCreatedAt(now).
		SetEncryptPublicKey("").
		SetCustomConfig("{}").
		SetUpdatedAt(now).
		Save(ctx)
	require.NoError(t, err)

	fakeRBAC := &fakeMemberRoleClient{}
	fakeDifyWorkspace := &fakeJoinWorkspaceClient{repo: workspaceRepo, member: memberRepo}
	defaultWorkspace := &DefaultWorkspaceUsecase{
		sysConfigRepo:  sysConfigRepo,
		workspaceRepo:  workspaceRepo,
		memberRepo:     memberRepo,
		difyClient:     &fakeJoinDifyClient{workspace: fakeDifyWorkspace},
		rbacMemberRole: fakeRBAC,
		logger:         logger,
	}
	return &workspaceJoinFixture{
		usecase: &WorkspaceUsecase{
			repo:             workspaceRepo,
			memberRepo:       memberRepo,
			rbacMemberRole:   fakeRBAC,
			rbacOwner:        fakeRBAC,
			logger:           logger,
			difyClient:       &fakeJoinDifyClient{workspace: fakeDifyWorkspace},
			difyRedis:        nil,
			serverConf:       nil,
			defaultWorkspace: defaultWorkspace,
		},
		tenantID:    tenant.ID,
		memberEmail: memberEmail,
		memberID:    memberID.String(),
		fakeRBAC:    fakeRBAC,
		fakeDify:    fakeDifyWorkspace,
	}
}

func TestWorkspaceUsecase_TryAddAccountToDefaultWorkspace_UsesDifyJoinMember(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)
	require.NoError(t, fixture.usecase.defaultWorkspace.SetDefaultWorkspace(context.Background(), fixture.tenantID.String()))

	workspaceID, joined, err := fixture.usecase.TryAddAccountToDefaultWorkspace(context.Background(), fixture.memberID)

	require.NoError(t, err)
	require.True(t, joined)
	require.Equal(t, fixture.tenantID.String(), workspaceID)
	require.Len(t, fixture.fakeDify.joinCalls, 1)
	require.Equal(t, fixture.memberID, fixture.fakeDify.joinCalls[0].AccountId)
	require.Equal(t, fixture.memberEmail, fixture.fakeDify.joinCalls[0].Email)
	require.Equal(t, fixture.tenantID.String(), fixture.fakeDify.joinCalls[0].WorkspaceId)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(fixture.fakeDify.joinCalls[0].Role))
	require.False(t, ptr.Deref(fixture.fakeDify.joinCalls[0].Current))
}

func TestWorkspaceUsecase_Join_LegacyRole(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)

	err := fixture.usecase.Join(context.Background(), WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		Role:        account.WorkspaceMemberRoleNormal.String(),
		WorkspaceID: fixture.tenantID.String(),
	})
	require.NoError(t, err)
	require.Empty(t, fixture.fakeRBAC.replaceRoleIDs)
	require.Len(t, fixture.fakeDify.joinCalls, 1)
	require.Equal(t, fixture.memberID, fixture.fakeDify.joinCalls[0].AccountId)
	require.Equal(t, fixture.memberEmail, fixture.fakeDify.joinCalls[0].Email)
	require.Equal(t, fixture.tenantID.String(), fixture.fakeDify.joinCalls[0].WorkspaceId)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(fixture.fakeDify.joinCalls[0].Role))

	joins, err := fixture.usecase.repo.FindByAccountID(context.Background(), fixture.memberID)
	require.NoError(t, err)
	require.Len(t, joins, 1)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), joins[0].Role)
}

func TestWorkspaceUsecase_Join_RBACRoleID(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)
	actorID := uuid.New().String()
	claims := &auth.EnterpriseClaims{UserID: actorID}
	ctx := jwtctx.NewContext(context.Background(), claims)
	roleID := uuid.New().String()

	err := fixture.usecase.Join(ctx, WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		Role:        account.WorkspaceMemberRoleNormal.String(),
		RbacRole:    roleID,
		WorkspaceID: fixture.tenantID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, fixture.tenantID.String(), fixture.fakeRBAC.replaceTenantID)
	require.Equal(t, actorID, fixture.fakeRBAC.replaceActorID)
	require.Equal(t, fixture.memberID, fixture.fakeRBAC.replaceTargetID)
	require.Equal(t, []string{roleID}, fixture.fakeRBAC.replaceRoleIDs)
	require.Len(t, fixture.fakeDify.joinCalls, 1)
	require.Equal(t, fixture.memberID, fixture.fakeDify.joinCalls[0].AccountId)
	require.Equal(t, fixture.memberEmail, fixture.fakeDify.joinCalls[0].Email)
	require.Equal(t, fixture.tenantID.String(), fixture.fakeDify.joinCalls[0].WorkspaceId)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(fixture.fakeDify.joinCalls[0].Role))
	require.Equal(t, actorID, ptr.Deref(fixture.fakeDify.joinCalls[0].OperatorAccountId))

	joins, err := fixture.usecase.repo.FindByAccountID(context.Background(), fixture.memberID)
	require.NoError(t, err)
	require.Len(t, joins, 1)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), joins[0].Role)
}

func TestWorkspaceUsecase_Join_InvalidRole(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)

	err := fixture.usecase.Join(context.Background(), WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		Role:        "not-a-role",
		WorkspaceID: fixture.tenantID.String(),
	})
	require.ErrorIs(t, err, enterpriseerrors.ErrorInvalidWorkspaceMemberRole)
}

func (f *fakeJoinWorkspaceClient) CleanupResources(context.Context, string) error { return nil }

func TestWorkspaceUsecase_Join_NilRBACClient(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)
	var client *rbacclient.Client
	fixture.usecase.rbacOwner = client
	fixture.usecase.rbacMemberRole = client

	err := fixture.usecase.Join(context.Background(), WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		Role:        account.WorkspaceMemberRoleNormal.String(),
		RbacRole:    "role-1",
		WorkspaceID: fixture.tenantID.String(),
	})
	require.NoError(t, err)
	require.Len(t, fixture.fakeDify.joinCalls, 1)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(fixture.fakeDify.joinCalls[0].Role))
}

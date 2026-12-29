package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

type roleTestWorkspaceRepo struct{ biz.AdminWorkspaceRepo }

func (roleTestWorkspaceRepo) FindByID(_ context.Context, id string) (*biz.AdminWorkspace, error) {
	return &biz.AdminWorkspace{ID: id, Status: "normal"}, nil
}

type roleTestAccountRepo struct{ biz.AdminMemberRepo }

func (roleTestAccountRepo) FindByID(_ context.Context, id string) (*biz.AdminMember, error) {
	return &biz.AdminMember{ID: id, Status: "active"}, nil
}

type roleTestMembershipRepo struct{ biz.AdminWorkspaceMemberRepo }

func (roleTestMembershipRepo) FindByWorkspaceIDAndMemberID(_ context.Context, wid, mid string) (*biz.AdminWorkspaceMember, error) {
	return &biz.AdminWorkspaceMember{WorkspaceID: wid, MemberID: mid, WorkspaceRole: "normal"}, nil
}

type roleTestRBAC struct {
	rbacclient.MemberRoleClient
	bound []*rbacclient.Role
}

func (r *roleTestRBAC) ListRoles(_ context.Context, wid, _ string) ([]*rbacclient.Role, error) {
	return []*rbacclient.Role{{Id: "student-id", TenantID: wid, Name: "Student"}}, nil
}

func (r *roleTestRBAC) ListMemberRoles(context.Context, string, string, string) ([]*rbacclient.Role, error) {
	return r.bound, nil
}

func (r *roleTestRBAC) ReplaceMemberRoles(_ context.Context, _, _, _ string, ids []string) ([]*rbacclient.Role, error) {
	r.bound = []*rbacclient.Role{{Id: ids[0]}}
	return r.bound, nil
}

func TestAdminUpdateWorkspaceMemberHTTP(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	redisClient := redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	rbac := &roleTestRBAC{bound: []*rbacclient.Role{{Id: "prior"}}}
	uc := biz.NewAdminWorkspaceMemberUsecase(roleTestMembershipRepo{}, roleTestWorkspaceRepo{}, roleTestAccountRepo{}, nil,
		rbac, slog.Default(), &conf.Server{Dify: &conf.Server_Dify{Endpoint: "http://dify.test"}}, redisutil.NewDifyRedis(redisClient))
	server := khttp.NewServer(khttp.ResponseEncoder(enterpriseResponseEncoder))
	adminapi.RegisterWorkspaceMemberServiceHTTPServer(server, service.NewAdminWorkspaceMemberService(uc, nil, rbac, slog.Default()))
	require.True(t, NewAdminApiRouterList()(t.Context(), adminapi.OperationWorkspaceMemberServiceUpdateWorkspaceMember))

	path := "/admin-api/v1/workspaces/" + wid + "/members/" + mid
	put := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		server.ServeHTTP(res, req)
		return res
	}
	for _, body := range []string{`{}`, `{"workspace_role":"normal","rbac_role_name":"Student"}`, `{"rbac_role_name":"  "}`} {
		res := put(body)
		require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	}
	require.Equal(t, http.StatusNotFound, put(`{"rbac_role_name":"Missing"}`).Code)
	require.Equal(t, "prior", rbac.bound[0].Id)

	res := put(`{"rbac_role_name":" Student "}`)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.JSONEq(t, fmt.Sprintf(`{"workspace_id":%q,"member_id":%q,"workspace_role":"normal","rbac_role_id":"student-id","rbac_role_name":"Student"}`, wid, mid), res.Body.String())
	require.Equal(t, "student-id", rbac.bound[0].Id)
}

func TestAdminWorkspaceMemberBuiltinRoleValidation(t *testing.T) {
	add := &adminapi.AddWorkspaceMemberReq{WorkspaceId: uuid.NewString(), MemberId: uuid.NewString()}
	update := &adminapi.UpdateWorkspaceMemberReq{WorkspaceId: add.WorkspaceId, MemberId: add.MemberId}
	for _, role := range []string{"", "owner", "admin", "editor", "normal"} {
		add.WorkspaceRole, update.WorkspaceRole = role, role
		require.NoError(t, add.Validate(), role)
		require.NoError(t, update.Validate(), role)
	}
	add.WorkspaceRole, update.WorkspaceRole = "unknown", "unknown"
	require.Error(t, add.Validate())
	require.Error(t, update.Validate())
}

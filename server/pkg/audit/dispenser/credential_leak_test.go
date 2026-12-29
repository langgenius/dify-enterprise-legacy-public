package dispenser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/util/log"
	"github.com/stretchr/testify/require"
)

const (
	testAdminKey       = "test-admin-key-0123456789"
	testAdminKeyMasked = "test****6789"
	testSysUserName    = "Dashboard Admin"
	testMemberName     = "Workspace Member"
)

var (
	testTenantID   = uuid.New()
	testResourceID = uuid.New()
	testDocumentID = uuid.New()
	testCreatorID  = uuid.New()
)

type recordingAuditRepo struct {
	biz.AuditLogRepo
	logs []*biz.AuditLog
}

func (r *recordingAuditRepo) Create(_ context.Context, log *biz.AuditLog) (*biz.AuditLog, error) {
	r.logs = append(r.logs, log)
	return log, nil
}

type emptyLookupRepo struct{ biz.AuditResourceLookupRepo }

func (emptyLookupRepo) Get(context.Context, *biz.AuditResourceLookupSelector) (*biz.AuditResourceLookup, error) {
	return nil, errors.New("not found")
}

func (emptyLookupRepo) UpdateOrCreate(_ context.Context, lookup *biz.AuditResourceLookup) (*biz.AuditResourceLookup, error) {
	return lookup, nil
}

type stubDifyRepo struct{ biz.DifyRepo }

func (stubDifyRepo) GetTenantByID(context.Context, string) (*biz.Tenant, error) {
	return &biz.Tenant{ID: testTenantID, Name: "tenant"}, nil
}

func (stubDifyRepo) GetAccountByID(context.Context, string) (*biz.Account, error) {
	return &biz.Account{ID: testCreatorID, Name: testMemberName}, nil
}

func (stubDifyRepo) GetAppByID(context.Context, string) (*biz.App, error) {
	return &biz.App{ID: testResourceID, TenantID: testTenantID, Name: "app"}, nil
}

func (stubDifyRepo) GetDatasetByID(context.Context, string) (*biz.Dataset, error) {
	return &biz.Dataset{ID: testResourceID, TenantID: testTenantID, Name: "dataset"}, nil
}

type stubEnterpriseRepo struct{ biz.EnterpriseRepo }

func (stubEnterpriseRepo) GetModelCredentialJobAuditContexts(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*biz.ModelCredentialJobAuditContext, error) {
	contexts := make(map[uuid.UUID]*biz.ModelCredentialJobAuditContext, len(ids))
	for _, id := range ids {
		contexts[id] = &biz.ModelCredentialJobAuditContext{
			Operation: "rotate", PluginID: "provider/test", PluginVersion: "1.0.0",
			WorkspaceIDs: []uuid.UUID{testTenantID}, Total: 2, Counts: map[string]int{"succeeded": 1, "failed": 1},
		}
	}
	return contexts, nil
}

func (stubEnterpriseRepo) GetSysUserByEmail(context.Context, string) (*biz.SysUser, error) {
	return &biz.SysUser{ID: testCreatorID.String(), Name: testSysUserName}, nil
}

func processForTest(entry *biz.LogEntry) ([]*biz.AuditLog, string) {
	var output bytes.Buffer
	repo := &recordingAuditRepo{}
	d := &dispenser{
		router:         apiRouter,
		logger:         log.NewLogger(log.WithWriter(&output)),
		auditRepo:      repo,
		lookupRepo:     emptyLookupRepo{},
		difyRepo:       stubDifyRepo{},
		enterpriseRepo: stubEnterpriseRepo{},
		handlerTimeout: time.Minute,
	}
	d.processEntry(entry)
	return repo.logs, output.String()
}

func TestHandlersDoNotLeakCredential(t *testing.T) {
	resourceResponse := fmt.Sprintf(`{"id":%q,"name":"resource","created_by":%q}`, testResourceID, testCreatorID)
	documentsResponse := fmt.Sprintf(`{"dataset":{"id":%q},"documents":[{"id":%q,"name":"doc"}]}`, testResourceID, testDocumentID)
	appPath := "/console/api/apps/" + testResourceID.String()
	datasetPath := "/console/api/datasets/" + testResourceID.String()

	membersPath := "/admin-api/v1/workspaces/" + testTenantID.String() + "/members"
	roleResponse := fmt.Sprintf(`{"member_id":%q,"rbac_role_id":"student-id","rbac_role_name":"Student"}`, testResourceID)

	cases := []struct {
		name         string
		method       httpUtils.HTTPMethod
		path         string
		request      string
		response     string
		operatorName string // empty when nothing should be recorded
	}{
		{name: "add custom member", method: httpUtils.HTTP_METHOD_POST, path: membersPath, response: roleResponse, operatorName: testAdminKeyMasked},
		{name: "update custom member", method: httpUtils.HTTP_METHOD_PUT, path: membersPath + "/" + testResourceID.String(), response: roleResponse, operatorName: testAdminKeyMasked},
		{name: "create app", method: httpUtils.HTTP_METHOD_POST, path: "/console/api/apps", response: resourceResponse, operatorName: testAdminKeyMasked},
		{name: "copy app", method: httpUtils.HTTP_METHOD_POST, path: appPath + "/copy", response: resourceResponse, operatorName: testAdminKeyMasked},
		{name: "toggle web app", method: httpUtils.HTTP_METHOD_POST, path: appPath + "/site-enable", response: resourceResponse, operatorName: testAdminKeyMasked},
		{name: "set web app access", method: httpUtils.HTTP_METHOD_PUT, path: appPath + "/webapp-access", request: `{"access_mode":"public"}`},
		{name: "toggle app api", method: httpUtils.HTTP_METHOD_POST, path: appPath + "/api-enable", response: resourceResponse, operatorName: testAdminKeyMasked},
		{name: "create dataset", method: httpUtils.HTTP_METHOD_POST, path: "/console/api/datasets", response: resourceResponse, operatorName: testAdminKeyMasked},
		{name: "update dataset permission", method: httpUtils.HTTP_METHOD_PATCH, path: datasetPath, request: `{"permission":"only_me"}`, response: resourceResponse, operatorName: testAdminKeyMasked},
		{name: "rejected dataset permission update", method: httpUtils.HTTP_METHOD_PATCH, path: datasetPath, request: `{"permission":"only_me"}`, response: `{"code":"unauthorized"}`},
		{name: "create dataset with documents", method: httpUtils.HTTP_METHOD_POST, path: "/console/api/datasets/init", response: documentsResponse},
		{name: "upload documents", method: httpUtils.HTTP_METHOD_POST, path: datasetPath + "/documents", response: documentsResponse},
		{name: "dashboard login", method: httpUtils.HTTP_METHOD_POST, path: "/v1/dashboard/api/login", request: `{"email":"admin@example.com"}`, response: `{}`, operatorName: testSysUserName},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs, output := processForTest(&biz.LogEntry{
				Method:       tc.method,
				Path:         tc.path,
				Request:      []byte(tc.request),
				Response:     []byte(tc.response),
				ResponseCode: 200,
				UserName:     testAdminKey,
			})

			require.Contains(t, output, "handling entry")
			require.NotContains(t, output, testAdminKey)
			require.NotContains(t, output, "panic occurred")
			if tc.operatorName == "" {
				require.Empty(t, logs)
				return
			}
			require.Len(t, logs, 1)
			require.Equal(t, tc.operatorName, logs[0].OperatorName)
			stored, err := json.Marshal(logs[0])
			require.NoError(t, err)
			require.NotContains(t, string(stored), testAdminKey)
		})
	}
}

func TestSessionOperatorKeepsAccountName(t *testing.T) {
	logs, _ := processForTest(&biz.LogEntry{
		Method:   httpUtils.HTTP_METHOD_POST,
		Path:     "/console/api/apps",
		Response: fmt.Appendf(nil, `{"id":%q,"name":"app","created_by":%q}`, testResourceID, testCreatorID),
		UserID:   testCreatorID.String(),
	})
	require.Len(t, logs, 1)
	require.Equal(t, testMemberName, logs[0].OperatorName)
}

func TestModelCredentialJobAuditUsesMaskedOperatorAndJobID(t *testing.T) {
	jobID := uuid.New()
	logs, output := processForTest(&biz.LogEntry{
		Method:       httpUtils.HTTP_METHOD_POST,
		Path:         "/admin-api/v1/model-credential-jobs",
		UserName:     testAdminKey,
		ResponseCode: 202,
		Response:     fmt.Appendf(nil, `{"job_id":%q}`, jobID),
	})
	require.Len(t, logs, 1)
	require.Equal(t, jobID, logs[0].ResourceID)
	require.Equal(t, testTenantID, logs[0].WorkspaceID)
	require.Equal(t, "rotate", logs[0].Extras["operation"])
	require.Equal(t, "provider/test", logs[0].Extras["plugin_id"])
	require.Equal(t, "1.0.0", logs[0].Extras["plugin_version"])
	require.Equal(t, "partially_succeeded", logs[0].Extras["job_status"])
	require.Equal(t, 1, logs[0].Extras["failed"])
	require.Equal(t, testAdminKeyMasked, logs[0].OperatorName)
	require.NotContains(t, output, testAdminKey)
}

func TestAdminUpdateCustomWorkspaceRoleAudit(t *testing.T) {
	entry := &biz.LogEntry{
		Method:       httpUtils.HTTP_METHOD_PUT,
		Path:         "/admin-api/v1/workspaces/" + testTenantID.String() + "/members/" + testResourceID.String(),
		UserName:     testAdminKey,
		ResponseCode: 200,
		Response:     fmt.Appendf(nil, `{"member_id":%q,"rbac_role_id":"student-id","rbac_role_name":"Student"}`, testResourceID),
	}
	logs, _ := processForTest(entry)
	require.Len(t, logs, 1)
	require.Equal(t, v1.AuditOperationType_OPERATION_TYPE_UPDATE, logs[0].OperationType)
	require.Equal(t, testResourceID, logs[0].ResourceID)
	require.Equal(t, "student-id", logs[0].Extras["rbac_role_id"])
	require.Equal(t, "Student", logs[0].Extras["rbac_role_name"])

	entry.ResponseCode = 409
	logs, _ = processForTest(entry)
	require.Empty(t, logs)
}

func TestToolCredentialJobAuditUsesMaskedOperatorAndJobID(t *testing.T) {
	jobID := uuid.New()
	entry := &biz.LogEntry{
		Method:       httpUtils.HTTP_METHOD_POST,
		Path:         "/admin-api/v1/tool-credential-jobs",
		UserName:     testAdminKey,
		ResponseCode: 202,
		Response:     fmt.Appendf(nil, `{"job_id":%q}`, jobID),
	}
	logs, output := processForTest(entry)
	require.Len(t, logs, 1)
	require.Equal(t, jobID, logs[0].ResourceID)
	require.Equal(t, v1.AuditResourceType_RESOURCE_TYPE_TOOL_CREDENTIAL_JOB, logs[0].ResourceType)
	require.Equal(t, testAdminKeyMasked, logs[0].OperatorName)
	require.Equal(t, "partially_succeeded", logs[0].Extras["job_status"])
	require.NotContains(t, output, testAdminKey)
	entry.ResponseCode = 400
	logs, _ = processForTest(entry)
	require.Empty(t, logs)
}

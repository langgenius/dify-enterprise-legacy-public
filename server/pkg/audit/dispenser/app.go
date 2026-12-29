package dispenser

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
	"github.com/langgenius/dify-enterprise/pkg/util/secretkey"
)

func init() {
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps$`, handleAppCreation)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/copy$`, handleAppCopy)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/imports$`, handleAppDSLImport)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/imports/(?P<import_id>[0-9a-f\-]+)/confirm$`, handleAppImportConfirm)
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/export$`, handleAppDSLExport)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/model-config$$`, handleAppPublish)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/workflows/publish$`, handleAppPublish)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/site-enable$`, handleWebAppEnable)
	apiRouter.Register(httpUtil.HTTP_METHOD_PUT, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/webapp-access$`, handleAppAccessMode)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/api-enable$`, handleAppApiEnable)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/api-keys$`, handleAppCreateApiKey)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/console/api/apps/(?P<resource_id>[0-9a-f\-]+)/api-keys/(?P<api_key_id>[0-9a-f\-]+)$`, handleAppDeleteApiKey)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)$`, handleAppDeletion)

	// Get resource lookup
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/console/api/apps$`, handleAppList)
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/console/api/apps/(?P<app_id>[0-9a-f\-]+)/api-keys$`, handleAppApiList)
}

func upsertAppAndWorkspaceLookup(ctx context.Context, dep *biz.AuditHandlerToolBox, appID, appName string, tenant *biz.Tenant) {
	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   appID,
		Scope:       biz.ResourceScopeApp.String(),
		SubjectName: appName,
		TenantID:    tenant.ID.String(),
		TenantName:  tenant.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for app", "app_id", appID, "error", err)
	}

	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   tenant.ID.String(),
		Scope:       biz.ResourceScopeWorkspace.String(),
		SubjectName: tenant.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for workspace", "workspace_id", tenant.ID, "error", err)
	}
}

func recordAppCreated(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context, res *AppCreationResponse) {
	app, err := dep.DifyRepo.GetAppByID(ctx, res.ID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", res.ID, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorName:  entry.UserName,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    uuid.MustParse(res.ID),
		ResourceName:  res.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app creation", "error", err)
		return
	}

	upsertAppAndWorkspaceLookup(ctx, dep, res.ID, res.Name, tenant)
}

func recordAppImported(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context, res *AppDSLImportResponse) {
	app, err := dep.DifyRepo.GetAppByID(ctx, res.AppID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", res.AppID, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorName:  entry.UserName,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_APP_IMPORT_DSL,
		ResourceID:    app.ID,
		ResourceName:  app.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app import dsl", "error", err)
		return
	}

	upsertAppAndWorkspaceLookup(ctx, dep, res.AppID, app.Name, tenant)
}

type AppCreationResponse struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Name        string `json:"name"`
	Mode        string `json:"mode"`
	CreatedBy   string `json:"created_by"`
}

func handleAppCreation(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AppCreationResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}
	attributeToCreator(entry, res.CreatedBy)

	recordAppCreated(entry, dep, ctx, &res)
}

func handleAppCopy(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AppCreationResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}
	attributeToCreator(entry, res.CreatedBy)

	recordAppCreated(entry, dep, ctx, &res)
}

type AppDSLImportResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	AppID  string `json:"app_id"`
}

func handleAppDSLImport(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AppDSLImportResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode request body for request", "entry", entry.String())
		return
	}

	if entry.UserID == "" {
		dep.Logger.Warn("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	recordAppImported(entry, dep, ctx, &res)
}

func handleAppImportConfirm(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AppDSLImportResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}

	if entry.UserID == "" {
		dep.Logger.Warn("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	recordAppImported(entry, dep, ctx, &res)
}

func handleAppDSLExport(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}
	appID := entry.PathParams["app_id"]
	if appID == "" {
		dep.Logger.Error("app id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	// get app
	app, err := dep.DifyRepo.GetAppByID(ctx, appID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", appID, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", appID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_APP_EXPORT_DSL,
		ResourceID:    uuid.MustParse(appID),
		ResourceName:  app.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app export", "error", err)
		return
	}
	// update lookup repo
	upsertAppAndWorkspaceLookup(ctx, dep, appID, app.Name, tenant)
}

func handleAppPublish(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	appID := entry.PathParams["app_id"]
	if appID == "" {
		dep.Logger.Error("app id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}
	if entry.UserID == "" {
		dep.Logger.Error("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	// get app
	app, err := dep.DifyRepo.GetAppByID(ctx, appID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", appID, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", appID, "error", err)
		return
	}
	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_APP_PUBLISH,
		ResourceID:    uuid.MustParse(appID),
		ResourceName:  app.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app publish", "error", err)
		return
	}
	// update lookup repo
	upsertAppAndWorkspaceLookup(ctx, dep, appID, app.Name, tenant)
}

type WebAppEnableResponse struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	EnableSite bool   `json:"enable_site"`
	CreatedBy  string `json:"created_by"`
}

func handleWebAppEnable(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res WebAppEnableResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode request body for request", "entry", entry.String())
		return
	}
	attributeToCreator(entry, res.CreatedBy)

	// get app
	app, err := dep.DifyRepo.GetAppByID(ctx, res.ID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", res.ID, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: func() biz.OperationType {
			if res.EnableSite {
				return v1.AuditOperationType_OPERATION_TYPE_APP_ENABLE_WEB_APP
			}
			return v1.AuditOperationType_OPERATION_TYPE_APP_DISABLE_WEB_APP
		}(),
		ResourceID:   uuid.MustParse(res.ID),
		ResourceName: res.Name,
		IPAddress:    entry.IPAddress,
		OperatedAt:   entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for web app enable", "error", err)
		return
	}

	upsertAppAndWorkspaceLookup(ctx, dep, res.ID, res.Name, tenant)
}

func handleAppAccessMode(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	appID := entry.PathParams["app_id"]
	if entry.UserID == "" {
		dep.Logger.Error("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}
	if entry.ResponseCode != http.StatusOK {
		dep.Logger.Info("web app access update failed, not recording", "app_id", appID, "status_code", entry.ResponseCode)
		return
	}

	app, err := dep.DifyRepo.GetAppByID(ctx, appID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", appID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_APP_MODIFY_WEB_APP_ACCESS_MODE_PERMISSIONS,
		ResourceID:    app.ID,
		ResourceName:  app.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app access mode update", "error", err)
		return
	}

	upsertAppAndWorkspaceLookup(ctx, dep, appID, app.Name, tenant)
}

type AppApiEnableResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	EnableAPI bool   `json:"enable_api"`
	CreatedBy string `json:"created_by"`
}

func handleAppApiEnable(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AppApiEnableResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode request body for request", "entry", entry.String())
		return
	}
	attributeToCreator(entry, res.CreatedBy)

	// get app
	app, err := dep.DifyRepo.GetAppByID(ctx, res.ID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", res.ID, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   tenant.ID,
		WorkspaceName: tenant.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: func() biz.OperationType {
			if res.EnableAPI {
				return v1.AuditOperationType_OPERATION_TYPE_APP_ENABLE_API
			}
			return v1.AuditOperationType_OPERATION_TYPE_APP_DISABLE_API
		}(),
		ResourceID:   uuid.MustParse(res.ID),
		ResourceName: res.Name,
		IPAddress:    entry.IPAddress,
		OperatedAt:   entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app api enable/disable", "error", err)
		return
	}

	upsertAppAndWorkspaceLookup(ctx, dep, res.ID, res.Name, tenant)
}

type AppCreateApiKeyResponse struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Token string `json:"token"`
}

func handleAppCreateApiKey(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	appID := entry.PathParams["app_id"]
	if appID == "" {
		dep.Logger.Error("app id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	var res AppCreateApiKeyResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String(), "error", err)
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	app, err := dep.DifyRepo.GetAppByID(ctx, appID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", appID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:         uuid.MustParse(entry.UserID),
		OperatorType:       v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:       entry.UserName,
		WorkspaceID:        tenant.ID,
		WorkspaceName:      tenant.Name,
		ResourceType:       v1.AuditResourceType_RESOURCE_TYPE_API_KEY,
		OperationType:      v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:         uuid.MustParse(res.ID),
		ResourceName:       secretkey.MaskSecretKey(res.Token),
		ParentResourceID:   app.ID,
		ParentResourceName: app.Name,
		IPAddress:          entry.IPAddress,
		OperatedAt:         entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app api key creation", "error", err)
		return
	}

	if _, err = dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   appID,
		Scope:       biz.ResourceScopeApp.String(),
		SubjectName: app.Name,
		TenantID:    tenant.ID.String(),
		TenantName:  tenant.Name,
		ParentID:    app.ID.String(),
		ParentName:  app.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for app", "app_id", appID, "error", err)
		return
	}
	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   tenant.ID.String(),
		Scope:       biz.ResourceScopeWorkspace.String(),
		SubjectName: tenant.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for workspace", "workspace_id", tenant.ID, "error", err)
		return
	}
}

func handleAppDeleteApiKey(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	appID := entry.PathParams["resource_id"]
	if appID == "" {
		dep.Logger.Error("app id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}
	apiKeyID := entry.PathParams["api_key_id"]
	if apiKeyID == "" {
		dep.Logger.Error("api key id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	app, err := dep.DifyRepo.GetAppByID(ctx, appID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", appID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	var (
		apiToken string
	)
	lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &apiKeyID,
		Scope:     ptr.StringPtr(biz.ResourceScopeAPIKey.String()),
	})
	if err != nil {
		dep.Logger.Error("failed to get api key lookup for id", "api_key_id", apiKeyID, "error", err)
	} else {
		apiToken = lookup.SubjectName
	}

	auditLog := &biz.AuditLog{
		OperatorID:         uuid.MustParse(entry.UserID),
		OperatorType:       v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:       entry.UserName,
		WorkspaceID:        tenant.ID,
		WorkspaceName:      tenant.Name,
		ResourceType:       v1.AuditResourceType_RESOURCE_TYPE_API_KEY,
		OperationType:      v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:         uuid.MustParse(apiKeyID),
		ResourceName:       secretkey.MaskSecretKey(apiToken),
		ParentResourceID:   app.ID,
		ParentResourceName: app.Name,
		IPAddress:          entry.IPAddress,
		OperatedAt:         entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app api key deletion", "error", err)
		return
	}

	upsertAppAndWorkspaceLookup(ctx, dep, appID, app.Name, tenant)
}

func handleAppDeletion(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	appID := entry.PathParams["app_id"]
	if appID == "" {
		dep.Logger.Error("app id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	if entry.ResponseCode >= 400 {
		dep.Logger.Info("app deletion request failed, not recording", "app_id", appID, "status_code", entry.ResponseCode)
		return
	}

	resourceID, err := uuid.Parse(appID)
	if err != nil {
		dep.Logger.Error("app id is not a valid uuid, cannot log audit entry", "app_id", appID, "error", err)
		return
	}

	var (
		appName       string
		workspaceID   = uuid.Nil
		workspaceName string
	)

	lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &appID,
		Scope:     ptr.StringPtr(biz.ResourceScopeApp.String()),
	})
	if err != nil {
		dep.Logger.Error("failed to get app lookup for id, recording deletion with unknown workspace", "app_id", appID, "error", err)
	} else {
		appName = lookup.SubjectName
		if parsedTenantID, parseErr := uuid.Parse(lookup.TenantID); parseErr == nil {
			workspaceID = parsedTenantID
			workspaceName = lookup.TenantName
		} else {
			dep.Logger.Error("app lookup has no valid tenant id, recording deletion with unknown workspace", "app_id", appID, "tenant_id", lookup.TenantID, "error", parseErr)
		}
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    resourceID,
		ResourceName:  appName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for app deletion", "error", err)
		return
	}
}

// for lookup
type AppListResponse_App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type AppListResponse struct {
	Data []*AppListResponse_App `json:"data"`
}

func handleAppList(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AppListResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String(), "error", err)
		return
	}

	if len(res.Data) == 0 {
		dep.Logger.Info("no apps found in response for entry, skipping", "entry", entry.String())
		return
	}

	app, err := dep.DifyRepo.GetAppByID(ctx, res.Data[0].ID)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", res.Data[0].ID, "error", err)
		return
	}
	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	for _, app := range res.Data {
		if app.ID == "" || app.Name == "" {
			dep.Logger.Error("app id or name is empty for entry, cannot log audit entry", "entry", entry.String())
			continue
		}

		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   app.ID,
			Scope:       biz.ResourceScopeApp.String(),
			SubjectName: app.Name,
			TenantID:    tenant.ID.String(),
			TenantName:  tenant.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for app", "app_id", app.ID, "error", err)
			continue
		}
	}
}

type AppApiListResponse_AppApi struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}
type AppApiListResponse struct {
	Data []*AppApiListResponse_AppApi `json:"data"`
}

func handleAppApiList(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	app_id := entry.PathParams["app_id"]
	if app_id == "" {
		dep.Logger.Error("app id is empty for entry, cannot log audit entry", "entry", entry.String())
		return
	}

	var res AppApiListResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String(), "error", err)
		return
	}

	app, err := dep.DifyRepo.GetAppByID(ctx, app_id)
	if err != nil {
		dep.Logger.Error("failed to get app by id", "app_id", app_id, "error", err)
		return
	}

	tenant, err := dep.DifyRepo.GetTenantByID(ctx, app.TenantID.String())
	if err != nil {
		dep.Logger.Error("failed to get tenant by id", "tenant_id", app.TenantID, "error", err)
		return
	}

	for _, api := range res.Data {
		if api.ID == "" || api.Token == "" {
			continue
		}

		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   api.ID,
			Scope:       biz.ResourceScopeAPIKey.String(),
			SubjectName: secretkey.MaskSecretKey(api.Token),
			TenantID:    tenant.ID.String(),
			TenantName:  tenant.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for api", "api_id", api.ID, "error", err)
			continue
		}
	}

}

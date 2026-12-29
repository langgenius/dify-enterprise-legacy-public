package dispenser

import (
	"context"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	enterpriseBiz "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

func init() {
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console_sso_login_account_login$`, handleConsoleSSOLogin)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console_sso_login_account_new$`, handleConsoleSSOLoginAccountNew)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console_sso_login_workspace_new$`, handleConsoleSSOLoginWorkspaceNew)
}

func handleConsoleSSOLoginAccountNew(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleConsoleSSOLoginAccountNew", "entry", entry)
	var res enterpriseBiz.SSOLoginResult
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(res.Account.ID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM,
		OperatorName:  res.Account.Name,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		ResourceID:    uuid.MustParse(res.Account.ID),
		ResourceName:  res.Account.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for member create", "error", err)
		return
	}
}

func handleConsoleSSOLoginWorkspaceNew(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleConsoleSSOLoginWorkspaceNew", "entry", entry)
	var res enterpriseBiz.SSOLoginResult
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(res.Account.ID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM,
		OperatorName:  res.Account.Name,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE,
		ResourceID:    uuid.MustParse(res.Workspace.Id),
		ResourceName:  res.Workspace.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for workspace create", "error", err)
		return
	}
}

func handleConsoleSSOLogin(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleConsoleSSOLogin", "entry", entry)
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		ResourceID:    uuid.MustParse(entry.UserID),
		ResourceName:  entry.UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for member login", "error", err)
		return
	}

}

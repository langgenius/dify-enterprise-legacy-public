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
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/web_sso_login$`, handleWebSSOLogin)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/web_sso_external_login$`, handleWebSSOExternalLogin)
}

func handleWebSSOLogin(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleWebSSOLogin", "entry", entry)
	var res enterpriseBiz.WebSSOLoginResult
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(res.User.ID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  res.User.Name,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WEB_APP,
		ResourceID:    uuid.MustParse(res.App.AppID),
		ResourceName:  res.App.Title,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for web sso login", "error", err)
	}

	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   res.User.ID,
		Scope:       biz.ResourceScopeMember.String(),
		SubjectName: res.User.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for member", "member_id", res.User.ID, "error", err)
	}
}

func handleWebSSOExternalLogin(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleWebSSOExternalLogin", "entry", entry)
	var res enterpriseBiz.WebSSOExternalLoginResult
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response body for request", "entry", entry.String())
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_EXTERNAL_USER,
		OperatorName:  res.Email,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WEB_APP,
		ResourceID:    uuid.MustParse(res.App.AppID),
		ResourceName:  res.App.Title,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for web sso external login", "error", err)
	}
}

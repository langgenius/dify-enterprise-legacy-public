package dispenser

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	enterpriseBiz "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

func init() {
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/dashboard_sso_login$`, handleDashboardSSOLogin)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/dashboard_sso_new_user$`, handleDashboardSSONewUser)
}

type DashboardSSOLoginData struct {
	User enterpriseBiz.User `json:"user"`
}

func handleDashboardSSOLogin(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleDashboardSSOLogin", "entry", entry)

	var loginData DashboardSSOLoginData
	if err := json.Unmarshal(entry.Response, &loginData); err != nil {
		dep.Logger.Error("failed to decode response body for dashboard sso login", "entry", entry.String(), "error", err)
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	userUUID, err := uuid.Parse(entry.UserID)
	if err != nil {
		dep.Logger.Error("failed to parse user id as uuid", "user_id", entry.UserID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    userUUID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  loginData.User.Name,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		ResourceID:    userUUID,
		ResourceName:  entry.UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for dashboard sso login", "error", err)
		return
	}
}

func handleDashboardSSONewUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	dep.Logger.Info("handleDashboardSSONewUser", "entry", entry)

	var newUserData DashboardSSOLoginData
	if err := json.Unmarshal(entry.Response, &newUserData); err != nil {
		dep.Logger.Error("failed to decode response body for dashboard sso new user", "entry", entry.String(), "error", err)
		return
	}

	userUUID, err := uuid.Parse(entry.UserID)
	if err != nil {
		dep.Logger.Error("failed to parse user id as uuid", "user_id", entry.UserID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    userUUID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM,
		OperatorName:  newUserData.User.Name,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		ResourceID:    userUUID,
		ResourceName:  entry.UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for dashboard sso new user", "error", err)
		return
	}

}

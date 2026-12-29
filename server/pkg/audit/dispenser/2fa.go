package dispenser

import (
	"context"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

func init() {
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/v1/dashboard/api/mfa/enroll$`, handle2FABind)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/v1/dashboard/api/mfa$`, handle2FAUnbind)
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/v1/dashboard/api/mfa/backup-codes/refresh$`, handleGenerateBackupCode)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/v1/dashboard/api/mfa/enable/individual$`, handleIndividual2FAEnable)
}

func handle2FABind(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_SYSTEM_USER_BIND_2FA,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		ResourceID:    uuid.MustParse(entry.UserID),
		ResourceName:  entry.UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for 2FA bind", "error", err)
		return
	}

	handleGenerateBackupCode(entry, dep, ctx) // Generate backup codes after binding
}

func handle2FAUnbind(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_SYSTEM_USER_UNBIND_2FA,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		ResourceID:    uuid.MustParse(entry.UserID),
		ResourceName:  entry.UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for 2FA unbind", "error", err)
		return
	}
}

func handleGenerateBackupCode(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_SYSTEM_USER_GENERATE_BACKUP_CODE,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		ResourceID:    uuid.MustParse(entry.UserID),
		ResourceName:  entry.UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for backup code generation", "error", err)
		return
	}
}

type Individual2FAEnableReq struct {
	Enabled bool `json:"enabled"`
}

func handleIndividual2FAEnable(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var req Individual2FAEnableReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request body for individual 2FA enable", "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:   uuid.MustParse(entry.UserID),
		OperatorType: v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName: entry.UserName,
		OperationType: func() biz.OperationType {
			if req.Enabled {
				return v1.AuditOperationType_OPERATION_TYPE_SYSTEM_USER_ENABLE_2FA_AUTH
			}
			return v1.AuditOperationType_OPERATION_TYPE_SYSTEM_USER_DISABLE_2FA_AUTH
		}(),
		ResourceType: v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		ResourceID:   uuid.MustParse(entry.UserID),
		ResourceName: entry.UserName,
		IPAddress:    entry.IPAddress,
		OperatedAt:   entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for individual 2FA enable", "error", err)
		return
	}
}

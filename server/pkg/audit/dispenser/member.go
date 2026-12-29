package dispenser

import (
	"context"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

func init() {
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/workspaces/current/members/invite-email$`, handleMemberInvite)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/console/api/workspaces/current/members/(?P<member_id>[a-zA-Z0-9-]+)$`, handleMemberDelete)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/login$`, handleMemberLoginByPassword)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/account/password$`, handleMemberResetPassword)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/console/api/email-code-login/validity$`, handleMemberLoginByCode)

	// webapp user api
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/api/login$`, handleWebAppUserLogin)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/api/email-code-login/validity$`, handleWebAppUserLoginByCode)
}

type MemberInviteReq struct {
	Emails []string `json:"emails"`
}
type MemberInviteRes struct {
	TenantID string `json:"tenant_id"`
}

func handleMemberInvite(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req MemberInviteReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for member invite", "error", err)
		return
	}
	var res MemberInviteRes
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response for member invite", "error", err)
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var (
		TenantName string
		TenantID   uuid.UUID
	)
	if res.TenantID != "" {
		tenant, err := dep.DifyRepo.GetTenantByID(ctx, res.TenantID)
		if err != nil {
			dep.Logger.Error("failed to get tenant by id ", "res.tenantid", res.TenantID, "error", err)
		} else {
			TenantName = tenant.Name
			TenantID = tenant.ID
		}
	}

	for _, email := range req.Emails {
		var (
			InviteeName string
			InviteeID   uuid.UUID
		)
		invitee, err := dep.DifyRepo.GetAccountByEmail(ctx, email)
		if err != nil {
			dep.Logger.Error("failed to get account by email ", "email", email, "error", err)
			continue
		}
		InviteeName = invitee.Name
		InviteeID = invitee.ID

		auditLog := &biz.AuditLog{
			OperatorID:    uuid.MustParse(entry.UserID),
			OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
			OperatorName:  entry.UserName,
			WorkspaceID:   TenantID,
			WorkspaceName: TenantName,
			ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
			ResourceID:    InviteeID,
			OperationType: v1.AuditOperationType_OPERATION_TYPE_MEMBER_INVITE,
			ResourceName:  InviteeName,
			IPAddress:     entry.IPAddress,
			OperatedAt:    entry.Timestamp,
		}
		if TenantName != "" {
			auditLog.WorkspaceID = uuid.MustParse(res.TenantID)
			auditLog.WorkspaceName = TenantName
		}

		if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
			dep.Logger.Error("failed to create audit log for member invite", "error", err)
			return
		}
	}

}

type WorkspaceMemberDeleteRes struct {
	TenantID string `json:"tenant_id"`
}

func handleMemberDelete(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	memberID, ok := entry.PathParams["member_id"]
	if !ok {
		dep.Logger.Error("failed to retrieve path param member_id for log entry", "entry", entry)
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var res WorkspaceMemberDeleteRes
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Error("failed to decode response for member delete", "error", err)
		return
	}

	var (
		TenantName string
	)
	if res.TenantID != "" {
		tenant, err := dep.DifyRepo.GetTenantByID(ctx, res.TenantID)
		if err != nil {
			dep.Logger.Error("failed to get tenant by id ", "res.tenantid", res.TenantID, "error", err)
		} else {
			TenantName = tenant.Name
		}
	}

	var (
		UserName string
	)

	if lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &memberID,
		Scope:     ptr.StringPtr(biz.ResourceScopeMember.String()),
	}); err == nil {
		UserName = lookup.SubjectName
	} else {
		member, err := dep.DifyRepo.GetAccountByID(ctx, memberID)
		if err != nil {
			UserName = memberID // Fallback to memberID if lookup fails
		} else {
			UserName = member.Name
		}
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  entry.UserName,
		ResourceID:    uuid.MustParse(memberID),
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceName:  UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if TenantName != "" {
		auditLog.WorkspaceID = uuid.MustParse(res.TenantID)
		auditLog.WorkspaceName = TenantName
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for member delete", "error", err)
		return
	}
}

type MemberLoginByReq struct {
	Email string `json:"email"`
}

// createLoginAuditLog creates an audit log for login operations and updates the lookup repository
func createLoginAuditLog(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context, email string, operationType string) {
	loginMember, err := dep.DifyRepo.GetAccountByEmail(ctx, email)
	if err != nil {
		dep.Logger.Error("failed to get account by email ", "email", email, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    loginMember.ID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  loginMember.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceName:  loginMember.Name,
		ResourceID:    loginMember.ID,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for ", "operationtype", operationType, "error", err)
		return
	}

	// update lookup repo
	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   loginMember.ID.String(),
		Scope:       biz.ResourceScopeMember.String(),
		SubjectName: loginMember.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for member ", "loginmember.id", loginMember.ID, "error", err)
		return
	}
}

func createInternalWebAppLoginAuditLog(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context, email string, operationType string) {
	loginMember, err := dep.DifyRepo.GetAccountByEmail(ctx, email)
	if err != nil {
		dep.Logger.Error("failed to get account by email ", "email", email, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    loginMember.ID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  loginMember.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WEB_APP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceName:  "",       // TODO: add resource name for web app
		ResourceID:    uuid.Nil, // TODO: add resource id for web app
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for ", "operationtype", operationType, "error", err)
		return
	}

	// update lookup repo
	if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
		SubjectID:   loginMember.ID.String(),
		Scope:       biz.ResourceScopeMember.String(),
		SubjectName: loginMember.Name,
	}); err != nil {
		dep.Logger.Error("failed to update/create resource lookup for member ", "loginmember.id", loginMember.ID, "error", err)
		return
	}
}

func handleMemberLoginByPassword(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req MemberLoginByReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for member login", "error", err)
		return
	}

	createLoginAuditLog(entry, dep, ctx, req.Email, "member login")
}

func handleMemberResetPassword(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var (
		UserName string
	)
	if lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: ptr.StringPtr(entry.UserID),
		Scope:     ptr.StringPtr(biz.ResourceScopeMember.String()),
	}); err == nil {
		UserName = lookup.SubjectName
	} else {
		member, err := dep.DifyRepo.GetAccountByID(ctx, entry.UserID)
		if err != nil {
			dep.Logger.Error("failed to get member by id ", "entry.userid", entry.UserID, "error", err)
			return
		}
		UserName = member.Name
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.MustParse(entry.UserID),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:  UserName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CHANGE_PASSWORD,
		ResourceID:    uuid.MustParse(entry.UserID),
		ResourceName:  UserName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for member reset password", "error", err)
		return
	}
}

type MemberLoginByCodeReq struct {
	Email string `json:"email"`
}

func handleMemberLoginByCode(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req MemberLoginByCodeReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for member login by code", "error", err)
		return
	}

	createLoginAuditLog(entry, dep, ctx, req.Email, "member login by code")
}

// for webapp user login
type WebAppUserLoginReq struct {
	Email string `json:"email"`
}

func handleWebAppUserLogin(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req WebAppUserLoginReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for webapp user login", "error", err)
		return
	}

	createInternalWebAppLoginAuditLog(entry, dep, ctx, req.Email, "webapp user login")
}

type WebAppUserLoginByCodeReq struct {
	Email string `json:"email"`
}

func handleWebAppUserLoginByCode(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req WebAppUserLoginByCodeReq
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for webapp user login by code", "error", err)
		return
	}

	createInternalWebAppLoginAuditLog(entry, dep, ctx, req.Email, "webapp user login by code")
}

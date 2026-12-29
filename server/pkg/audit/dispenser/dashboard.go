package dispenser

import (
	"context"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

func init() {
	registerWorkspaceRoutes()
	registerMemberRoutes()
	registerUserRoutes()
	registerSSORoutes()
	registerGroupRoutes()
	registerSCIMRoutes()
	registerAdminSecretKeyRoutes()
}

// Request structures
type CreateWorkspaceRequest struct {
	Name string `json:"name"`
}

type JoinWorkspaceRequest struct {
	Email string `json:"email"`
}

type CreateMemberRequest struct {
	Name string `json:"name"`
}

type CreateUserRequest struct {
	Name string `json:"name"`
}

type LoginRequest struct {
	Email string `json:"email"`
}

type DeleteGroupsRequest struct {
	GroupIDs []string `json:"groupIDs"`
}

type SCIMSettingsRequest struct {
	Enabled bool `json:"enabled"`
}

type CreateGroupsRequest struct {
	Groups []struct {
		Name string `json:"name"`
	} `json:"groups"`
}

type UpdateGroupsRequest struct {
	Groups []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"groups"`
}

type CreateSecretKeyRequest struct {
	Name string `json:"name"`
}

// Response structures
type WorkspaceResponse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type CreateWorkspaceResponse struct {
	Workspace WorkspaceResponse `json:"workspace"`
}

type CreateMemberResponse struct {
	ID       string `json:"id"`
	Password string `json:"password"`
}

type CreateUserResponse struct {
	ID       string `json:"id"`
	Password string `json:"password"`
}

type GroupDataResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	GroupSize int32  `json:"group_size"`
}

type CreateGroupsResponse struct {
	Groups []GroupDataResponse `json:"groups"`
}

type CreateSecretKeyResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SecretKey string `json:"secret_key"`
}

// GET response structures
type ListWorkspacesResponse struct {
	Data []WorkspaceResponse `json:"data"`
}

type GetWorkspaceResponse struct {
	Workspace WorkspaceResponse `json:"workspace"`
}

type AccountResponse struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type AccountDetailResponse struct {
	Account   AccountResponse `json:"account"`
	Status    string          `json:"status"`
	CreatedAt string          `json:"created_at"`
}

type ListMembersResponse struct {
	Data []AccountDetailResponse `json:"data"`
}

type GetMemberResponse struct {
	Account AccountDetailResponse `json:"account"`
}

type ListUsersResponse struct {
	Data []AccountDetailResponse `json:"data"`
}

type GetUserResponse struct {
	Account AccountDetailResponse `json:"account"`
}

type GetRootGroupsResponse struct {
	Groups []GroupDataResponse `json:"groups"`
}

type SecretKeyResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ListAdminSecretKeysResponse struct {
	Data []SecretKeyResponse `json:"data"`
}

// Helper Functions

// getWorkspaceContext retrieves workspace information from path parameters
func getWorkspaceContext(ctx context.Context, dep *biz.AuditHandlerToolBox, workspaceIDStr string) (uuid.UUID, string) {
	if workspaceIDStr == "" {
		return uuid.Nil, ""
	}

	workspaceUUID, err := uuid.Parse(workspaceIDStr)
	if err != nil {
		dep.Logger.Warn("failed to parse workspace id", "workspace_id", workspaceIDStr, "error", err)
		return uuid.Nil, ""
	}

	if tenant, err := dep.DifyRepo.GetTenantByID(ctx, workspaceIDStr); err == nil {
		return tenant.ID, tenant.Name
	}

	dep.Logger.Warn("failed to get workspace by id", "workspace_id", workspaceIDStr)
	return workspaceUUID, "" // Return parsed UUID and empty name
}

// getResourceName fetches a resource's name, falling back to its ID
func getResourceName(ctx context.Context, dep *biz.AuditHandlerToolBox, resourceID string, resourceType biz.ResourceType) string {
	if resourceID == "" {
		return ""
	}

	var name string
	var err error

	switch resourceType {
	case v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE:
		var tenant *biz.Tenant
		tenant, err = dep.DifyRepo.GetTenantByID(ctx, resourceID)
		if err == nil && tenant != nil {
			name = tenant.Name
		}
	case v1.AuditResourceType_RESOURCE_TYPE_MEMBER:
		var account *biz.Account
		account, err = dep.DifyRepo.GetAccountByID(ctx, resourceID)
		if err == nil && account != nil {
			name = account.Name
		}
	case v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER:
		var sysUser *biz.SysUser
		sysUser, err = dep.EnterpriseRepo.GetSysUserByID(ctx, resourceID)
		if err == nil && sysUser != nil {
			name = sysUser.Name
		}
	case v1.AuditResourceType_RESOURCE_TYPE_GROUP:
		var group *biz.MemberGroup

		group, err = dep.EnterpriseRepo.GetMemberGroupByID(ctx, resourceID)
		if err == nil && group != nil {
			name = group.Name
		}
	default:
		// TODO: by default
	}

	if err != nil {
		dep.Logger.Warn("failed to get resource name for", "resource_type", resourceType, "resource_id", resourceID, "error", err)
	}

	if name != "" {
		return name
	}

	return resourceID
}

// getResourceNameFromLookup fetches a resource's name from lookup table first, then fallback to database
func getResourceNameFromLookup(ctx context.Context, dep *biz.AuditHandlerToolBox, resourceID string, resourceType biz.ResourceType) string {
	if resourceID == "" {
		return ""
	}

	// First try to get from lookup table
	var scope string
	switch resourceType {
	case v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE:
		scope = biz.ResourceScopeWorkspace.String()
	case v1.AuditResourceType_RESOURCE_TYPE_MEMBER:
		scope = biz.ResourceScopeMember.String()
	case v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER:
		scope = biz.ResourceScopeSystemUser.String()
	case v1.AuditResourceType_RESOURCE_TYPE_GROUP:
		scope = biz.ResourceScopeGroup.String()
	case v1.AuditResourceType_RESOURCE_TYPE_API_KEY:
		scope = biz.ResourceScopeAPIKey.String()
	default:
		// Fallback to original method for unsupported types
		return getResourceName(ctx, dep, resourceID, resourceType)
	}

	lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &resourceID,
		Scope:     &scope,
	})
	if err == nil && lookup != nil && lookup.SubjectName != "" {
		return lookup.SubjectName
	}

	dep.Logger.Warn("could not find resource name for deleted resource", "resource_type", resourceType, "resource_id", resourceID)
	return ""
}

func registerWorkspaceRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/workspaces$`, handleListWorkspaces)
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/workspaces/(?P<workspace_id>[0-9a-f\-]+)$`, handleGetWorkspace)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/workspaces$`, handleCreateWorkspace)
	// apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/v1/dashboard/api/workspaces/(?P<workspace_id>[0-9a-f\-]+)$`, handleUpdateWorkspace)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/workspaces/(?P<workspace_id>[0-9a-f\-]+)$`, handleDeleteWorkspace)
	// apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/workspaces/(?P<workspace_id>[0-9a-f\-]+)/member$`, handleJoinWorkspace)
}

func registerMemberRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/members$`, handleListMembers)
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/members/(?P<member_id>[0-9a-f\-]+)$`, handleGetMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/members$`, handleCreateMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/v1/dashboard/api/members/(?P<member_id>[0-9a-f\-]+)$`, handleUpdateMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/members/(?P<member_id>[0-9a-f\-]+)$`, handleDeleteMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/members/(?P<member_id>[0-9a-f\-]+)/reset-password$`, handleResetMemberPassword)
}

func registerUserRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/users$`, handleListUsers)
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/users/(?P<user_id>[0-9a-f\-]+)$`, handleGetUser)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/users$`, handleCreateUser)
	// apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/v1/dashboard/api/users/(?P<user_id>[0-9a-f\-]+)$`, handleUpdateUser)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/users/(?P<user_id>[0-9a-f\-]+)$`, handleDeleteUser)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/users/(?P<user_id>[0-9a-f\-]+)/reset-password$`, handleResetUserPassword)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/login$`, handleUserLogin)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/reset-password$`, handleUserResetPassword)
}

func registerSSORoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/authentication$`, handleUpdateAuthSettings)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/authentication$`, handleDeleteAuthSettings)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/login-types$`, handleUpdateLoginTypes)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/v1/dashboard/api/webapp/auth/info$`, handleUpdateWebAppAuthInfo)
}

func registerGroupRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/webapp/groups$`, handleGetRootGroups)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/webapp/groups$`, handleCreateGroups)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/v1/dashboard/api/webapp/groups$`, handleUpdateGroups)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/webapp/groups$`, handleDeleteGroups)
	// apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/webapp/group/subjects$`, handleUpdateGroupSubjects)
	// apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/webapp/joined-groups$`, handleUpdateJoinedGroups)
	// apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/webapp/group/batch$`, handleUpdateMembersInGroups)
}

func registerSCIMRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/scim/token$`, handleCreateSCIMToken)
	// apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/scim/token$`, handleDeleteSCIMToken)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/v1/dashboard/api/scim/settings$`, handleUpdateSCIMSettings)
}

func registerAdminSecretKeyRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/v1/dashboard/api/admin-secret-keys$`, handleListAdminSecretKeys)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/v1/dashboard/api/admin-secret-keys$`, handleCreateAdminSecretKey)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/v1/dashboard/api/admin-secret-keys/(?P<secret_key_id>[0-9a-f\-]+)$`, handleDeleteAdminSecretKey)
}

// Workspace Handlers

func handleCreateWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var req CreateWorkspaceRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for create workspace", "error", err)
		// Use default name if request cannot be decoded
		req.Name = ""
	}

	var res CreateWorkspaceResponse
	var workspaceID uuid.UUID

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for create workspace", "error", err)
		// Fallback to request data
	} else {
		if parsedID, err := uuid.Parse(res.Workspace.ID); err == nil {
			workspaceID = parsedID
		} else {
			workspaceID = uuid.Nil
		}
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		dep.Logger.Error("failed to parse user_id ", "entry.userid", entry.UserID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   workspaceID,
		WorkspaceName: res.Workspace.Name,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    workspaceID,
		ResourceName:  res.Workspace.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table if we have valid ID and name
	if workspaceID != uuid.Nil && res.Workspace.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   workspaceID.String(),
			Scope:       biz.ResourceScopeWorkspace.String(),
			SubjectName: res.Workspace.Name,
			TenantID:    workspaceID.String(),
			TenantName:  res.Workspace.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for workspace ", "workspaceid", workspaceID, "error", err)
		}
	}
}

// TODO: remove
// func handleUpdateWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	workspaceIDStr, ok := entry.PathParams["workspace_id"]
// 	if !ok || workspaceIDStr == "" || entry.UserID == "" {
// 		return
// 	}
//
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
// 	resourceID, err := uuid.Parse(workspaceIDStr)
// 	if err != nil {
// 		return
// 	}
//
// 	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, workspaceIDStr)
// 	resourceName := getResourceName(ctx, dep, workspaceIDStr, v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE)
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
// 		WorkspaceID:   workspaceID,
// 		WorkspaceName: workspaceName,
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE,
// 		OperationType: biz.OperationTypeWorkspaceUpdate,
// 		ResourceID:    resourceID,
// 		ResourceName:  resourceName,
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
//
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log", "error", err)
// 	}
// }

func handleDeleteWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	workspaceIDStr, ok := entry.PathParams["workspace_id"]
	if !ok || workspaceIDStr == "" || entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	resourceID, err := uuid.Parse(workspaceIDStr)
	if err != nil {
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, workspaceIDStr, v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   resourceID,
		WorkspaceName: resourceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    resourceID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// TODO: remove
// func handleJoinWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	workspaceIDStr, ok := entry.PathParams["workspace_id"]
// 	if !ok || workspaceIDStr == "" || entry.UserID == "" {
// 		return
// 	}
//
// 	var req JoinWorkspaceRequest
// 	if err := entry.DecodeRequest(&req); err != nil {
// 		return
// 	}
//
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
// 	resourceID, err := uuid.Parse(workspaceIDStr)
// 	if err != nil {
// 		return
// 	}
//
// 	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, workspaceIDStr)
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
// 		WorkspaceID:   workspaceID,
// 		WorkspaceName: workspaceName,
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE,
// 		OperationType: biz.OperationTypeWorkspaceJoin,
// 		ResourceID:    resourceID,
// 		ResourceName:  workspaceName,
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
//
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log", "error", err)
// 	}
// }

// Member Handlers

func handleCreateMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}

	var req CreateMemberRequest
	if err := entry.DecodeRequest(&req); err != nil {
		return
	}

	// Try to get member info from response
	var res CreateMemberResponse
	var memberID uuid.UUID
	var memberName string

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for create member", "error", err)
		// Fallback to request data
		memberID = uuid.Nil
		memberName = req.Name
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			memberID = parsedID
		} else {
			memberID = uuid.Nil
		}
		memberName = req.Name // Member response doesn't contain name, use request name
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, "")

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    memberID,
		ResourceName:  memberName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table if we have valid ID and name
	if memberID != uuid.Nil && memberName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   memberID.String(),
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: memberName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for member ", "memberid", memberID, "error", err)
		}
	}
}

func handleUpdateMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" || entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	resourceID, err := uuid.Parse(memberIDStr)
	if err != nil {
		return
	}

	// Get old name before update for audit log
	oldResourceName := getResourceName(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    resourceID,
		ResourceName:  oldResourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table with current name after creating audit log
	if oldResourceName != "" && oldResourceName != memberIDStr {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   memberIDStr,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: oldResourceName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for member ", "memberid", memberIDStr, "error", err)
		}
	}
}

// TODO: remove
func handleDeleteMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" || entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	resourceID, err := uuid.Parse(memberIDStr)
	if err != nil {
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    resourceID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// TODO: remove
func handleResetMemberPassword(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" || entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	resourceID, err := uuid.Parse(memberIDStr)
	if err != nil {
		return
	}

	resourceName := getResourceName(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CHANGE_PASSWORD,
		ResourceID:    resourceID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// User Handlers (System-level)

func handleCreateUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}

	var req CreateUserRequest
	if err := entry.DecodeRequest(&req); err != nil {
		return
	}

	// Try to get user info from response
	var res CreateUserResponse
	var userID uuid.UUID

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for create user", "error", err)
		// Fallback to request data
		userID = uuid.Nil
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			userID = parsedID
		} else {
			userID = uuid.Nil
		}
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    userID,
		ResourceName:  req.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table if we have valid ID and name
	if userID != uuid.Nil && req.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   userID.String(),
			Scope:       biz.ResourceScopeSystemUser.String(),
			SubjectName: req.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for user ", "userid", userID, "error", err)
		}
	}
}

// remove
// func handleUpdateUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	userIDStr, ok := entry.PathParams["user_id"]
// 	if !ok || userIDStr == "" || entry.UserID == "" {
// 		return
// 	}
//
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
// 	resourceID, err := uuid.Parse(userIDStr)
// 	if err != nil {
// 		return
// 	}
//
// 	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, "")
// 	resourceName := getResourceName(ctx, dep, userIDStr, v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER)
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
// 		WorkspaceID:   workspaceID,
// 		WorkspaceName: workspaceName,
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
// 		OperationType: biz.OperationTypeMemberUpdate, // 暂时使用MemberUpdate，需要确认正确的操作类型
// 		ResourceID:    resourceID,
// 		ResourceName:  resourceName,
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
//
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log", "error", err)
// 	}
// }

func handleDeleteUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	userIDStr, ok := entry.PathParams["user_id"]
	if !ok || userIDStr == "" || entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	resourceID, err := uuid.Parse(userIDStr)
	if err != nil {
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, userIDStr, v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    resourceID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleResetUserPassword(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	userIDStr, ok := entry.PathParams["user_id"]
	if !ok || userIDStr == "" || entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	resourceID, err := uuid.Parse(userIDStr)
	if err != nil {
		return
	}

	resourceName := getResourceName(ctx, dep, userIDStr, v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CHANGE_PASSWORD,
		ResourceID:    resourceID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleUserLogin(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req LoginRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for user login", "error", err)
		return
	}

	if req.Email == "" {
		dep.Logger.Warn("email not found in login request")
		return
	}

	// Find user by email from enterprise database
	sysUser, err := dep.EnterpriseRepo.GetSysUserByEmail(ctx, req.Email)
	if err != nil {
		dep.Logger.Warn("failed to get system user by email", "req.email", req.Email, "error", err)
		return
	}

	operatorID, err := uuid.Parse(sysUser.ID)
	if err != nil {
		dep.Logger.Error("failed to parse system user id ", "sysuser.id", sysUser.ID, "error", err)
		return
	}

	resourceID, err := uuid.Parse(sysUser.ID)
	if err != nil {
		dep.Logger.Error("failed to parse system user id ", "sysuser.id", sysUser.ID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  sysUser.Name,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_LOGIN,
		ResourceID:    resourceID,
		ResourceName:  sysUser.Name,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleUserResetPassword(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	resourceName := getResourceName(ctx, dep, entry.UserID, v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_SYSTEM_USER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CHANGE_PASSWORD,
		ResourceID:    operatorID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// SSO Handlers
type UpdateAuthSettingsRequest struct {
	SsoSettings any    `json:"ssoSettings"`
	SsoType     string `json:"ssoType"`
}

func handleUpdateAuthSettings(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	var req UpdateAuthSettingsRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for update auth settings", "error", err)
		return
	}

	var resourceType biz.ResourceType
	switch req.SsoType {
	case "web":
		resourceType = v1.AuditResourceType_RESOURCE_TYPE_WEB_APP_AUTH_CONFIG
	case "dashboard":
		resourceType = v1.AuditResourceType_RESOURCE_TYPE_DASHBOARD_AUTH_CONFIG
	default:
		resourceType = v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE_AUTH_CONFIG
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  resourceType,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.Nil,
		ResourceName:  "SSO Configuration",
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleDeleteAuthSettings(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}
	ssoTypeParams, ok := entry.QueryParams["ssoType"]
	if !ok || len(ssoTypeParams) == 0 {
		dep.Logger.Warn("ssotype not found in query params")
		return
	}
	ssoType := ssoTypeParams[0]

	var resourceType biz.ResourceType
	switch ssoType {
	case "web":
		resourceType = v1.AuditResourceType_RESOURCE_TYPE_WEB_APP_AUTH_CONFIG
	case "dashboard":
		resourceType = v1.AuditResourceType_RESOURCE_TYPE_DASHBOARD_AUTH_CONFIG
	default:
		resourceType = v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE_AUTH_CONFIG
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  resourceType,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    uuid.Nil,
		ResourceName:  "SSO Configuration",
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleUpdateLoginTypes(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE_AUTH_CONFIG,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.Nil,
		ResourceName:  "Auth Methods",
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleUpdateWebAppAuthInfo(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorName:  entry.UserName,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WEB_APP_AUTH_CONFIG,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.Nil,
		ResourceName:  "SSO Configuration",
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// Group Handlers

func handleCreateGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	var req CreateGroupsRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for create groups", "error", err)
	}

	// Try to get groups info from response
	var res CreateGroupsResponse
	var createdGroups []GroupDataResponse

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for create groups", "error", err)
		// Fallback to request data - create placeholder groups
		if req.Groups != nil {
			for _, g := range req.Groups {
				createdGroups = append(createdGroups, GroupDataResponse{
					ID:   "",
					Name: g.Name,
				})
			}
		}
	} else {
		createdGroups = res.Groups
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	// Create audit log for each group
	for _, group := range createdGroups {
		var groupID uuid.UUID
		if group.ID != "" {
			if parsedID, err := uuid.Parse(group.ID); err == nil {
				groupID = parsedID
			} else {
				groupID = uuid.Nil
			}
		} else {
			groupID = uuid.Nil
		}

		auditLog := &biz.AuditLog{
			OperatorID:    operatorID,
			OperatorName:  entry.UserName,
			OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
			WorkspaceID:   uuid.Nil,
			WorkspaceName: "",
			ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
			OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
			ResourceID:    groupID,
			ResourceName:  group.Name,
			IPAddress:     entry.IPAddress,
			OperatedAt:    entry.Timestamp,
		}
		if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
			dep.Logger.Error("failed to create audit log for create group ", "group.name", group.Name, "error", err)
		}

		// Update lookup table if we have valid ID and name
		if groupID != uuid.Nil && group.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   groupID.String(),
				Scope:       biz.ResourceScopeGroup.String(),
				SubjectName: group.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for group ", "groupid", groupID, "error", err)
			}
		}
	}
}

func handleUpdateGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	var req UpdateGroupsRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for update groups", "error", err)
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		dep.Logger.Warn("failed to parse operator id", "entry.user_id", entry.UserID, "error", err)
		return
	}

	for _, group := range req.Groups {
		resourceID, err := uuid.Parse(group.ID)
		if err != nil {
			dep.Logger.Warn("failed to parse group id", "group._id", group.ID, "error", err)
			continue
		}

		oldName := getResourceName(ctx, dep, group.ID, v1.AuditResourceType_RESOURCE_TYPE_GROUP)

		auditLog := &biz.AuditLog{
			OperatorID:    operatorID,
			OperatorName:  entry.UserName,
			OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
			WorkspaceID:   uuid.Nil,
			WorkspaceName: "",
			ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
			OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
			ResourceID:    resourceID,
			ResourceName:  oldName,
			IPAddress:     entry.IPAddress,
			OperatedAt:    entry.Timestamp,
		}
		if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
			dep.Logger.Error("failed to create audit log for update groups", "error", err)
		}

		// Update lookup table with new name
		if group.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   group.ID,
				Scope:       biz.ResourceScopeGroup.String(),
				SubjectName: group.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for group ", "group.id", group.ID, "error", err)
			}
		}
	}
}

func handleDeleteGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	var req DeleteGroupsRequest
	if err := entry.DecodeRequest(&req); err != nil {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	for _, groupIDStr := range req.GroupIDs {
		resourceID, err := uuid.Parse(groupIDStr)
		if err != nil {
			continue
		}
		resourceName := getResourceNameFromLookup(ctx, dep, groupIDStr, v1.AuditResourceType_RESOURCE_TYPE_GROUP)
		auditLog := &biz.AuditLog{
			OperatorID:    operatorID,
			OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
			OperatorName:  entry.UserName,
			WorkspaceID:   uuid.Nil,
			WorkspaceName: "",
			ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
			OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
			ResourceID:    resourceID,
			ResourceName:  resourceName,
			IPAddress:     entry.IPAddress,
			OperatedAt:    entry.Timestamp,
		}
		if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
			dep.Logger.Error("failed to create audit log", "error", err)
		}
	}
}

// func handleUpdateGroupSubjects(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	var req struct {
// 		GroupID  string   `json:"group_id"`
// 		Subjects []string `json:"subjects"`
// 	}
// 	if err := entry.DecodeRequest(&req); err != nil {
// 		dep.Logger.Warn("failed to decode request for update group subjects", "error", err)
// 		return
// 	}
//
// 	if entry.UserID == "" {
// 		return
// 	}
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
// 	resourceID, err := uuid.Parse(req.GroupID)
// 	if err != nil {
// 		return
// 	}
//
// 	groupName := getResourceName(ctx, dep, req.GroupID, v1.AuditResourceType_RESOURCE_TYPE_GROUP)
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
// 		OperatorName:  entry.UserName,
// 		WorkspaceID:   uuid.Nil,
// 		WorkspaceName: "",
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
// 		OperationType: biz.OperationTypeGroupUpdate,
// 		ResourceID:    resourceID,
// 		ResourceName:  groupName,
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log for update group subjects", "error", err)
// 	}
// }

// func handleUpdateJoinedGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	var req struct {
// 		AccountID string   `json:"account_id"`
// 		GroupIDs  []string `json:"group_ids"`
// 	}
// 	if err := entry.DecodeRequest(&req); err != nil {
// 		dep.Logger.Warn("failed to decode request for update joined groups", "error", err)
// 		return
// 	}
//
// 	if entry.UserID == "" {
// 		return
// 	}
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
// 	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, "")
// 	accountName := getResourceName(ctx, dep, req.AccountID, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
// 		OperatorName:  entry.UserName,
// 		WorkspaceID:   workspaceID,
// 		WorkspaceName: workspaceName,
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
// 		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
// 		ResourceID:    uuid.MustParse(req.AccountID),
// 		ResourceName:  accountName,
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log for update joined groups", "error", err)
// 	}
// }

// func handleUpdateMembersInGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	var req struct {
// 		GroupID    string   `json:"group_id"`
// 		AccountIDs []string `json:"account_ids"`
// 	}
// 	if err := entry.DecodeRequest(&req); err != nil {
// 		dep.Logger.Warn("failed to decode request for update members in groups", "error", err)
// 		return
// 	}
//
// 	if entry.UserID == "" {
// 		return
// 	}
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
// 	groupName := getResourceName(ctx, dep, req.GroupID, v1.AuditResourceType_RESOURCE_TYPE_GROUP)
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
// 		OperatorName:  entry.UserName,
// 		WorkspaceID:   uuid.Nil,
// 		WorkspaceName: "",
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
// 		OperationType: biz.OperationTypeGroupUpdate,
// 		ResourceID:    uuid.MustParse(req.GroupID),
// 		ResourceName:  groupName,
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log for update members in groups", "error", err)
// 	}
// }

// SCIM Handlers

func handleCreateSCIMToken(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		OperatorName:  entry.UserName,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER_GROUP_SYNC,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    uuid.Nil,
		ResourceName:  "Generate Token",
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// TODO: remove
// func handleDeleteSCIMToken(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
// 	if entry.UserID == "" {
// 		return
// 	}
// 	operatorID, err := uuid.Parse(entry.UserID)
// 	if err != nil {
// 		return
// 	}
//
// 	auditLog := &biz.AuditLog{
// 		OperatorID:    operatorID,
// 		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
// 		OperatorName:  entry.UserName,
// 		WorkspaceID:   uuid.Nil,
// 		WorkspaceName: "",
// 		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER_GROUP_SYNC,
// 		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
// 		ResourceID:    uuid.Nil,
// 		ResourceName:  "SCIM Token",
// 		IPAddress:     entry.IPAddress,
// 		OperatedAt:    entry.Timestamp,
// 	}
// 	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
// 		dep.Logger.Error("failed to create audit log", "error", err)
// 	}
// }

func handleUpdateSCIMSettings(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		return
	}
	var req SCIMSettingsRequest
	if err := entry.DecodeRequest(&req); err != nil {
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorName:  entry.UserName,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER_GROUP_SYNC,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.Nil,
		ResourceName:  "Sync Toggle",
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}
	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// Admin Secret Key Handlers

func handleCreateAdminSecretKey(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	var req CreateSecretKeyRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for create admin secret key", "error", err)
		req.Name = "API Key"
	}

	// Try to get secret key info from response
	var res CreateSecretKeyResponse
	var secretKeyID uuid.UUID
	var secretKeyName string

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for create admin secret key", "error", err)
		// Fallback to request data
		secretKeyID = uuid.Nil
		secretKeyName = req.Name
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			secretKeyID = parsedID
		} else {
			secretKeyID = uuid.Nil
		}
		secretKeyName = res.Name
		if secretKeyName == "" {
			secretKeyName = req.Name
		}
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		dep.Logger.Error("failed to parse user_id ", "entry.userid", entry.UserID, "error", err)
		return
	}

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorName:  entry.UserName,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_API_KEY,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    secretKeyID,
		ResourceName:  secretKeyName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table if we have valid ID and name
	if secretKeyID != uuid.Nil && secretKeyName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   secretKeyID.String(),
			Scope:       biz.ResourceScopeAPIKey.String(),
			SubjectName: secretKeyName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for secret key ", "secretkeyid", secretKeyID, "error", err)
		}
	}
}

func handleDeleteAdminSecretKey(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	secretKeyIDStr, ok := entry.PathParams["secret_key_id"]
	if !ok || secretKeyIDStr == "" {
		dep.Logger.Error("secret_key_id not found in path params")
		return
	}

	if entry.UserID == "" {
		dep.Logger.Error("user_id not found in log entry")
		return
	}

	operatorID, err := uuid.Parse(entry.UserID)
	if err != nil {
		dep.Logger.Error("failed to parse user_id ", "entry.userid", entry.UserID, "error", err)
		return
	}

	resourceID, err := uuid.Parse(secretKeyIDStr)
	if err != nil {
		dep.Logger.Error("failed to parse secret_key_id ", "secretkeyid", secretKeyIDStr, "error", err)
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, secretKeyIDStr, v1.AuditResourceType_RESOURCE_TYPE_API_KEY)

	auditLog := &biz.AuditLog{
		OperatorID:    operatorID,
		OperatorName:  entry.UserName,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_API_KEY,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    resourceID,
		ResourceName:  resourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// GET handlers for lookup population

func handleListWorkspaces(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res ListWorkspacesResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for list workspaces", "error", err)
		return
	}

	// Store workspace ID and name mappings in lookup table
	for _, workspace := range res.Data {
		if workspace.ID != "" && workspace.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   workspace.ID,
				Scope:       biz.ResourceScopeWorkspace.String(),
				SubjectName: workspace.Name,
				TenantID:    workspace.ID,
				TenantName:  workspace.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for workspace ", "workspace.id", workspace.ID, "error", err)
			}
		}
	}
}

func handleGetWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res GetWorkspaceResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for get workspace", "error", err)
		return
	}

	// Store workspace ID and name mapping in lookup table
	if res.Workspace.ID != "" && res.Workspace.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.Workspace.ID,
			Scope:       biz.ResourceScopeWorkspace.String(),
			SubjectName: res.Workspace.Name,
			TenantID:    res.Workspace.ID,
			TenantName:  res.Workspace.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for workspace ", "res.workspace.id", res.Workspace.ID, "error", err)
		}
	}
}

func handleListMembers(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res ListMembersResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for list members", "error", err)
		return
	}

	// Store member ID and name mappings in lookup table
	for _, member := range res.Data {
		if member.Account.ID != "" && member.Account.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   member.Account.ID,
				Scope:       biz.ResourceScopeMember.String(),
				SubjectName: member.Account.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for member ", "member.account.id", member.Account.ID, "error", err)
			}
		}
	}
}

func handleGetMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res GetMemberResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for get member", "error", err)
		return
	}

	// Store member ID and name mapping in lookup table
	if res.Account.Account.ID != "" && res.Account.Account.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.Account.Account.ID,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: res.Account.Account.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for member ", "res.account.account.id", res.Account.Account.ID, "error", err)
		}
	}
}

func handleListUsers(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res ListUsersResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for list users", "error", err)
		return
	}

	// Store user ID and name mappings in lookup table
	for _, user := range res.Data {
		if user.Account.ID != "" && user.Account.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   user.Account.ID,
				Scope:       biz.ResourceScopeSystemUser.String(),
				SubjectName: user.Account.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for user ", "user.account.id", user.Account.ID, "error", err)
			}
		}
	}
}

func handleGetUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res GetUserResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for get user", "error", err)
		return
	}

	// Store user ID and name mapping in lookup table
	if res.Account.Account.ID != "" && res.Account.Account.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.Account.Account.ID,
			Scope:       biz.ResourceScopeSystemUser.String(),
			SubjectName: res.Account.Account.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for user ", "res.account.account.id", res.Account.Account.ID, "error", err)
		}
	}
}

func handleGetRootGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res GetRootGroupsResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for get root groups", "error", err)
		return
	}

	// Store group ID and name mappings in lookup table
	for _, group := range res.Groups {
		if group.ID != "" && group.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   group.ID,
				Scope:       biz.ResourceScopeGroup.String(),
				SubjectName: group.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for group ", "group.id", group.ID, "error", err)
			}
		}
	}
}

func handleListAdminSecretKeys(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res ListAdminSecretKeysResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for list admin secret keys", "error", err)
		return
	}

	// Store secret key ID and name mappings in lookup table
	for _, secretKey := range res.Data {
		if secretKey.ID != "" && secretKey.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   secretKey.ID,
				Scope:       biz.ResourceScopeAPIKey.String(),
				SubjectName: secretKey.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for secret key ", "secretkey.id", secretKey.ID, "error", err)
			}
		}
	}
}

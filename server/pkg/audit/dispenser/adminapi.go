package dispenser

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

func init() {
	registerAdminWorkspaceRoutes()
	registerAdminMemberRoutes()
	registerAdminGroupRoutes()
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-fA-F\-]+)/members$`, handleAdminAssignCustomWorkspaceRole)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-fA-F\-]+)/members/(?P<member_id>[0-9a-fA-F\-]+)$`, handleAdminAssignCustomWorkspaceRole)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/model-credential-jobs$`, handleAdminSubmitCredentialJob(v1.AuditResourceType_RESOURCE_TYPE_MODEL_CREDENTIAL_JOB))
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/tool-credential-jobs$`, handleAdminSubmitCredentialJob(v1.AuditResourceType_RESOURCE_TYPE_TOOL_CREDENTIAL_JOB))
	// registerAdminGroupMemberRoutes()
}

type AdminCreateWorkspaceRequest struct {
	Name string `json:"name"`
}

type AdminCreateMemberRequest struct {
	Name              string `json:"name"`
	Email             string `json:"email"`
	Password          string `json:"password"`
	InterfaceLanguage string `json:"interface_language"`
	Timezone          string `json:"timezone"`
}

type AdminUpdateMemberRequest struct {
	Name              string `json:"name"`
	Email             string `json:"email"`
	Status            string `json:"status"`
	Password          string `json:"password"`
	InterfaceLanguage string `json:"interface_language"`
	Timezone          string `json:"timezone"`
}

type AdminCreateGroupRequest struct {
	Name string `json:"name"`
}

type AdminUpdateGroupRequest struct {
	Name string `json:"name"`
}

type AdminAddWorkspaceMemberRequest struct {
	MemberID      string `json:"member_id"`
	WorkspaceRole string `json:"workspace_role"`
}

type AdminUpdateWorkspaceMemberRequest struct {
	WorkspaceRole string `json:"workspace_role"`
}

type AdminAddGroupMemberRequest struct {
	MemberID string `json:"member_id"`
}

// Response structures for Admin API
type AdminWorkspaceResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type AdminMemberResponse struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	Email             string `json:"email"`
	Status            string `json:"status"`
	InterfaceLanguage string `json:"interface_language"`
	Timezone          string `json:"timezone"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type AdminGroupResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// GET response structures for Admin API
type AdminListWorkspacesResponse struct {
	Data []AdminWorkspaceResponse `json:"data"`
}

type AdminListMembersResponse struct {
	Data []AdminMemberResponse `json:"data"`
}

type AdminListGroupsResponse struct {
	Data []AdminGroupResponse `json:"data"`
}

// Route registration functions
func registerAdminWorkspaceRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/admin-api/v1/workspaces$`, handleAdminListWorkspaces)
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-f\-]+)$`, handleAdminGetWorkspace)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/workspaces$`, handleAdminCreateWorkspace)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-f\-]+)$`, handleAdminDeleteWorkspace)
}

func registerAdminMemberRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/admin-api/v1/members$`, handleAdminListMembers)
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/admin-api/v1/members/(?P<member_id>[0-9a-f\-]+)$`, handleAdminGetMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/members$`, handleAdminCreateMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/admin-api/v1/members/(?P<member_id>[0-9a-f\-]+)$`, handleAdminUpdateMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/admin-api/v1/members/(?P<member_id>[0-9a-f\-]+)$`, handleAdminDeleteMember)
}

func registerAdminGroupRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/admin-api/v1/groups$`, handleAdminListGroups)
	apiRouter.Register(httpUtils.HTTP_METHOD_GET, `^/admin-api/v1/groups/(?P<group_id>[0-9a-f\-]+)$`, handleAdminGetGroup)
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/groups$`, handleAdminCreateGroup)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/admin-api/v1/groups/(?P<group_id>[0-9a-f\-]+)$`, handleAdminUpdateGroup)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/admin-api/v1/groups/(?P<group_id>[0-9a-f\-]+)$`, handleAdminDeleteGroup)
}

/*** Not required for the current phase.
func registerAdminWorkspaceMemberRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-f\-]+)/members$`, handleAdminAddWorkspaceMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_PUT, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-f\-]+)/members/(?P<member_id>[0-9a-f\-]+)$`, handleAdminUpdateWorkspaceMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/admin-api/v1/workspaces/(?P<workspace_id>[0-9a-f\-]+)/members/(?P<member_id>[0-9a-f\-]+)$`, handleAdminDeleteWorkspaceMember)
}

func registerAdminGroupMemberRoutes() {
	apiRouter.Register(httpUtils.HTTP_METHOD_POST, `^/admin-api/v1/groups/(?P<group_id>[0-9a-f\-]+)/members$`, handleAdminAddGroupMember)
	apiRouter.Register(httpUtils.HTTP_METHOD_DELETE, `^/admin-api/v1/groups/(?P<group_id>[0-9a-f\-]+)/members/(?P<member_id>[0-9a-f\-]+)$`, handleAdminDeleteGroupMember)
}

*/

// Workspace handlers
func handleAdminCreateWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req AdminCreateWorkspaceRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin create workspace", "error", err)
		req.Name = ""
	}

	var res AdminWorkspaceResponse
	var workspaceID uuid.UUID
	var workspaceName string

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin create workspace", "error", err)
		// Fallback to request data
		workspaceID = uuid.Nil
		workspaceName = req.Name
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			workspaceID = parsedID
		} else {
			workspaceID = uuid.Nil
		}
		workspaceName = res.Name
		if workspaceName == "" {
			workspaceName = req.Name
		}
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    workspaceID,
		ResourceName:  workspaceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table if we have valid ID and name
	if workspaceID != uuid.Nil && workspaceName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   workspaceID.String(),
			Scope:       biz.ResourceScopeWorkspace.String(),
			SubjectName: workspaceName,
			TenantID:    workspaceID.String(),
			TenantName:  workspaceName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for workspace", "workspace_id", workspaceID, "error", err)
		}
	}
}

func handleAdminDeleteWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	workspaceIDStr, ok := entry.PathParams["workspace_id"]
	if !ok || workspaceIDStr == "" {
		dep.Logger.Error("workspace_id not found in path params")
		return
	}

	resourceID, err := uuid.Parse(workspaceIDStr)
	if err != nil {
		dep.Logger.Error("failed to parse workspace_id", "workspace_id", workspaceIDStr, "error", err)
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, workspaceIDStr, v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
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

// Member handlers
func handleAdminCreateMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req AdminCreateMemberRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin create member", "error", err)
		return
	}

	// Try to get member info from response
	var res AdminMemberResponse
	var memberID uuid.UUID
	var memberName string

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin create member", "error", err)
		// Fallback to request data
		memberID = uuid.Nil
		memberName = req.Name
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			memberID = parsedID
		} else {
			memberID = uuid.Nil
		}
		memberName = res.Name
		if memberName == "" {
			memberName = req.Name
		}
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorName:  GetSecretKey(entry),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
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
			dep.Logger.Error("failed to update/create resource lookup for member", "member_id", memberID, "error", err)
		}
	}
}

func handleAdminUpdateMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" {
		dep.Logger.Error("member_id not found in path params")
		return
	}

	var req AdminUpdateMemberRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin update member", "error", err)
		return
	}

	resourceID, err := uuid.Parse(memberIDStr)
	if err != nil {
		dep.Logger.Error("failed to parse member_id", "member_id", memberIDStr, "error", err)
		return
	}

	oldResourceName := getResourceNameFromLookup(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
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

	// Update lookup table with new name after creating audit log
	if req.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   memberIDStr,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: req.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for member", "member_id", memberIDStr, "error", err)
		}
	}
}

func handleAdminDeleteMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" {
		dep.Logger.Error("member_id not found in path params")
		return
	}

	resourceID, err := uuid.Parse(memberIDStr)
	if err != nil {
		dep.Logger.Error("failed to parse member_id", "member_id", memberIDStr, "error", err)
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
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

// Group handlers
func handleAdminCreateGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req AdminCreateGroupRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin create group", "error", err)
		return
	}

	// Try to get group info from response
	var res AdminGroupResponse
	var groupID uuid.UUID
	var groupName string

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin create group", "error", err)
		// Fallback to request data
		groupID = uuid.Nil
		groupName = req.Name
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			groupID = parsedID
		} else {
			groupID = uuid.Nil
		}
		groupName = res.Name
		if groupName == "" {
			groupName = req.Name
		}
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorName:  GetSecretKey(entry),
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    groupID,
		ResourceName:  groupName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table if we have valid ID and name
	if groupID != uuid.Nil && groupName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   groupID.String(),
			Scope:       biz.ResourceScopeGroup.String(),
			SubjectName: groupName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for group", "group_id", groupID, "error", err)
		}
	}
}

func handleAdminUpdateGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	groupIDStr, ok := entry.PathParams["group_id"]
	if !ok || groupIDStr == "" {
		dep.Logger.Error("group_id not found in path params")
		return
	}

	var req AdminUpdateGroupRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin update group", "error", err)
		return
	}

	resourceID, err := uuid.Parse(groupIDStr)
	if err != nil {
		dep.Logger.Error("failed to parse group_id", "group_id", groupIDStr, "error", err)
		return
	}

	// Get old name before update for audit log from lookup table
	oldResourceName := getResourceNameFromLookup(ctx, dep, groupIDStr, v1.AuditResourceType_RESOURCE_TYPE_GROUP)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    resourceID,
		ResourceName:  oldResourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}

	// Update lookup table with new name after creating audit log
	if req.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   groupIDStr,
			Scope:       biz.ResourceScopeGroup.String(),
			SubjectName: req.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for group", "group_id", groupIDStr, "error", err)
		}
	}
}

func handleAdminDeleteGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	groupIDStr, ok := entry.PathParams["group_id"]
	if !ok || groupIDStr == "" {
		dep.Logger.Error("group_id not found in path params")
		return
	}

	resourceID, err := uuid.Parse(groupIDStr)
	if err != nil {
		dep.Logger.Error("failed to parse group_id", "group_id", groupIDStr, "error", err)
		return
	}

	resourceName := getResourceNameFromLookup(ctx, dep, groupIDStr, v1.AuditResourceType_RESOURCE_TYPE_GROUP)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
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

// GET handlers for Admin API lookup population

func handleAdminListWorkspaces(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AdminListWorkspacesResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin list workspaces", "error", err)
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
				dep.Logger.Error("failed to update/create resource lookup for workspace", "workspace_id", workspace.ID, "error", err)
			}
		}
	}
}

func handleAdminGetWorkspace(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AdminWorkspaceResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin get workspace", "error", err)
		return
	}

	// Store workspace ID and name mapping in lookup table
	if res.ID != "" && res.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.ID,
			Scope:       biz.ResourceScopeWorkspace.String(),
			SubjectName: res.Name,
			TenantID:    res.ID,
			TenantName:  res.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for workspace", "workspace_id", res.ID, "error", err)
		}
	}
}

func handleAdminListMembers(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AdminListMembersResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin list members", "error", err)
		return
	}

	// Store member ID and name mappings in lookup table
	for _, member := range res.Data {
		if member.ID != "" && member.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   member.ID,
				Scope:       biz.ResourceScopeMember.String(),
				SubjectName: member.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for member", "member_id", member.ID, "error", err)
			}
		}
	}
}

func handleAdminGetMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AdminMemberResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin get member", "error", err)
		return
	}

	// Store member ID and name mapping in lookup table
	if res.ID != "" && res.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.ID,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: res.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for member", "member_id", res.ID, "error", err)
		}
	}
}

func handleAdminListGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AdminListGroupsResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin list groups", "error", err)
		return
	}

	// Store group ID and name mappings in lookup table
	for _, group := range res.Data {
		if group.ID != "" && group.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   group.ID,
				Scope:       biz.ResourceScopeGroup.String(),
				SubjectName: group.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for group", "group_id", group.ID, "error", err)
			}
		}
	}
}

func handleAdminGetGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res AdminGroupResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for admin get group", "error", err)
		return
	}

	// Store group ID and name mapping in lookup table
	if res.ID != "" && res.Name != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.ID,
			Scope:       biz.ResourceScopeGroup.String(),
			SubjectName: res.Name,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for group", "group_id", res.ID, "error", err)
		}
	}
}

/*** Not required for the current phase.
// Workspace Member handlers
func handleAdminAddWorkspaceMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	workspaceIDStr, ok := entry.PathParams["workspace_id"]
	if !ok || workspaceIDStr == "" {
		dep.Logger.Error("workspace_id not found in path params")
		return
	}

	var req AdminAddWorkspaceMemberRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin add workspace member", "error", err)
		return
	}

	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, workspaceIDStr)
	memberName := getResourceNameFromLookup(ctx, dep, req.MemberID, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    uuid.MustParse(req.MemberID),
		ResourceName:  memberName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleAdminUpdateWorkspaceMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	workspaceIDStr, ok := entry.PathParams["workspace_id"]
	if !ok || workspaceIDStr == "" {
		dep.Logger.Error("workspace_id not found in path params")
		return
	}

	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" {
		dep.Logger.Error("member_id not found in path params")
		return
	}

	var req AdminUpdateWorkspaceMemberRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin update workspace member", "error", err)
		return
	}

	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, workspaceIDStr)
	memberName := getResourceNameFromLookup(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.MustParse(memberIDStr),
		ResourceName:  memberName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleAdminDeleteWorkspaceMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	workspaceIDStr, ok := entry.PathParams["workspace_id"]
	if !ok || workspaceIDStr == "" {
		dep.Logger.Error("workspace_id not found in path params")
		return
	}

	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" {
		dep.Logger.Error("member_id not found in path params")
		return
	}

	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, workspaceIDStr)
	memberName := getResourceNameFromLookup(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    uuid.MustParse(memberIDStr),
		ResourceName:  memberName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

// Group Member handlers
func handleAdminAddGroupMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	groupIDStr, ok := entry.PathParams["group_id"]
	if !ok || groupIDStr == "" {
		dep.Logger.Error("group_id not found in path params")
		return
	}

	var req AdminAddGroupMemberRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Warn("failed to decode request for admin add group member", "error", err)
		return
	}

	groupName := getResourceNameFromLookup(ctx, dep, groupIDStr, v1.AuditResourceType_RESOURCE_TYPE_GROUP)
	memberName := getResourceNameFromLookup(ctx, dep, req.MemberID, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:         uuid.Nil,
		OperatorType:       v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:       GetSecretKey(entry),
		WorkspaceID:        uuid.Nil,
		WorkspaceName:      "",
		ResourceType:       v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType:      v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:         uuid.MustParse(req.MemberID),
		ResourceName:       memberName,
		ParentResourceID:   uuid.MustParse(groupIDStr),
		ParentResourceName: groupName,
		IPAddress:          entry.IPAddress,
		OperatedAt:         entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}

func handleAdminDeleteGroupMember(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	groupIDStr, ok := entry.PathParams["group_id"]
	if !ok || groupIDStr == "" {
		dep.Logger.Error("group_id not found in path params")
		return
	}

	memberIDStr, ok := entry.PathParams["member_id"]
	if !ok || memberIDStr == "" {
		dep.Logger.Error("member_id not found in path params")
		return
	}

	groupName := getResourceNameFromLookup(ctx, dep, groupIDStr, v1.AuditResourceType_RESOURCE_TYPE_GROUP)
	memberName := getResourceNameFromLookup(ctx, dep, memberIDStr, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	auditLog := &biz.AuditLog{
		OperatorID:         uuid.Nil,
		OperatorType:       v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:       GetSecretKey(entry),
		WorkspaceID:        uuid.Nil,
		WorkspaceName:      "",
		ResourceType:       v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType:      v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:         uuid.MustParse(memberIDStr),
		ResourceName:       memberName,
		ParentResourceID:   uuid.MustParse(groupIDStr),
		ParentResourceName: groupName,
		IPAddress:          entry.IPAddress,
		OperatedAt:         entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log", "error", err)
	}
}
*/

func handleAdminAssignCustomWorkspaceRole(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var response struct {
		MemberID string `json:"member_id"`
		RoleID   string `json:"rbac_role_id"`
		RoleName string `json:"rbac_role_name"`
	}
	if entry.ResponseCode != http.StatusOK || entry.DecodeResponse(&response) != nil || response.RoleID == "" {
		return
	}
	memberID, err := uuid.Parse(response.MemberID)
	if err != nil {
		return
	}
	operation := v1.AuditOperationType_OPERATION_TYPE_CREATE
	if entry.Method == httpUtils.HTTP_METHOD_PUT {
		operation = v1.AuditOperationType_OPERATION_TYPE_UPDATE
	}
	workspaceID, workspaceName := getWorkspaceContext(ctx, dep, entry.PathParams["workspace_id"])
	_, err = dep.AuditLogRepo.Create(ctx, &biz.AuditLog{
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   workspaceID,
		WorkspaceName: workspaceName,
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: operation,
		ResourceID:    memberID,
		ResourceName:  getResourceNameFromLookup(ctx, dep, response.MemberID, v1.AuditResourceType_RESOURCE_TYPE_MEMBER),
		Extras:        map[string]any{"rbac_role_id": response.RoleID, "rbac_role_name": response.RoleName},
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	})
	if err != nil {
		dep.Logger.ErrorContext(ctx, "failed to audit custom workspace role assignment")
	}
}

func handleAdminSubmitCredentialJob(resourceType v1.AuditResourceType) biz.AuditHandler {
	return func(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
		var response struct {
			JobID string `json:"job_id"`
		}
		if entry.ResponseCode != http.StatusAccepted || entry.DecodeResponse(&response) != nil {
			return
		}
		id, err := uuid.Parse(response.JobID)
		if err != nil {
			return
		}
		log := &biz.AuditLog{
			OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_API_KEY,
			OperatorName:  GetSecretKey(entry),
			ResourceType:  resourceType,
			OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
			ResourceID:    id,
			ResourceName:  id.String(),
			IPAddress:     entry.IPAddress,
			OperatedAt:    entry.Timestamp,
		}
		contexts, err := dep.EnterpriseRepo.GetModelCredentialJobAuditContexts(ctx, []uuid.UUID{id})
		if err != nil {
			dep.Logger.WarnContext(ctx, "failed to read credential job audit context", "job_id", id)
		} else if summary := contexts[id]; summary != nil {
			summary.Apply(log)
			if log.WorkspaceID != uuid.Nil {
				log.WorkspaceName = getResourceNameFromLookup(ctx, dep, log.WorkspaceID.String(), v1.AuditResourceType_RESOURCE_TYPE_WORKSPACE)
			}
		}
		if _, err := dep.AuditLogRepo.Create(ctx, log); err != nil {
			dep.Logger.ErrorContext(ctx, "failed to audit credential job submission")
		}
	}
}

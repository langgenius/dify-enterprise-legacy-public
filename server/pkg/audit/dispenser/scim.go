package dispenser

import (
	"context"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtil "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

func init() {
	// User operations - based on the provided SCIM API endpoints
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/scim/v2/Users$`, handleSCIMListUsers)
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/scim/v2/Users/(?P<user_id>[^/]+)$`, handleSCIMGetUser)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/scim/v2/Users$`, handleSCIMCreateUser)
	apiRouter.Register(httpUtil.HTTP_METHOD_PUT, `^/scim/v2/Users/(?P<user_id>[^/]+)$`, handleSCIMUpdateUser)
	apiRouter.Register(httpUtil.HTTP_METHOD_PATCH, `^/scim/v2/Users/(?P<user_id>[^/]+)$`, handleSCIMUpdateUser)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/scim/v2/Users/(?P<user_id>[^/]+)$`, handleSCIMDeleteUser)

	// Group operations - SCIM v2 Group API endpoints
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/scim/v2/Groups$`, handleSCIMListGroups)
	apiRouter.Register(httpUtil.HTTP_METHOD_GET, `^/scim/v2/Groups/(?P<group_id>[^/]+)$`, handleSCIMGetGroup)
	apiRouter.Register(httpUtil.HTTP_METHOD_POST, `^/scim/v2/Groups$`, handleSCIMCreateGroup)
	apiRouter.Register(httpUtil.HTTP_METHOD_PUT, `^/scim/v2/Groups/(?P<group_id>[^/]+)$`, handleSCIMUpdateGroup)
	apiRouter.Register(httpUtil.HTTP_METHOD_PATCH, `^/scim/v2/Groups/(?P<group_id>[^/]+)$`, handleSCIMUpdateGroup)
	apiRouter.Register(httpUtil.HTTP_METHOD_DELETE, `^/scim/v2/Groups/(?P<group_id>[^/]+)$`, handleSCIMDeleteGroup)
}

// SCIM User request structures based on provided examples
type SCIMUserCreateRequest struct {
	UserName    string   `json:"userName"`
	DisplayName string   `json:"displayName"`
	Active      bool     `json:"active"`
	Schemas     []string `json:"schemas"`
}

type SCIMPatchOperation struct {
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type SCIMPatchRequest struct {
	Operations []SCIMPatchOperation `json:"Operations"`
	Schemas    []string             `json:"schemas"`
}

// SCIM Group structures
type SCIMGroupCreateRequest struct {
	DisplayName string   `json:"displayName"`
	Schemas     []string `json:"schemas"`
	Members     []struct {
		Value string `json:"value"`
	} `json:"members,omitempty"`
}

// Response structures for SCIM API
type SCIMUserCreateResponse struct {
	ID       string `json:"id"`
	UserName string `json:"userName"`
	Active   bool   `json:"active"`
}

type SCIMGroupCreateResponse struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// SCIM GET response structures
type SCIMUser struct {
	ID          string `json:"id"`
	UserName    string `json:"userName"`
	DisplayName string `json:"displayName"`
	Active      bool   `json:"active"`
}

type SCIMListUsersResponse struct {
	Resources    []SCIMUser `json:"Resources"`
	TotalResults int        `json:"totalResults"`
}

type SCIMGroup struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

type SCIMListGroupsResponse struct {
	Resources    []SCIMGroup `json:"Resources"`
	TotalResults int         `json:"totalResults"`
}

// GetSecretKey returns the masked Bearer token of an API key request
func GetSecretKey(entry *biz.LogEntry) string {
	return entry.MaskedUserName()
}

func handleSCIMCreateUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req SCIMUserCreateRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for scim user creation", "error", err)
		return
	}

	// Try to get user info from response
	var res SCIMUserCreateResponse
	var userID uuid.UUID

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for scim create user", "error", err)
		userID = uuid.Nil
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			userID = parsedID
		} else {
			userID = uuid.Nil
		}
	}

	// Create audit log for user creation
	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SCIM2,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_CREATE,
		ResourceID:    userID,
		ResourceName:  req.DisplayName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for scim user creation", "error", err)
		return
	}

	// Update lookup table if we have valid ID and name
	if userID != uuid.Nil && req.DisplayName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   userID.String(),
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: req.DisplayName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for scim user ", "userid", userID, "error", err)
		}
	}

	dep.Logger.Info("successfully logged scim user creation", "display_name", req.DisplayName)
}

func handleSCIMUpdateUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	userID := entry.PathParams["user_id"]
	if userID == "" {
		dep.Logger.Error("User ID is missing from path parameters for SCIM user update")
		return
	}

	// Get old name from lookup table first for audit log
	oldResourceName := getResourceNameFromLookup(ctx, dep, userID, v1.AuditResourceType_RESOURCE_TYPE_MEMBER)

	// Create audit log for user update using old name
	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SCIM2,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.MustParse(userID),
		ResourceName:  oldResourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for scim user update", "error", err)
		return
	}

	// Try to get updated user info from response to update lookup table
	var res SCIMUser
	if err := entry.DecodeResponse(&res); err == nil && res.DisplayName != "" {
		// Update lookup table with new name after creating audit log
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   userID,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: res.DisplayName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for scim user ", "userid", userID, "error", err)
		}
	} else {
		// Fallback: try to get current user info from database
		if account, err := dep.DifyRepo.GetAccountByID(ctx, userID); err == nil && account.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   userID,
				Scope:       biz.ResourceScopeMember.String(),
				SubjectName: account.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for scim user ", "userid", userID, "error", err)
			}
		}
	}

	dep.Logger.Info("successfully logged scim user update", "resource_name", oldResourceName, "user_id", userID)
}

func handleSCIMDeleteUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	userID := entry.PathParams["user_id"]
	if userID == "" {
		dep.Logger.Error("User ID is missing from path parameters for SCIM user deletion")
		return
	}

	// Try to get user name from lookup table first
	var userName string
	if lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &userID,
		Scope:     &[]string{biz.ResourceScopeMember.String()}[0],
	}); err == nil && lookup != nil && lookup.SubjectName != "" {
		userName = lookup.SubjectName
	} else {
		// For delete operations, if we can't find the name in lookup table,
		// set it to empty since the resource is already deleted
		userName = ""
		dep.Logger.Warn("could not find user name for deleted user in lookup table", "user_id", userID)
	}

	// Create audit log for user deletion
	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SCIM2,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_MEMBER,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    uuid.MustParse(userID),
		ResourceName:  userName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for scim user deletion", "error", err)
		return
	}

	dep.Logger.Info("successfully logged scim user deletion", "user_name", userName, "user_id", userID)
}

func handleSCIMCreateGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var req SCIMGroupCreateRequest
	if err := entry.DecodeRequest(&req); err != nil {
		dep.Logger.Error("failed to decode request for scim group creation", "error", err)
		return
	}

	// Try to get group info from response
	var res SCIMGroupCreateResponse
	var groupID uuid.UUID
	var groupName string

	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for scim create group", "error", err)
		// Fallback to request data
		groupID = uuid.Nil
		groupName = req.DisplayName
	} else {
		if parsedID, err := uuid.Parse(res.ID); err == nil {
			groupID = parsedID
		} else {
			groupID = uuid.Nil
		}
		groupName = res.DisplayName
		if groupName == "" {
			groupName = req.DisplayName
		}
	}

	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil, // SCIM operations don't have a specific user operator
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SCIM2,
		OperatorName:  GetSecretKey(entry),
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
		dep.Logger.Error("failed to create audit log for scim group creation", "error", err)
		return
	}

	// Update lookup table if we have valid ID and name
	if groupID != uuid.Nil && groupName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   groupID.String(),
			Scope:       biz.ResourceScopeGroup.String(),
			SubjectName: groupName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for scim group ", "groupid", groupID, "error", err)
		}
	}

	dep.Logger.Info("successfully logged scim group creation", "group_name", groupName)
}

func handleSCIMUpdateGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	groupID := entry.PathParams["group_id"]
	if groupID == "" {
		dep.Logger.Error("Group ID is missing from path parameters for SCIM group update")
		return
	}

	// Get old name from lookup table first for audit log
	oldResourceName := getResourceNameFromLookup(ctx, dep, groupID, v1.AuditResourceType_RESOURCE_TYPE_GROUP)

	// Create audit log for group update using old name
	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SCIM2,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_UPDATE,
		ResourceID:    uuid.MustParse(groupID),
		ResourceName:  oldResourceName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for scim group update", "error", err)
		return
	}

	// Try to get updated group info from response to update lookup table
	var res SCIMGroup
	if err := entry.DecodeResponse(&res); err == nil && res.DisplayName != "" {
		// Update lookup table with new name after creating audit log
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   groupID,
			Scope:       biz.ResourceScopeGroup.String(),
			SubjectName: res.DisplayName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for scim group ", "groupid", groupID, "error", err)
		}
	} else {
		// Fallback: try to get current group info from database
		if group, err := dep.EnterpriseRepo.GetMemberGroupByID(ctx, groupID); err == nil && group.Name != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   groupID,
				Scope:       biz.ResourceScopeGroup.String(),
				SubjectName: group.Name,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for scim group ", "groupid", groupID, "error", err)
			}
		}
	}

	dep.Logger.Info("successfully logged scim group update", "resource_name", oldResourceName, "group_id", groupID)
}

func handleSCIMDeleteGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	groupID := entry.PathParams["group_id"]
	if groupID == "" {
		dep.Logger.Error("Group ID is missing from path parameters for SCIM group deletion")
		return
	}

	// Try to get group name from lookup table first
	var groupName string
	if lookup, err := dep.LookupRepo.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &groupID,
		Scope:     &[]string{biz.ResourceScopeGroup.String()}[0],
	}); err == nil && lookup != nil && lookup.SubjectName != "" {
		groupName = lookup.SubjectName
	} else {
		// For delete operations, if we can't find the name in lookup table,
		// set it to empty since the resource is already deleted
		groupName = ""
		dep.Logger.Warn("could not find group name for deleted group in lookup table", "group_id", groupID)
	}

	// Create audit log for group deletion
	auditLog := &biz.AuditLog{
		OperatorID:    uuid.Nil,
		OperatorType:  v1.AuditLogOperatorType_OPERATOR_TYPE_SCIM2,
		OperatorName:  GetSecretKey(entry),
		WorkspaceID:   uuid.Nil,
		WorkspaceName: "",
		ResourceType:  v1.AuditResourceType_RESOURCE_TYPE_GROUP,
		OperationType: v1.AuditOperationType_OPERATION_TYPE_DELETE,
		ResourceID:    uuid.MustParse(groupID),
		ResourceName:  groupName,
		IPAddress:     entry.IPAddress,
		OperatedAt:    entry.Timestamp,
	}

	if _, err := dep.AuditLogRepo.Create(ctx, auditLog); err != nil {
		dep.Logger.Error("failed to create audit log for scim group deletion", "error", err)
		return
	}

	dep.Logger.Info("successfully logged scim group deletion", "group_name", groupName, "group_id", groupID)
}

// GET handlers for SCIM lookup population

func handleSCIMListUsers(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res SCIMListUsersResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for scim list users", "error", err)
		return
	}

	// Store user ID and name mappings in lookup table
	for _, user := range res.Resources {
		if user.ID != "" && user.DisplayName != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   user.ID,
				Scope:       biz.ResourceScopeMember.String(),
				SubjectName: user.DisplayName,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for scim user ", "user.id", user.ID, "error", err)
			}
		}
	}
}

func handleSCIMGetUser(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res SCIMUser
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for scim get user", "error", err)
		return
	}

	// Store user ID and name mapping in lookup table
	if res.ID != "" && res.DisplayName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.ID,
			Scope:       biz.ResourceScopeMember.String(),
			SubjectName: res.DisplayName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for scim user ", "res.id", res.ID, "error", err)
		}
	}
}

func handleSCIMListGroups(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res SCIMListGroupsResponse
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for scim list groups", "error", err)
		return
	}

	// Store group ID and name mappings in lookup table
	for _, group := range res.Resources {
		if group.ID != "" && group.DisplayName != "" {
			if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
				SubjectID:   group.ID,
				Scope:       biz.ResourceScopeGroup.String(),
				SubjectName: group.DisplayName,
			}); err != nil {
				dep.Logger.Error("failed to update/create resource lookup for scim group ", "group.id", group.ID, "error", err)
			}
		}
	}
}

func handleSCIMGetGroup(entry *biz.LogEntry, dep *biz.AuditHandlerToolBox, ctx context.Context) {
	var res SCIMGroup
	if err := entry.DecodeResponse(&res); err != nil {
		dep.Logger.Warn("failed to decode response for scim get group", "error", err)
		return
	}

	// Store group ID and name mapping in lookup table
	if res.ID != "" && res.DisplayName != "" {
		if _, err := dep.LookupRepo.UpdateOrCreate(ctx, &biz.AuditResourceLookup{
			SubjectID:   res.ID,
			Scope:       biz.ResourceScopeGroup.String(),
			SubjectName: res.DisplayName,
		}); err != nil {
			dep.Logger.Error("failed to update/create resource lookup for scim group ", "res.id", res.ID, "error", err)
		}
	}
}

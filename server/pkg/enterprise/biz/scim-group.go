package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/elimity-com/scim"
	serrors "github.com/elimity-com/scim/errors"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/scim2/filter-parser/v2"
)

const (
	BatchSize = 500
)

type SCIMGroup struct {
	group   *AdminGroup
	UserIDs []string
}

type SCIMGroupUsecase struct {
	adminMemberRepo      AdminMemberRepo
	adminGroupRepo       AdminGroupRepo
	adminGroupMemberRepo AdminGroupMemberRepo
	logger               *slog.Logger
}

func NewSCIMGroupUsecase(
	adminMemberRepo AdminMemberRepo,
	adminGroupRepo AdminGroupRepo,
	adminGroupMemberRepo AdminGroupMemberRepo,
	logger *slog.Logger,
) *SCIMGroupUsecase {
	return &SCIMGroupUsecase{
		adminMemberRepo:      adminMemberRepo,
		adminGroupRepo:       adminGroupRepo,
		adminGroupMemberRepo: adminGroupMemberRepo,
		logger:               logger,
	}
}

// Create creates a new SCIM group.
func (u *SCIMGroupUsecase) Create(ctx context.Context, attributes scim.ResourceAttributes) (scim.Resource, error) {
	displayName, err := getRequiredResource[string](attributes, displayNameAttr)
	if err != nil {
		u.logger.Error("failed to get display name", "error", err)
		return scim.Resource{}, err
	}
	sg, err := createGroupFromAttributes(attributes)
	if err != nil {
		u.logger.Error("failed to create group from attributes", "display_name", displayName, "error", err)
		return scim.Resource{}, err
	}
	group, err := u.adminGroupRepo.FindByName(ctx, displayName)
	switch {
	case err != nil && !errors.Is(err, errors2.ErrorAdminGroupNotFound):
		u.logger.Error("failed to get existing group", "error", err)
		return scim.Resource{}, err
	case errors.Is(err, errors2.ErrorAdminGroupNotFound):
		group, err = u.adminGroupRepo.Create(ctx, sg.group.Name)
		if errors.Is(err, errors2.ErrorAdminGroupAlreadyExists) {
			return scim.Resource{}, serrors.ScimErrorUniqueness
		}
		if err != nil {
			u.logger.Error("failed to create group", "error", err)
			return scim.Resource{}, err
		}
	}
	sg.group = group
	userNum := len(sg.UserIDs)
	if userNum == 0 {
		u.logger.Info("group has no members", "group_name", group.Name)
		return createGroupResource(sg), nil
	}

	// Add group members in batches
	// Okta and EntraID create groups with empty members list.
	for i := 0; i < userNum; i += BatchSize {
		end := min(i+BatchSize, userNum)
		batch := sg.UserIDs[i:end]
		_, err = u.adminGroupMemberRepo.AddBatch(ctx, group.ID, batch)
		if err != nil {
			u.logger.Error("failed to add batch users to group", "group_name", group.Name, "batch_start", i, "batch_end", end, "error", err)
			return scim.Resource{}, err
		}
	}

	u.logger.Info("successfully created group with members", "group_name", group.Name, "member_count", userNum)
	return createGroupResource(sg), nil
}

func createGroupResource(sg *SCIMGroup) scim.Resource {
	groupResource := scim.Resource{}
	groupResource.ID = sg.group.ID
	groupResource.Attributes = scim.ResourceAttributes{}
	groupResource.Attributes[displayNameAttr] = sg.group.Name

	if len(sg.UserIDs) > 0 {
		members := make([]scim.ResourceAttributes, 0, len(sg.UserIDs))
		for _, userID := range sg.UserIDs {
			members = append(members, map[string]any{
				"value": userID,
				// "$ref":  "Users/" + userID, // Entra ID unsupports this attribute
				"type": "User",
			})
		}
		groupResource.Attributes[membersAttr] = members
	}
	return groupResource
}

func createGroupFromAttributes(attributes scim.ResourceAttributes) (*SCIMGroup, error) {
	sg := &SCIMGroup{
		group: &AdminGroup{},
	}
	var err error
	name, err := getRequiredResource[string](attributes, displayNameAttr)
	sg.group.Name = name
	if err != nil {
		return nil, err
	}

	// Process members
	members, err := getComplexResourceSlice(attributes, membersAttr)
	if err != nil {
		return nil, err
	}

	userIDs := make([]string, 0, len(members))
	for _, member := range members {
		valueIntf, ok := member["value"]
		if !ok || valueIntf == nil {
			continue
		}

		valueStr, ok := valueIntf.(string)
		if !ok {
			return nil, serrors.ScimErrorBadParams([]string{"value"})
		}
		userIDs = append(userIDs, valueStr)
	}
	sg.UserIDs = userIDs
	return sg, nil
}

// Get retrieves a group resource by its ID.
//
// Okta requires that a GET /Groups/{groupID} request without any query parameters
// return the full members list in the response.
func (u *SCIMGroupUsecase) Get(ctx context.Context, id string) (scim.Resource, error) {
	group, err := u.adminGroupRepo.FindByID(ctx, id)
	if data.IsNotFound(err) {
		u.logger.Info("group not found", "group_id", id)
		return scim.Resource{}, serrors.ScimErrorResourceNotFound(id)
	}
	if err != nil {
		u.logger.Error("failed to get group", "error", err)
		return scim.Resource{}, err
	}
	members, err := u.adminGroupMemberRepo.FindByGroupID(ctx, id)
	if err != nil {
		u.logger.Error("failed to get group members", "error", err)
		return scim.Resource{}, err
	}
	userIDs := make([]string, 0, len(members))
	for _, member := range members {
		userIDs = append(userIDs, member.MemberID)
	}
	sg := &SCIMGroup{
		group: &AdminGroup{
			ID:   group.ID,
			Name: group.Name,
		},
		UserIDs: userIDs,
	}
	return createGroupResource(sg), nil
}

// GetAll
// Pagination is 1-indexed on the startIndex. The startIndex is the index of the resource (not the index of the page), per RFC7644.
//
// Okta and Microsoft Entra ID commonly check for the existence of a group by filtering on the "displayName" attribute:
// Example: GET /Groups?filter=displayName eq "{groupName}".
//
// Okta uses the query parameter count=100 as a pagination mechanism, requesting up to 100 groups per response.
//
// Note: It is not required to return all group members in the list response.
func (u *SCIMGroupUsecase) GetAll(ctx context.Context, params scim.ListRequestParams) (scim.Page, error) {
	result := scim.Page{
		TotalResults: 0,
		Resources:    []scim.Resource{},
	}

	startIndex := max(params.StartIndex, 1)
	count := params.Count
	if count > maxResults {
		return scim.Page{}, serrors.ScimErrorTooMany
	}
	if count < 1 {
		count = maxResults
	}
	var selector []predicate.MemberGroup
	if params.FilterValidator != nil {
		validator := params.FilterValidator

		if err := validator.Validate(); err != nil {
			return result, nil
		}
		expr := validator.GetFilter()
		var err error
		selector, err = u.filter(expr)
		if err != nil {
			return result, nil
		}
	}
	groups, total, err := u.adminGroupRepo.ListFilter(ctx, selector, startIndex, count)
	if err != nil {
		u.logger.Error("failed to list groups", "error", err)
		return result, nil
	}

	result.TotalResults = total
	for _, g := range groups {
		gm := &SCIMGroup{
			group: g,
		}
		groupMembers, err := u.adminGroupMemberRepo.FindByGroupID(ctx, g.ID)
		if err != nil {
			u.logger.Error("failed to get group members", "error", err)
			return result, nil
		}
		userIDs := make([]string, 0, len(groupMembers))
		for _, gms := range groupMembers {
			userIDs = append(userIDs, gms.MemberID)
		}
		gm.UserIDs = userIDs
		result.Resources = append(result.Resources, createGroupResource(gm))
	}

	return result, nil

}

func (u *SCIMGroupUsecase) filter(expr filter.Expression) ([]predicate.MemberGroup, error) {
	switch e := expr.(type) {
	case *filter.AttributeExpression:
		return u.handleAttributeExpression(e)
	default:
		u.logger.Error("unsupported expression type for group filter", "expression_type", fmt.Sprintf("%T", e))
	}
	return []predicate.MemberGroup{}, nil
}

func (u *SCIMGroupUsecase) handleAttributeExpression(e *filter.AttributeExpression) ([]predicate.MemberGroup, error) {
	res := make([]predicate.MemberGroup, 0)
	scimAttr := e.AttributePath.String()

	if scimAttr != displayNameAttr {
		return res, serrors.ScimErrorInvalidFilter
	}

	value := e.CompareValue

	switch operator := strings.ToLower(string(e.Operator)); operator {
	case "eq":
		res = append(res, membergroup.NameEQ(value.(string)))
		return res, nil
	default:
		u.logger.Error("unsupported attribute operator for group filter", "operator", operator)
	}

	return res, serrors.ScimErrorInvalidFilter
}

// Replace performs a full update on a group resource.
// Okta sends a PUT request to update a group when the SCIM integration is created using the App Integration Wizard (AIW).
// The AIW is a tool in Okta used to manually configure custom integrations for apps that are not listed in the Okta Integration Network (OIN).
// These custom apps often rely on standard SCIM behavior and use PUT to perform complete replacements of group resources.
//
// The group name update operation triggers each time there's a group membership update operation.
//
// Okta doesn't require the list of users to be returned, but it does require the other details about the group.
//
// Microsoft Entra ID does not use the PUT method to update groups.
func (u *SCIMGroupUsecase) Replace(ctx context.Context, id string, attributes scim.ResourceAttributes) (scim.Resource, error) {
	g, err := createGroupFromAttributes(attributes)
	if err != nil {
		u.logger.Error("failed to create group from attributes", "error", err)
		return scim.Resource{}, err
	}
	oldGroup, err := u.adminGroupRepo.FindByID(ctx, id)
	if err != nil {
		if data.IsNotFound(err) {
			u.logger.Info("group not found", "group_id", id)
			return scim.Resource{}, serrors.ScimErrorResourceNotFound(id)
		}
		u.logger.Error("failed to find group", "error", err)
		return scim.Resource{}, err
	}
	g.group.ID = oldGroup.ID
	safe, err := u.checkGroupNameConflicts(ctx, oldGroup.Name, g.group.Name)
	if !safe {
		return scim.Resource{}, err
	}

	// delete old group members
	err = u.adminGroupMemberRepo.DeleteByGroupID(ctx, id)
	if err != nil {
		u.logger.Error("failed to delete group members", "group_id", id, "error", err)
		return scim.Resource{}, err
	}

	// update group info
	oldGroup.Name = g.group.Name
	_, err = u.adminGroupRepo.Update(ctx, oldGroup)
	if err != nil {
		u.logger.Error("failed to create group", "group_name", g.group.Name, "error", err)
		return scim.Resource{}, err
	}
	// Add group members in batches
	for i := 0; i < len(g.UserIDs); i += BatchSize {
		end := min(i+BatchSize, len(g.UserIDs))
		batch := g.UserIDs[i:end]
		_, err = u.adminGroupMemberRepo.AddBatch(ctx, id, batch)
		if err != nil {
			u.logger.Error("failed to add batch users to group", "group_id", id, "batch_start", i, "batch_end", end, "error", err)
			return scim.Resource{}, err
		}
	}
	u.logger.Info("successfully replaced group with members", "group_id", id, "member_count", len(g.UserIDs))
	return createGroupResource(g), nil

}

// checkGroupNameConflicts verifies if a group name change would cause conflicts
// Returns true if it's safe to proceed (no conflicts), false and an error if there's a conflict,
// or false and an error if there was a problem checking
func (u *SCIMGroupUsecase) checkGroupNameConflicts(ctx context.Context, oldName, newName string) (bool, error) {
	// Only check for conflicts if the name is actually changing
	if oldName == newName {
		return true, nil // No change, so no conflict
	}

	// Check if the new name already exists
	exists, err := u.adminGroupRepo.ExistsByName(ctx, newName)
	if err != nil {
		u.logger.Error("failed to check for displayName uniqueness", "error", err)
		return false, err
	}

	if exists {
		u.logger.Info("group with display name already exists", "display_name", newName)
		return false, serrors.ScimErrorUniqueness
	}

	return true, nil // No conflicts found
}

// Delete removes a group resource by its ID.
func (u *SCIMGroupUsecase) Delete(ctx context.Context, id string) error {
	exist, err := u.adminGroupRepo.ExistsByID(ctx, id)
	if err != nil {
		u.logger.Error("failed to check if group exists", "error", err)
		return err
	}
	if !exist {
		u.logger.Info("group not found", "group_id", id)
		return serrors.ScimErrorResourceNotFound(id)
	}
	err = u.adminGroupRepo.Delete(ctx, id)
	if err != nil {
		u.logger.Error("failed to delete group", "error", err)
		return err
	}
	err = u.adminGroupMemberRepo.DeleteByGroupID(ctx, id)
	if err != nil {
		u.logger.Error("failed to delete group members", "error", err)
		return err
	}
	u.logger.Info("successfully deleted group", "group_id", id)
	return nil
}

// Patch handles updating groups: replacing displayName and adding/removing members
//
// NOTE: Okta documentation (https://developer.okta.com/docs/api/openapi/okta-scim/guides/scim-20/#update-a-specific-group-name)
// states "Okta does not use the PATCH endpoint to update group resources if using the App Integration Wizard (AIW)"
// However, this information appears to be outdated as Okta's actual behavior aligns with Microsoft Entra ID, using PATCH for updates.
//
// Both Okta and Microsoft Entra ID use PATCH requests to perform the following operations on groups:
// - replace displayName
// - add members
// - remove members

func (u *SCIMGroupUsecase) Patch(ctx context.Context, id string, operations []scim.PatchOperation) (scim.Resource, error) {
	result := scim.Resource{}
	group, err := u.adminGroupRepo.FindByID(ctx, id)

	switch {
	case data.IsNotFound(err):
		u.logger.Info("group not found", "group_id", id)
		return result, serrors.ScimErrorResourceNotFound(id)
	case err != nil:
		u.logger.Error("failed to find group", "error", err)
		return result, err
	}

	// Track if displayName needs updating
	displayNameChanged := false

	updateGroup := group
	for _, op := range operations {
		switch op.Op {
		case "replace":
			// Handle replace operations (usually displayName)
			displayNameChanged, err = u.handleReplaceOperation(ctx, op, updateGroup)
			if err != nil {
				return result, err
			}
		case "add":
			// Handle adding members to the group
			if err := u.handleAddOperation(ctx, op, group.ID); err != nil {
				return result, err
			}
		case "remove":
			// Handle removing members from the group
			if err := u.handleRemoveOperation(ctx, op, group.ID); err != nil {
				return result, err
			}
		default:
			u.logger.Info("unsupported patch operation", "operation", op.Op)
			return result, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
		}
	}

	// If displayName changed, verify uniqueness and update
	if displayNameChanged {
		safe, err := u.checkGroupNameConflicts(ctx, group.Name, updateGroup.Name)
		if !safe {
			return scim.Resource{}, err
		}

		group, err = u.adminGroupRepo.Update(ctx, updateGroup)
		if err != nil {
			u.logger.Error("failed to update group", "error", err)
			return scim.Resource{}, err
		}
	}

	// Get current group members
	members, err := u.adminGroupMemberRepo.FindByGroupID(ctx, group.ID)
	if err != nil {
		u.logger.Error("failed to get group members", "error", err)
		return scim.Resource{}, err
	}
	userIDs := make([]string, 0, len(members))
	for _, member := range members {
		userIDs = append(userIDs, member.MemberID)
	}
	sg := &SCIMGroup{
		group:   group,
		UserIDs: userIDs,
	}
	return createGroupResource(sg), nil
}

// handleReplaceOperation processes replace operations (for displayName or members)
func (u *SCIMGroupUsecase) handleReplaceOperation(ctx context.Context, op scim.PatchOperation, group *AdminGroup) (bool, error) {
	// Returns: (displayNameChanged, error)

	// Handle replace with path == nil (usually contains a map with "displayName")
	if op.Path == nil {
		newValues, ok := op.Value.(map[string]any)
		if !ok {
			u.logger.Info("unsupported patch value", "value", fmt.Sprintf("%v", op.Value))
			return false, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
		}

		// Check if we're updating displayName
		if displayName, exists := newValues[displayNameAttr]; exists {
			displayNameStr, ok := displayName.(string)
			if !ok {
				u.logger.Info("invalid displayName value", "display_name", fmt.Sprintf("%v", displayName))
				return false, serrors.ScimErrorBadParams([]string{fmt.Sprintf("displayName: %v", displayName)})
			}
			group.Name = displayNameStr
			return true, nil
		}

		return false, nil
	}

	// Handle replace with specific path
	pathStr := op.Path.String()

	// Handle replacing displayName
	if pathStr == displayNameAttr {
		displayName, ok := op.Value.(string)
		if !ok {
			u.logger.Error("unsupported 'displayName' patch value", "value", fmt.Sprintf("%v", op.Value))
			return false, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
		}

		group.Name = displayName
		return true, nil
	}

	// Handle replacing all members
	if pathStr == "members" {
		// First, remove all existing members
		err := u.adminGroupMemberRepo.DeleteByGroupID(ctx, group.ID)
		if err != nil {
			u.logger.Error("failed to delete existing members", "error", err)
			return false, err
		}

		// Extract member IDs from operation value
		memberValues, err := extractMemberValues(op.Value)
		if err != nil {
			u.logger.Error("failed to extract member values", "error", err)
			return false, err
		}

		if len(memberValues) == 0 {
			u.logger.Info("replacing with empty members list")
			return false, nil
		}

		// Add new members in batches
		for i := 0; i < len(memberValues); i += BatchSize {
			end := min(i+BatchSize, len(memberValues))
			batchMemberIDs := memberValues[i:end]

			if len(batchMemberIDs) > 0 {
				_, err := u.adminGroupMemberRepo.AddBatch(ctx, group.ID, batchMemberIDs)
				if err != nil {
					u.logger.Error("failed to add batch members to group", "batch_start", i, "batch_end", end, "error", err)
					return false, err
				}

				u.logger.Info("added members to group", "member_count", len(batchMemberIDs), "batch_start", i, "batch_end", end)
			}
		}

		return false, nil
	}

	u.logger.Info("unsupported patch path", "path", fmt.Sprintf("%v", op.Path))
	return false, serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
}

// handleAddOperation processes adding members to a group
func (u *SCIMGroupUsecase) handleAddOperation(ctx context.Context, op scim.PatchOperation, groupID string) error {
	// Verify path is "members"
	if op.Path != nil && op.Path.String() != "members" {
		u.logger.Info("unsupported add path", "path", fmt.Sprintf("%v", op.Path))
		return serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
	}

	// Extract member IDs from operation value
	memberValues, err := extractMemberValues(op.Value)
	if err != nil {
		u.logger.Error("failed to extract member values", "error", err)
		return err
	}

	if len(memberValues) == 0 {
		u.logger.Info("no members to add")
		return nil
	}

	// retrieve existing members from the group
	existing, err := u.adminGroupMemberRepo.FindByGroupID(ctx, groupID)
	if err != nil {
		return err
	}
	existSet := make(map[string]struct{}, len(existing))
	for _, m := range existing {
		existSet[m.MemberID] = struct{}{}
	}
	// filter out members that already exist in the group
	var toAdd []string
	for _, id := range memberValues {
		if _, ok := existSet[id]; !ok {
			toAdd = append(toAdd, id)
		}
	}

	// Add members in batches to avoid large transactions
	for i := 0; i < len(toAdd); i += BatchSize {
		end := min(i+BatchSize, len(toAdd))
		batchMemberIDs := toAdd[i:end]
		_, err := u.adminGroupMemberRepo.AddBatch(ctx, groupID, batchMemberIDs)
		if err != nil {
			u.logger.Error("failed to add batch members to group", "batch_start", i, "batch_end", end, "error", err)
			return err
		}

		u.logger.Info("added members to group", "member_count", len(batchMemberIDs), "batch_start", i, "batch_end", end)
	}

	return nil
}

// handleRemoveOperation processes removing members from a group
func (u *SCIMGroupUsecase) handleRemoveOperation(ctx context.Context, op scim.PatchOperation, groupID string) error {
	// Check if path relates to "members"
	if op.Path == nil || !strings.HasPrefix(op.Path.String(), "members") {
		u.logger.Info("unsupported remove path", "path", fmt.Sprintf("%v", op.Path))
		return serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
	}

	pathStr := op.Path.String()

	// Handle removing a single member: members[value eq "user-id"]
	if matched, _ := regexp.MatchString(`members\[value eq "([^"]+)"\]`, pathStr); matched {
		re := regexp.MustCompile(`members\[value eq "([^"]+)"\]`)
		matches := re.FindStringSubmatch(pathStr)
		if len(matches) < 2 {
			u.logger.Error("failed to extract member ID from path", "path", pathStr)
			return serrors.ScimErrorBadParams([]string{pathStr})
		}

		memberID := matches[1]
		err := u.adminGroupMemberRepo.Delete(ctx, groupID, memberID)
		if err != nil {
			u.logger.Error("failed to delete member from group", "member_id", memberID, "error", err)
			return err
		}
		u.logger.Info("removed member from group", "member_id", memberID)
		return nil
	}

	// Handle path == "members" with optional value array
	// Microsoft Entra ID sends: {"op": "Remove", "path": "members", "value": [{"value": "user-id"}]}
	if pathStr == "members" {
		// Check if value contains specific members to remove
		if op.Value != nil {
			memberIDs, err := extractMemberValues(op.Value)
			if err == nil && len(memberIDs) > 0 {
				// Remove only the specified members
				for _, memberID := range memberIDs {
					if err := u.adminGroupMemberRepo.Delete(ctx, groupID, memberID); err != nil {
						u.logger.Error("failed to delete member from group", "memberID", memberID, "error", err)
						return err
					}
					u.logger.Info("removed member from group", "memberID", memberID)
				}
				return nil
			}
			// If extractMemberValues fails or returns empty, fall through to delete all
		}

		// No value specified or empty value array: remove all members
		err := u.adminGroupMemberRepo.DeleteByGroupID(ctx, groupID)
		if err != nil {
			u.logger.Error("failed to delete all members from group", "error", err)
			return err
		}
		u.logger.Info("removed all members from group")
		return nil
	}

	u.logger.Info("unsupported remove operation", "operation", fmt.Sprintf("%v", op))
	return serrors.ScimErrorBadParams([]string{fmt.Sprintf("%v", op)})
}

// extractMemberValues extracts member IDs from operation value
func extractMemberValues(value any) ([]string, error) {
	var memberIDs []string

	members, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("expected array of members, got: %T", value)
	}

	for _, m := range members {
		member, ok := m.(map[string]any)
		if !ok {
			continue
		}

		if val, ok := member["value"].(string); ok {
			memberIDs = append(memberIDs, val)
		}
	}

	return memberIDs, nil
}

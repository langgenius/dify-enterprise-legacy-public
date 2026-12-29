package rbacclient

import (
	"context"
	"fmt"
	"strings"
)

const (
	roleTagOwner    = "owner"
	roleTagNoAccess = "no_access"
)

// IsOwnerRole reports whether roleID is the owner role; unknown ids are treated
// as non-owner (fail-open), as the builtin owner role is always present.
func (c *Client) IsOwnerRole(ctx context.Context, tenantID, roleID string) (bool, error) {
	roles, err := c.ListRoles(ctx, tenantID, "")
	if err != nil {
		return false, err
	}
	for _, r := range roles {
		if r != nil && r.Id == roleID {
			return strings.EqualFold(r.RoleTag, roleTagOwner), nil
		}
	}
	return false, nil
}

func (c *Client) IsWorkspaceOwner(ctx context.Context, tenantID, accountID string) (bool, error) {
	roles, err := c.ListMemberRoles(ctx, tenantID, "", accountID)
	if err != nil {
		return false, err
	}
	for _, r := range roles {
		if r != nil && strings.EqualFold(r.RoleTag, roleTagOwner) {
			return true, nil
		}
	}
	return false, nil
}

// TransferOwner demotes oldOwnerID and promotes newOwnerID to sole owner.
// Demote strips owner from the old owner's roles and keeps the rest; if that leaves
// no roles, it falls back to no_access (受限成员), since every member must hold a role.
// Demote must precede bind: the RBAC service rejects a second owner while one exists.
// Old owner's roles are restored on bind failure.
func (c *Client) TransferOwner(ctx context.Context, tenantID, oldOwnerID, newOwnerID string) error {
	roles, err := c.ListRoles(ctx, tenantID, "")
	if err != nil {
		return err
	}
	ownerRoleID := roleIDByTag(roles, roleTagOwner)
	noAccessRoleID := roleIDByTag(roles, roleTagNoAccess)
	if ownerRoleID == "" || noAccessRoleID == "" {
		return fmt.Errorf("transfer owner: missing builtin RBAC role (owner=%q no_access=%q)", ownerRoleID, noAccessRoleID)
	}

	oldRoles, err := c.ListMemberRoles(ctx, tenantID, "", oldOwnerID)
	if err != nil {
		return err
	}

	demoted := withoutRole(oldRoles, ownerRoleID)
	if len(demoted) == 0 {
		demoted = []string{noAccessRoleID}
	}
	if _, err := c.ReplaceMemberRoles(ctx, tenantID, "", oldOwnerID, demoted); err != nil {
		return err
	}
	if _, err := c.ReplaceMemberRoles(ctx, tenantID, "", newOwnerID, []string{ownerRoleID}); err != nil {
		rbCtx := context.WithoutCancel(ctx)
		if _, rbErr := c.ReplaceMemberRoles(rbCtx, tenantID, "", oldOwnerID, roleIDs(oldRoles)); rbErr != nil {
			return fmt.Errorf("transfer owner: bind new owner failed (%w); rollback of old owner also failed: %v", err, rbErr)
		}
		return err
	}
	return nil
}

func roleIDByTag(roles []*Role, tag string) string {
	for _, r := range roles {
		if r != nil && strings.EqualFold(r.RoleTag, tag) {
			return r.Id
		}
	}
	return ""
}

func roleIDs(roles []*Role) []string {
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		if r != nil && r.Id != "" {
			out = append(out, r.Id)
		}
	}
	return out
}

// withoutRole returns the ids of existing roles, excluding excludeID.
func withoutRole(existing []*Role, excludeID string) []string {
	out := make([]string, 0, len(existing))
	for _, r := range existing {
		if r != nil && r.Id != "" && r.Id != excludeID {
			out = append(out, r.Id)
		}
	}
	return out
}

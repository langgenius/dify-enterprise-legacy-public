package biz

import (
	"context"
	"fmt"
	"log/slog"

	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/policy"
)

// SyncHelper orchestrates credential synchronization to workspaces.
// Delegates all operations to handlers which handle: DB + MQ + Cache atomically.
type SyncHelper struct {
	handlerRegistry *handler.HandlerRegistry
	policyRegistry  *policy.Registry
	logger          *slog.Logger
}

// GetRegistry returns the policy registry
func (h *SyncHelper) GetRegistry() *policy.Registry {
	return h.policyRegistry
}

// NewSyncHelper creates a new SyncHelper
func NewSyncHelper(
	handlerRegistry *handler.HandlerRegistry,
	policyRegistry *policy.Registry,
	logger *slog.Logger,
) *SyncHelper {
	return &SyncHelper{
		handlerRegistry: handlerRegistry,
		policyRegistry:  policyRegistry,
		logger:          logger,
	}
}

// SyncToWorkspace syncs a credential to a workspace: decrypt global → encrypt tenant → create in Dify → MQ sync → cache revocation.
// Handler performs all steps atomically.
func (h *SyncHelper) SyncToWorkspace(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) (string, error) {
	h.logger.Debug("syncing credential to workspace",
		"credential_id", credential.ID,
		"tenant", join.AllocatedTenant)

	handler, err := h.handlerRegistry.GetHandler(credential)
	if err != nil {
		return "", fmt.Errorf("no handler found for credential: %w", err)
	}

	difyID, err := handler.SyncToWorkspace(ctx, credential, join)
	if err != nil {
		h.logger.Error("failed to sync credential to workspace", "error", err)
		return "", fmt.Errorf("sync failed: %w", err)
	}

	h.logger.Debug("successfully synced credential to workspace", "dify_credential_id", difyID)
	return difyID, nil
}

// UpdateInWorkspace updates a credential in a workspace: decrypt global → encrypt tenant → update in Dify → MQ sync → cache revocation.
// Handler performs all steps atomically.
func (h *SyncHelper) UpdateInWorkspace(ctx context.Context, credential *pc.Credential, join *pc.CredentialTenantJoin) error {
	h.logger.Debug("updating credential in workspace",
		"credential_id", credential.ID,
		"dify_credential_id", join.DifyCredentialId,
		"tenant", join.AllocatedTenant)

	handler, err := h.handlerRegistry.GetHandler(credential)
	if err != nil {
		return fmt.Errorf("no handler found for credential: %w", err)
	}

	err = handler.SyncUpdate(ctx, credential, join)
	if err != nil {
		h.logger.Error("failed to update credential in workspace", "error", err)
		return fmt.Errorf("update failed: %w", err)
	}

	h.logger.Debug("successfully updated credential in workspace")
	return nil
}

// DeleteFromWorkspace deletes a credential from a workspace: delete from Dify → cache revocation.
// Handler performs all steps atomically.
func (h *SyncHelper) DeleteFromWorkspace(ctx context.Context, credential *pc.Credential, difyCredentialID string, tenantID string) error {
	h.logger.Debug("deleting credential from workspace",
		"dify_credential_id", difyCredentialID,
		"tenant", tenantID)

	handler, err := h.handlerRegistry.GetHandler(credential)
	if err != nil {
		return fmt.Errorf("no handler found for credential: %w", err)
	}

	err = handler.SyncDelete(ctx, difyCredentialID, tenantID)
	if err != nil {
		h.logger.Error("failed to delete credential from workspace", "error", err)
		return fmt.Errorf("delete failed: %w", err)
	}

	h.logger.Debug("successfully deleted credential from workspace")
	return nil
}

// BatchSyncToWorkspaces syncs multiple credentials to workspaces in batch.
// Efficient batch operation: single DB transaction + batched MQ sync + cache revocation.
// Returns a map of join ID to dify credential ID.
func (h *SyncHelper) BatchSyncToWorkspaces(ctx context.Context, items []*handler.SyncInput) (map[string]string, error) {
	if len(items) == 0 {
		return map[string]string{}, nil
	}

	h.logger.Debug("batch syncing credentials to workspaces", "count", len(items))

	// Group by handler type
	grouped := make(map[handler.Handler][]*handler.SyncInput)
	for _, item := range items {
		if item == nil || item.Credential == nil || item.Join == nil || item.Join.ID == "" {
			return nil, fmt.Errorf("invalid sync input: missing credential or join id")
		}
		hnd, err := h.handlerRegistry.GetHandler(item.Credential)
		if err != nil {
			return nil, fmt.Errorf("no handler found for credential: %w", err)
		}
		grouped[hnd] = append(grouped[hnd], item)
	}

	// Process each group with its handler
	idMap := make(map[string]string, len(items))
	var skippedCount int
	for hnd, group := range grouped {
		ids, err := hnd.BatchSyncToWorkspace(ctx, group)
		if err != nil {
			h.logger.Error("failed to batch sync credentials", "error", err, "count", len(group))
			return nil, fmt.Errorf("batch sync failed: %w", err)
		}
		if len(ids) != len(group) {
			return nil, fmt.Errorf("batch sync count mismatch for handler %T: items=%d ids=%d", hnd, len(group), len(ids))
		}
		for i, item := range group {
			if ids[i] == "" {
				skippedCount++
				continue
			}
			idMap[item.Join.ID] = ids[i]
		}
	}

	if skippedCount > 0 {
		h.logger.Warn("some credentials were skipped during batch sync", "skipped", skippedCount, "total", len(items))
	}
	h.logger.Debug("successfully batch synced credentials to workspaces", "synced_count", len(idMap), "skipped_count", skippedCount)
	return idMap, nil
}

// BatchUpdateInWorkspaces updates multiple credentials in workspaces in batch.
func (h *SyncHelper) BatchUpdateInWorkspaces(ctx context.Context, items []*handler.SyncInput) error {
	if len(items) == 0 {
		return nil
	}

	h.logger.Debug("batch updating credentials in workspaces", "count", len(items))

	// Group by handler type
	grouped := make(map[handler.Handler][]*handler.SyncInput)
	for _, item := range items {
		handler, err := h.handlerRegistry.GetHandler(item.Credential)
		if err != nil {
			return fmt.Errorf("no handler found for credential: %w", err)
		}
		grouped[handler] = append(grouped[handler], item)
	}

	for handler, group := range grouped {
		if err := handler.BatchSyncUpdate(ctx, group); err != nil {
			h.logger.Error("failed to batch update credentials", "error", err, "count", len(group))
			return fmt.Errorf("batch update failed: %w", err)
		}
	}

	h.logger.Debug("successfully batch updated credentials in workspaces")
	return nil
}

// BatchDeleteFromWorkspaces deletes multiple credentials from workspaces in batch.
// All credentials must be of the same type (use BatchDeleteItems for mixed types).
func (h *SyncHelper) BatchDeleteFromWorkspaces(ctx context.Context, credential *pc.Credential, difyCredentialIDs []string, tenantIDs []string) error {
	if len(difyCredentialIDs) == 0 {
		return nil
	}

	h.logger.Debug("batch deleting credentials from workspaces", "count", len(difyCredentialIDs))

	handler, err := h.handlerRegistry.GetHandler(credential)
	if err != nil {
		return fmt.Errorf("no handler found for credential: %w", err)
	}

	err = handler.BatchSyncDelete(ctx, difyCredentialIDs, tenantIDs)
	if err != nil {
		h.logger.Error("failed to batch delete credentials", "error", err, "count", len(difyCredentialIDs))
		return fmt.Errorf("batch delete failed: %w", err)
	}

	h.logger.Debug("successfully batch deleted credentials from workspaces")
	return nil
}

// BatchDeleteItems deletes multiple credentials from workspaces, handling mixed credential types.
// Items are automatically grouped by handler type for efficient batch processing.
func (h *SyncHelper) BatchDeleteItems(ctx context.Context, items []*handler.DeleteInput) error {
	if len(items) == 0 {
		return nil
	}

	h.logger.Debug("batch deleting credentials (mixed types)", "count", len(items))

	// Group by handler type
	type deleteGroup struct {
		difyIDs   []string
		tenantIDs []string
	}
	grouped := make(map[handler.Handler]*deleteGroup)

	for _, item := range items {
		if item.DifyCredentialID == "" {
			continue
		}
		handler, err := h.handlerRegistry.GetHandler(item.Credential)
		if err != nil {
			return fmt.Errorf("no handler found for credential: %w", err)
		}
		if grouped[handler] == nil {
			grouped[handler] = &deleteGroup{
				difyIDs:   make([]string, 0),
				tenantIDs: make([]string, 0),
			}
		}
		grouped[handler].difyIDs = append(grouped[handler].difyIDs, item.DifyCredentialID)
		grouped[handler].tenantIDs = append(grouped[handler].tenantIDs, item.TenantID)
	}

	// Process each group with its handler
	for handler, group := range grouped {
		if err := handler.BatchSyncDelete(ctx, group.difyIDs, group.tenantIDs); err != nil {
			h.logger.Error("failed to batch delete credentials", "error", err, "count", len(group.difyIDs))
			return fmt.Errorf("batch delete failed: %w", err)
		}
	}

	h.logger.Debug("successfully batch deleted credentials (mixed types)")
	return nil
}

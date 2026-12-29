package biz

import (
	"context"
	"log/slog"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
)

type ownerOverlay struct {
	client       rbacclient.WorkspaceOwnerClient
	logger       *slog.Logger
	workspaceID  string
	fromOwnerID  string
	newOwnerID   string
	revert       func(context.Context) error
	revertBudget time.Duration
}

func applyOwnerOverlay(ctx context.Context, o ownerOverlay) error {
	if !rbacOverlayActive(o.client) {
		return nil
	}
	err := o.client.TransferOwner(ctx, o.workspaceID, o.fromOwnerID, o.newOwnerID)
	if err == nil {
		return nil
	}
	revertCtx, cancel := revertContext(ctx, o.revertBudget)
	defer cancel()
	if revertErr := o.revert(revertCtx); revertErr != nil {
		o.logger.Error("owner transfer: RBAC failed and core revert also failed; state is inconsistent",
			"workspace_id", o.workspaceID, "owner_now", o.newOwnerID, "intended_owner", o.fromOwnerID,
			"rbac_error", err, "revert_error", revertErr)
	}
	return err
}

func syncOwnerOverlay(ctx context.Context, owner rbacclient.WorkspaceOwnerClient, workspaceID, fromOwnerID, newOwnerID string) error {
	if !rbacOverlayActive(owner) {
		return nil
	}
	return owner.TransferOwner(ctx, workspaceID, fromOwnerID, newOwnerID)
}

func rbacOverlayActive(owner rbacclient.WorkspaceOwnerClient) bool {
	return IsRBACEnabled() && owner != nil
}

func revertContext(ctx context.Context, budget time.Duration) (context.Context, context.CancelFunc) {
	detached := context.WithoutCancel(ctx)
	if budget <= 0 {
		return context.WithCancel(detached)
	}
	return context.WithTimeout(detached, budget)
}

func ownerRevertBudget(c *conf.Server) time.Duration {
	return c.GetHttp().GetTimeout().AsDuration()
}

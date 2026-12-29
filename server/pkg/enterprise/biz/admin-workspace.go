package biz

import (
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/credentialsync"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	difyhttp "github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pluginsync"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type AdminWorkspaceRepo interface {
	FindByID(ctx context.Context, id string) (*AdminWorkspace, error)
	FindByName(ctx context.Context, name string) (*AdminWorkspace, error)
	ListAll(ctx context.Context, op ListOption) ([]*AdminWorkspace, int32, error)
	Update(ctx context.Context, w *AdminWorkspace) (*AdminWorkspace, error)
	Delete(ctx context.Context, id string) error
	CountAll(ctx context.Context) (int, error)
}

type AdminWorkspace struct {
	ID               string
	Name             string
	Status           string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	EncryptPublicKey string
	OwnerID          string
	OwnerEmail       string
	OwnerName        string
}

type AdminWorkspaceUsecase struct {
	workspaceRepo       AdminWorkspaceRepo
	workspaceMemberRepo AdminWorkspaceMemberRepo
	memberRepo          AdminMemberRepo
	logger              *slog.Logger
	difyClient          difyclient.DifyInterface
	difyRedis           *redisutil.DifyRedis
	defaultWorkspace    *DefaultWorkspaceUsecase
	rbacBootstrapper    rbacclient.WorkspaceOwnerClient
	appDeployLifecycle  AppDeployWorkspaceLifecycle
	serverConf          *conf.Server
}

func NewAdminWorkspaceUsecase(
	repo AdminWorkspaceRepo,
	workspaceMemberRepo AdminWorkspaceMemberRepo,
	memberRepo AdminMemberRepo,
	logger *slog.Logger,
	c *conf.Server,
	difyRedis *redisutil.DifyRedis,
	defaultWorkspace *DefaultWorkspaceUsecase,
	rbacBootstrapper rbacclient.WorkspaceOwnerClient,
	appDeployLifecycle AppDeployWorkspaceLifecycle,
) *AdminWorkspaceUsecase {
	timeout := difyclient.DefaultTimeout
	if c.Dify.GetTimeout() != nil {
		timeout = c.Dify.GetTimeout().AsDuration()
	}
	clientset, err := difyclient.NewForConfig(&difyclient.DifyConfig{
		Endpoint: c.Dify.Endpoint,
		ApiKey:   c.Dify.ApiKey,
		Timeout:  timeout,
	})
	if err != nil {
		panic(err)
	}
	return &AdminWorkspaceUsecase{
		workspaceRepo:       repo,
		workspaceMemberRepo: workspaceMemberRepo,
		memberRepo:          memberRepo,
		logger:              logger,
		difyClient:          clientset,
		difyRedis:           difyRedis,
		defaultWorkspace:    defaultWorkspace,
		rbacBootstrapper:    rbacBootstrapper,
		appDeployLifecycle:  appDeployLifecycle,
		serverConf:          c,
	}
}

func (uc *AdminWorkspaceUsecase) Create(ctx context.Context, w *AdminWorkspace, ownerEmail string) (*AdminWorkspace, error) {
	// Validate owner exists and is active
	exists, member, err := uc.memberRepo.Exist(ctx, ownerEmail)
	if err != nil {
		return nil, errors.NewInternalError("failed to check member existence: %v", err)
	}
	if !exists {
		return nil, errors.ErrorMemberNotFound
	}
	if member.Status != "active" {
		return nil, errors.ErrorMemberBanned
	}

	workspaceID := uuid.NewString()
	created, err := uc.difyClient.APIV1().Workspace().Create(ctx, gen.WorkspaceCreatePayload{
		Name:        w.Name,
		OwnerEmail:  ownerEmail,
		WorkspaceId: &workspaceID,
	})

	var workspace *AdminWorkspace
	if err == nil {
		workspace = &AdminWorkspace{
			ID: created.Id, Name: created.Name, Status: created.Status,
			CreatedAt: parseDifyTime(created.CreatedAt), UpdatedAt: parseDifyTime(created.UpdatedAt),
			OwnerID: member.ID, OwnerEmail: member.Email, OwnerName: member.Name,
		}
	} else {
		if !isWorkspaceCreateOutcomeUnknown(err) {
			return nil, errors.NewInternalError("failed to create workspace: %v", err)
		}

		// The upstream request may already have committed or still be in
		// progress. Use a separate bounded context for confirmation and the
		// remaining owner binding and sync after the transport times out.
		recoveryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		ctx = recoveryCtx
		workspace = uc.confirmCreatedWorkspace(ctx, workspaceID, w.Name, member.ID)
		if workspace == nil {
			return nil, errors.NewInternalError("creation of workspace %s could not be confirmed", workspaceID)
		}
	}

	if uc.rbacBootstrapper != nil {
		if err := uc.rbacBootstrapper.BootstrapAndBindWorkspaceOwner(ctx, workspace.ID, member.ID); err != nil {
			return nil, err
		}
	}
	if err := credentialsync.QueueWorkspaceSyncTask(ctx, uc.difyRedis, workspace.ID, "admin_workspace_create", uc.logger); err != nil {
		uc.logger.Warn("Failed to queue credential sync for new workspace", "workspace_id", workspace.ID, "error", err)
	}
	return workspace, nil
}

func isWorkspaceCreateOutcomeUnknown(err error) bool {
	var httpErr *difyhttp.HTTPError
	if stderrors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusRequestTimeout || httpErr.StatusCode >= http.StatusInternalServerError
	}
	var networkError net.Error
	if stderrors.As(err, &networkError) && networkError.Timeout() {
		return true
	}
	var opError *net.OpError
	if stderrors.As(err, &opError) && opError.Op != "dial" {
		return true
	}
	return stderrors.Is(err, context.DeadlineExceeded) || stderrors.Is(err, context.Canceled) ||
		stderrors.Is(err, io.EOF) || stderrors.Is(err, io.ErrUnexpectedEOF)
}

func (uc *AdminWorkspaceUsecase) confirmCreatedWorkspace(ctx context.Context, id, name, ownerID string) *AdminWorkspace {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		candidate, err := uc.workspaceRepo.FindByID(ctx, id)
		if err == nil && candidate != nil && candidate.ID == id && candidate.Name == name && candidate.OwnerID == ownerID {
			return candidate
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (uc *AdminWorkspaceUsecase) Update(ctx context.Context, w *AdminWorkspace) (*AdminWorkspace, error) {
	if w.Status != "" && !isValidWorkspaceStatus(w.Status) {
		return nil, errors.ErrorInvalidWorkspaceStatus
	}

	// Protect default workspace from being archived
	if strings.ToLower(w.Status) == workspace.WorkspaceStatusArchive.String() {
		isDefault, err := uc.defaultWorkspace.IsDefaultWorkspace(ctx, w.ID)
		if err != nil {
			uc.logger.Warn("failed to check default workspace during admin update", "workspace_id", w.ID, "error", err)
		}
		if isDefault {
			return nil, errors.ErrorCannotModifyDefaultWorkspace
		}
	}

	existing, err := uc.workspaceRepo.FindByID(ctx, w.ID)
	if err != nil {
		return nil, errors.ErrorWorkspaceNotFound
	}
	if w.Name != "" {
		existing.Name = w.Name
	}
	if w.Status != "" {
		existing.Status = strings.ToLower(w.Status)
	}
	updated, err := uc.workspaceRepo.Update(ctx, existing)
	if err != nil {
		return nil, errors.NewInternalError("failed to update workspace: %v", err)
	}
	return updated, nil
}

func (uc *AdminWorkspaceUsecase) Delete(ctx context.Context, id string) error {
	// Protect default workspace from being deleted
	isDefault, err := uc.defaultWorkspace.IsDefaultWorkspace(ctx, id)
	if err != nil {
		uc.logger.Warn("failed to check default workspace during admin delete", "workspace_id", id, "error", err)
	}
	if isDefault {
		return errors.ErrorCannotModifyDefaultWorkspace
	}
	if err := prepareAppDeployWorkspaceDeletion(ctx, uc.appDeployLifecycle, id); err != nil {
		return err
	}
	if uc.serverConf.GetEnterprise().GetCleanupWorkspaceResources() {
		if err := uc.difyClient.APIV1().Workspace().CleanupResources(ctx, id); err != nil {
			return errors.NewInternalError("failed to clean workspace resources: %v", err)
		}
	}

	if err := uc.workspaceRepo.Delete(ctx, id); err != nil {
		return errors.NewInternalError("failed to delete workspace: %v", err)
	}

	if err := credentialsync.QueueWorkspaceCleanupTask(ctx, uc.difyRedis, id, "admin_workspace_delete", uc.logger); err != nil {
		uc.logger.Warn("Failed to queue credential cleanup for deleted workspace", "workspace_id", id, "error", err)
	}
	if err := pluginsync.QueueWorkspaceUninstallTask(ctx, uc.difyRedis, id, "admin_workspace_delete", uc.logger); err != nil {
		uc.logger.Warn("Failed to queue plugin cleanup for deleted workspace", "workspace_id", id, "error", err)
	}
	err = uc.workspaceMemberRepo.DeleteByWorkspaceID(ctx, id)
	if err != nil {
		uc.logger.Error("failed to delete workspace members after workspace deletion", "error", err)
	}

	return nil
}

func (uc *AdminWorkspaceUsecase) Get(ctx context.Context, id string) (*AdminWorkspace, error) {
	ws, err := uc.workspaceRepo.FindByID(ctx, id)
	if err != nil {
		return nil, errors.ErrorWorkspaceNotFound
	}
	return ws, nil
}

func (uc *AdminWorkspaceUsecase) ListAll(ctx context.Context, op ListOption) ([]*AdminWorkspace, int32, error) {
	workspaces, total, err := uc.workspaceRepo.ListAll(ctx, op)
	if err != nil {
		return nil, 0, err
	}
	return workspaces, total, nil
}

func isValidWorkspaceStatus(s string) bool {
	return workspace.WorkspaceStatus(s).IsValid()
}

// parseDifyTime parses a timestamp returned by the Dify inner API.
// TODO: drop once the spec declares created_at/updated_at as date-time.
func parseDifyTime(str *string) time.Time {
	if str == nil {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(layout, *str); err == nil {
			return t
		}
	}
	return time.Time{}
}

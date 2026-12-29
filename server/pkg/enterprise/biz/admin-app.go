package biz

import (
	"context"
	"log/slog"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

// DSL import status values returned by the Python inner API.
const (
	DSLImportStatusCompleted             = "completed"
	DSLImportStatusCompletedWithWarnings = "completed-with-warnings"
	DSLImportStatusPending               = "pending"
	DSLImportStatusFailed                = "failed"
)

// dslOperationTimeout is the HTTP client timeout for DSL import/export,
// which can be slow for large apps.
const dslOperationTimeout = 150 * time.Second

// DSLImportParams represents the domain input for importing a DSL.
type DSLImportParams struct {
	WorkspaceID  string
	CreatorEmail string
	YamlContent  string
	Name         string
	Description  string
}

// DSLImportResult represents the domain output of a DSL import operation.
type DSLImportResult struct {
	ID                 string
	Status             string
	AppID              string
	AppMode            string
	CurrentDSLVersion  string
	ImportedDSLVersion string
	Error              string
}

// DSLExportResult represents the domain output of a DSL export operation.
type DSLExportResult struct {
	Data string
}

type AdminAppUsecase struct {
	logger              *slog.Logger
	difyClient          difyclient.DifyInterface
	workspaceRepo       AdminWorkspaceRepo
	memberRepo          AdminMemberRepo
	workspaceMemberRepo AdminWorkspaceMemberRepo
}

func NewAdminAppUsecase(
	logger *slog.Logger,
	c *conf.Server,
	workspaceRepo AdminWorkspaceRepo,
	memberRepo AdminMemberRepo,
	workspaceMemberRepo AdminWorkspaceMemberRepo,
) *AdminAppUsecase {
	timeout := dslOperationTimeout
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
	return &AdminAppUsecase{
		logger:              logger,
		difyClient:          clientset,
		workspaceRepo:       workspaceRepo,
		memberRepo:          memberRepo,
		workspaceMemberRepo: workspaceMemberRepo,
	}
}

func (uc *AdminAppUsecase) ExportDSL(ctx context.Context, appID string, includeSecret bool) (*DSLExportResult, error) {
	params := &gen.EnterpriseAppDslExportParams{}
	if includeSecret {
		params.IncludeSecret = new(true)
	}
	resp, err := uc.difyClient.APIV1().AppDSL().Export(ctx, appID, params)
	if err != nil {
		return nil, errors.NewInternalError("failed to export app DSL: %v", err)
	}
	return &DSLExportResult{Data: resp.Data}, nil
}

func (uc *AdminAppUsecase) ImportDSL(ctx context.Context, params *DSLImportParams) (*DSLImportResult, error) {
	// Validate workspace exists.
	ws, err := uc.workspaceRepo.FindByID(ctx, params.WorkspaceID)
	if err != nil {
		return nil, errors.NewInternalError("failed to lookup workspace: %v", err)
	}
	if ws == nil {
		return nil, errors.ErrorWorkspaceNotFound
	}

	// Validate creator email exists.
	memberExists, member, err := uc.memberRepo.Exist(ctx, params.CreatorEmail)
	if err != nil {
		return nil, errors.NewInternalError("failed to lookup member: %v", err)
	}
	if !memberExists {
		return nil, errors.ErrorMemberNotFound
	}

	// Validate creator belongs to the workspace.
	wm, err := uc.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, params.WorkspaceID, member.ID)
	if err != nil {
		return nil, errors.NewInternalError("failed to lookup workspace membership: %v", err)
	}
	if wm == nil {
		return nil, errors.ErrorCreatorNotWorkspaceMember
	}

	req := gen.InnerAppDSLImportPayload{
		YamlContent:  params.YamlContent,
		CreatorEmail: params.CreatorEmail,
	}
	if params.Name != "" {
		req.Name = &params.Name
	}
	if params.Description != "" {
		req.Description = &params.Description
	}
	resp, err := uc.difyClient.APIV1().AppDSL().Import(ctx, params.WorkspaceID, req)
	if err != nil {
		return nil, errors.NewInternalError("failed to import app DSL: %v", err)
	}
	return &DSLImportResult{
		ID:                 resp.Id,
		Status:             string(resp.Status),
		AppID:              ptr.Deref(resp.AppId),
		AppMode:            string(ptr.Deref(resp.AppMode)),
		CurrentDSLVersion:  ptr.Deref(resp.CurrentDslVersion),
		ImportedDSLVersion: ptr.Deref(resp.ImportedDslVersion),
		Error:              ptr.Deref(resp.Error),
	}, nil
}

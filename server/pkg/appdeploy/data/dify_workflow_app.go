package data

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type difyWorkflowAppRepo struct {
	apps          app.DifyAppRepo
	fileURLSigner *difyPublicFileURLSigner
}

func NewDifyWorkflowAppRepo(
	apps app.DifyAppRepo,
	settings DifyPublicFileURLSettings,
) (biz.WorkflowAppMetadataRepo, error) {
	fileURLSigner, err := newDifyPublicFileURLSigner(settings)
	if err != nil {
		return nil, err
	}
	return &difyWorkflowAppRepo{apps: apps, fileURLSigner: fileURLSigner}, nil
}

func (r *difyWorkflowAppRepo) Get(
	ctx context.Context,
	tenantID, appID uuid.UUID,
) (*biz.WorkflowAppMetadata, error) {
	difyApp, err := r.apps.Get(ctx, tenantID, appID)
	if errors.Is(err, app.ErrAppNotFound) {
		return nil, biz.ErrAppNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get dify workflow app: %w", err)
	}
	iconURL, err := r.fileURLSigner.iconURL(difyApp.IconType, difyApp.Icon)
	if err != nil {
		return nil, fmt.Errorf("build dify workflow app icon URL: %w", err)
	}
	return &biz.WorkflowAppMetadata{
		Name:           difyApp.Name,
		Mode:           difyApp.Mode,
		Icon:           difyApp.Icon,
		IconBackground: difyApp.IconBackground,
		IconType:       difyApp.IconType,
		IconURL:        iconURL,
	}, nil
}

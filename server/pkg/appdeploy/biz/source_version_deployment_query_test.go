package biz

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/app"
)

type sourceVersionDeploymentAppRepo struct {
	app.DifyAppRepo

	normalApp *app.NormalApp
	err       error
}

func (r sourceVersionDeploymentAppRepo) GetNormalByID(context.Context, uuid.UUID) (*app.NormalApp, error) {
	return r.normalApp, r.err
}

type sourceVersionDeploymentReader struct {
	DeploymentRepo
	err error
}

func (r *sourceVersionDeploymentReader) ListServingBySourceVersions(
	_ context.Context,
	tenantID, appID uuid.UUID,
	ids []uuid.UUID,
) ([]SourceVersionDeployment, error) {
	return nil, r.err
}

func TestSourceVersionDeploymentQueryUsecaseRejectsNonWorkflowApp(t *testing.T) {
	for _, mode := range []string{"chat", "agent-chat"} {
		t.Run(mode, func(t *testing.T) {
			usecase := NewSourceVersionDeploymentQueryUsecase(sourceVersionDeploymentAppRepo{normalApp: &app.NormalApp{
				TenantID: uuid.New(),
				Mode:     mode,
			}}, &sourceVersionDeploymentReader{})

			_, err := usecase.ListServingBySourceVersions(t.Context(), uuid.New(), []uuid.UUID{uuid.New()})

			require.ErrorIs(t, err, ErrAppModeUnsupported)
		})
	}
}

func TestSourceVersionDeploymentQueryUsecaseRejectsMissingApp(t *testing.T) {
	usecase := NewSourceVersionDeploymentQueryUsecase(sourceVersionDeploymentAppRepo{err: app.ErrAppNotFound}, &sourceVersionDeploymentReader{})

	_, err := usecase.ListServingBySourceVersions(t.Context(), uuid.New(), []uuid.UUID{uuid.New()})

	require.ErrorIs(t, err, ErrAppNotFound)
}

func TestSourceVersionDeploymentQueryUsecaseRejectsInvalidSourceVersionIDs(t *testing.T) {
	usecase := NewSourceVersionDeploymentQueryUsecase(sourceVersionDeploymentAppRepo{}, &sourceVersionDeploymentReader{})

	_, err := usecase.ListServingBySourceVersions(t.Context(), uuid.New(), []uuid.UUID{uuid.New(), uuid.Nil})

	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestSourceVersionDeploymentQueryUsecasePropagatesAppLookupError(t *testing.T) {
	want := errors.New("dify unavailable")
	usecase := NewSourceVersionDeploymentQueryUsecase(sourceVersionDeploymentAppRepo{err: want}, &sourceVersionDeploymentReader{})

	_, err := usecase.ListServingBySourceVersions(t.Context(), uuid.New(), []uuid.UUID{uuid.New()})

	require.ErrorIs(t, err, want)
}

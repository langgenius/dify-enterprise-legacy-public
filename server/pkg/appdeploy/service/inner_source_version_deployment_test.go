package service

import (
	"context"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type innerSourceVersionDeploymentAppRepo struct {
	app.DifyAppRepo

	normalApp *app.NormalApp
}

func (r innerSourceVersionDeploymentAppRepo) GetNormalByID(context.Context, uuid.UUID) (*app.NormalApp, error) {
	return r.normalApp, nil
}

type innerSourceVersionDeployments struct {
	biz.DeploymentRepo
	items []biz.SourceVersionDeployment
}

func (r innerSourceVersionDeployments) ListServingBySourceVersions(
	context.Context,
	uuid.UUID,
	uuid.UUID,
	[]uuid.UUID,
) ([]biz.SourceVersionDeployment, error) {
	return r.items, nil
}

func TestInnerSourceVersionDeploymentServiceReturnsEveryRequestedSourceVersion(t *testing.T) {
	tenantID, appID := uuid.New(), uuid.New()
	firstSourceVersionID, secondSourceVersionID := uuid.New(), uuid.New()
	environmentID := uuid.New()
	service := NewInnerSourceVersionDeploymentService(biz.NewSourceVersionDeploymentQueryUsecase(
		innerSourceVersionDeploymentAppRepo{normalApp: &app.NormalApp{
			TenantID: tenantID,
			Mode:     "workflow",
		}},
		innerSourceVersionDeployments{items: []biz.SourceVersionDeployment{
			{
				SourceVersionID: firstSourceVersionID,
				Environments: []biz.SourceVersionDeploymentEnvironment{{
					ID:   environmentID,
					Name: "Production",
				}},
			},
			{SourceVersionID: secondSourceVersionID},
		}},
	))

	response, err := service.BatchGetSourceVersionDeployments(t.Context(), &v1.BatchGetSourceVersionDeploymentsRequest{
		AppId:            appID.String(),
		SourceVersionIds: []string{firstSourceVersionID.String(), secondSourceVersionID.String()},
	})

	require.NoError(t, err)
	require.Len(t, response.Items, 2)
	require.Equal(t, firstSourceVersionID.String(), response.Items[0].SourceVersionId)
	require.Equal(t, []*v1.SourceVersionDeploymentEnvironment{{Id: environmentID.String(), Name: "Production"}}, response.Items[0].Environments)
	require.Equal(t, secondSourceVersionID.String(), response.Items[1].SourceVersionId)
	require.Empty(t, response.Items[1].Environments)
}

func TestInnerSourceVersionDeploymentServiceRejectsDuplicateSourceVersionIDs(t *testing.T) {
	service := NewInnerSourceVersionDeploymentService(nil)
	appID, sourceVersionID := uuid.New(), uuid.New()

	_, err := service.BatchGetSourceVersionDeployments(t.Context(), &v1.BatchGetSourceVersionDeploymentsRequest{
		AppId:            appID.String(),
		SourceVersionIds: []string{sourceVersionID.String(), sourceVersionID.String()},
	})

	require.Equal(t, 400, errors.Code(err))
	require.Equal(t, v1.ErrorReason_APPDEPLOY_INVALID_SOURCE_VERSION_ID.String(), errors.Reason(err))
}

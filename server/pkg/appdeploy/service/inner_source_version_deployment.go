package service

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type InnerSourceVersionDeploymentService struct {
	v1.UnimplementedInnerSourceVersionDeploymentServiceServer

	deployments *biz.SourceVersionDeploymentQueryUsecase
}

var _ v1.InnerSourceVersionDeploymentServiceServer = (*InnerSourceVersionDeploymentService)(nil)

func NewInnerSourceVersionDeploymentService(deployments *biz.SourceVersionDeploymentQueryUsecase) *InnerSourceVersionDeploymentService {
	return &InnerSourceVersionDeploymentService{deployments: deployments}
}

func (s *InnerSourceVersionDeploymentService) BatchGetSourceVersionDeployments(
	ctx context.Context,
	req *v1.BatchGetSourceVersionDeploymentsRequest,
) (*v1.BatchGetSourceVersionDeploymentsResponse, error) {
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String())
	if err != nil {
		return nil, err
	}
	sourceVersionIDs, err := parseUniqueSourceVersionIDs(req.GetSourceVersionIds())
	if err != nil {
		return nil, err
	}
	items, err := s.deployments.ListServingBySourceVersions(ctx, appID, sourceVersionIDs)
	if err != nil {
		return nil, mapError(err)
	}
	response := &v1.BatchGetSourceVersionDeploymentsResponse{
		Items: make([]*v1.SourceVersionDeployment, 0, len(items)),
	}
	for _, item := range items {
		entry := &v1.SourceVersionDeployment{
			SourceVersionId: item.SourceVersionID.String(),
			Environments:    make([]*v1.SourceVersionDeploymentEnvironment, 0, len(item.Environments)),
		}
		for _, environment := range item.Environments {
			entry.Environments = append(entry.Environments, &v1.SourceVersionDeploymentEnvironment{
				Id:   environment.ID.String(),
				Name: environment.Name,
			})
		}
		response.Items = append(response.Items, entry)
	}
	return response, nil
}

func parseUniqueSourceVersionIDs(raw []string) ([]uuid.UUID, error) {
	if len(raw) == 0 || len(raw) > biz.MaxSourceVersionDeploymentBatchSize {
		return nil, errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_SOURCE_VERSION_ID.String(), "invalid source version ids")
	}
	ids := make([]uuid.UUID, 0, len(raw))
	seen := make(map[uuid.UUID]struct{}, len(raw))
	for _, value := range raw {
		id, err := parseUUID(value, v1.ErrorReason_APPDEPLOY_INVALID_SOURCE_VERSION_ID.String())
		if err != nil {
			return nil, err
		}
		if _, ok := seen[id]; ok {
			return nil, errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_SOURCE_VERSION_ID.String(), "source version ids must be unique")
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

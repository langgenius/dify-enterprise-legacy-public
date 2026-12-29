package service

import (
	"context"
	"time"

	"github.com/go-kratos/kratos/v3/errors"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func (s *DashboardEnvironmentService) GetEnvironmentActivity(
	ctx context.Context,
	req *v1.GetEnvironmentActivityRequest,
) (*v1.GetEnvironmentActivityResponse, error) {
	environmentIDs, err := parseUUIDs(req.GetEnvironmentIds())
	if err != nil {
		return nil, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String(),
			"invalid environment_ids",
		)
	}
	until := time.Now().UTC()
	activity, err := s.environmentActivity.List(ctx, biz.EnvironmentActivityQuery{
		EnvironmentIDs: environmentIDs,
		Since:          until.Add(-biz.RecentActivityWindow),
		Until:          until,
	})
	if err != nil {
		return nil, mapError(err)
	}
	data := make([]*v1.EnvironmentActivity, 0, len(activity))
	for _, item := range activity {
		data = append(data, &v1.EnvironmentActivity{
			EnvironmentId:         item.EnvironmentID.String(),
			InvocationCount:       item.InvocationCount,
			FailedInvocationCount: item.FailedInvocationCount,
			FailedDeploymentCount: item.FailedDeploymentCount,
			DeployedAppCount:      item.DeployedAppCount,
		})
	}
	return &v1.GetEnvironmentActivityResponse{Data: data}, nil
}

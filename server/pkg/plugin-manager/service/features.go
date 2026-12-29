package service

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"google.golang.org/protobuf/types/known/emptypb"
)

type FeaturesService struct {
	v1.UnimplementedFeaturesServer
	env  *common.Environment
	data *conf.Data
}

func NewFeaturesService(env *common.Environment, data *conf.Data) *FeaturesService {
	return &FeaturesService{
		env:  env,
		data: data,
	}
}

func (s *FeaturesService) ListFeatures(ctx context.Context, req *emptypb.Empty) (*v1.ListFeaturesReply, error) {
	return &v1.ListFeaturesReply{
		Serverless: &v1.FeatureItem{
			Enabled: s.env.K8S.Enabled,
		},
		Metrics: &v1.FeatureItem{
			Enabled: s.data.Metrics.Source != common.MetricsSourceDisabled,
		},
		// env is only enabled on k8s currently
		Env: &v1.FeatureItem{
			Enabled: s.env.K8S.Enabled,
		},
	}, nil
}

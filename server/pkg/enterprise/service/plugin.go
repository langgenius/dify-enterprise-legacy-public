package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"google.golang.org/protobuf/types/known/emptypb"
)

type PluginService struct {
	v1.UnimplementedPluginServer
	uc *biz.PluginUsecase
}

var _ v1.PluginServer = (*PluginService)(nil)

func NewPluginService(uc *biz.PluginUsecase) *PluginService {
	return &PluginService{
		uc: uc,
	}
}

func convertPluginInstallationSettingsToV1(settings *sysconf.PluginInstallationSettings) *v1.PluginInstallationSettingsReply {
	return &v1.PluginInstallationSettingsReply{
		RestrictToMarketplaceOnly: settings.RestrictToMarketplaceOnly,
		PluginInstallationScope:   v1.PluginInstallationScope(settings.PluginInstallationScope),
	}
}

func (s *PluginService) GetPluginInstallationSettings(ctx context.Context, _ *emptypb.Empty) (*v1.PluginInstallationSettingsReply, error) {
	settings, err := s.uc.GetPluginInstallationSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings == nil {
		return nil, nil
	}
	return convertPluginInstallationSettingsToV1(settings), nil
}

func (s *PluginService) UpdatePluginInstallationSettings(ctx context.Context, request *v1.UpdatePluginInstallationSettingsRequest) (*v1.PluginInstallationSettingsReply, error) {
	settings, err := s.uc.UpdatePluginInstallationSettings(ctx, &sysconf.PluginInstallationSettings{
		RestrictToMarketplaceOnly: request.RestrictToMarketplaceOnly,
		PluginInstallationScope:   int32(request.PluginInstallationScope),
	})
	if err != nil {
		return nil, err
	}
	return convertPluginInstallationSettingsToV1(settings), nil
}

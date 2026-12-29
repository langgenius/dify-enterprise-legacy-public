package service

import (
	"context"
	"log/slog"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"google.golang.org/protobuf/types/known/emptypb"
)

type EnterpriseSystemService struct {
	v1.UnimplementedEnterpriseSystemServer
	suc    *biz.SysConfigUsecase
	logger *slog.Logger
}

func NewEnterpriseSystemService(suc *biz.SysConfigUsecase, logger *slog.Logger) *EnterpriseSystemService {
	return &EnterpriseSystemService{
		suc:    suc,
		logger: logger,
	}
}

func (s *EnterpriseSystemService) GetEnterpriseSystemUserSetting(ctx context.Context, _ *emptypb.Empty) (*v1.EnterpriseSystemUserSettingReply, error) {
	su, err := s.suc.GetAuthentication(ctx, true)
	if err != nil {
		return nil, err
	}

	ss, err := s.suc.GetSystemUserSetting(ctx)
	if err != nil {
		return nil, err
	}

	// ensure at least one login method is enabled
	if !ss.EnableEmailPasswordLogin && !su.DashboardSettings.SSOEnforced {
		err = s.suc.UpdateSystemUserSettingWithoutUser(ctx, &sysconf.SystemUserSetting{
			EnableEmailPasswordLogin: true,
			IsAllowRegister:          ss.IsAllowRegister,
		})
		if err != nil {
			return nil, err
		}
		ss.EnableEmailPasswordLogin = true
	}

	return &v1.EnterpriseSystemUserSettingReply{
		SsoEnforcedForSignin:         su.DashboardSettings.SSOEnforced,
		SsoEnforcedForSigninProtocol: su.DashboardSettings.SSOIdPProvider.Protocol,
		EnableEmailPasswordLogin:     ss.EnableEmailPasswordLogin,
	}, nil
}

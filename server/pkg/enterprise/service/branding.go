package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"google.golang.org/protobuf/types/known/emptypb"
)

type BrandingService struct {
	v1.UnimplementedEnterpriseBrandingServer
	uc          *biz.BrandingUsecase
	userUsecase *biz.UserUsecase
}

func NewBrandingService(uc *biz.BrandingUsecase, user_uc *biz.UserUsecase) *BrandingService {
	return &BrandingService{uc: uc, userUsecase: user_uc}
}

func (bc *BrandingService) GetBrandingInfo(cxt context.Context, _ *emptypb.Empty) (*v1.BrandingInfo, error) {
	info, err := bc.uc.GetBrandingInfo(cxt)
	if err != nil {
		return nil, err
	}
	return &v1.BrandingInfo{
		Enabled:          info.Enabled,
		ApplicationTitle: info.ApplicationTitle,
		LoginPageLogo:    info.LoginPageLogo,
		WorkspaceLogo:    info.WorkspaceLogo,
		Favicon:          info.Favicon,
	}, nil
}

func (bc *BrandingService) UpdateBrandingInfo(cxt context.Context, req *v1.UpdateBrandingInfoReq) (*v1.BrandingInfo, error) {
	currentUser, err := bc.userUsecase.CurrentUser(cxt)
	if err != nil {
		return nil, err
	}

	info, err := bc.uc.UpdateBrandingInfo(cxt, &biz.UpdateBrandingInfoReq{
		Enabled:          req.Enabled,
		ApplicationTitle: req.ApplicationTitle,
		LoginPageLogo:    req.LoginPageLogo,
		WorkspaceLogo:    req.WorkspaceLogo,
		Favicon:          req.Favicon,
	}, currentUser.ID)
	if err != nil {
		return nil, err
	}
	return &v1.BrandingInfo{
		Enabled:          info.Enabled,
		ApplicationTitle: info.ApplicationTitle,
		LoginPageLogo:    info.LoginPageLogo,
		WorkspaceLogo:    info.WorkspaceLogo,
		Favicon:          info.Favicon,
	}, nil
}

package biz

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

type UpdateBrandingInfoReq struct {
	Enabled          *bool
	ApplicationTitle *string
	LoginPageLogo    *string
	WorkspaceLogo    *string
	Favicon          *string
}

type BrandingUsecase struct {
	repo   sysconf.SysConfigRepo
	logger *slog.Logger
}

const (

	// 100KB in bytes limit for image base64 size.
	MAX_IMAGE_BASE64_SIZE = 100 * 1024
	// 50 characters limit for application title.
	MAX_APPLICATION_TITLE_LENGTH = 50
)

func NewBrandingUsecase(repo sysconf.SysConfigRepo, logger *slog.Logger) *BrandingUsecase {
	return &BrandingUsecase{repo: repo, logger: logger}
}

func (uc *BrandingUsecase) GetBrandingInfo(ctx context.Context) (*sysconf.BrandingInfo, error) {
	return uc.getBrandingInfo(ctx)
}

func (uc *BrandingUsecase) UpdateBrandingInfo(ctx context.Context, req *UpdateBrandingInfoReq, userId string) (*sysconf.BrandingInfo, error) {
	brandingInfo, err := uc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}

	if req.Favicon == nil || req.LoginPageLogo == nil || req.WorkspaceLogo == nil || req.ApplicationTitle == nil {
		return nil, errors.ErrorFullBrandingInfoRequired
	}

	// Update branding info
	brandingInfo.Enabled = true
	if req.Favicon != nil {
		if err := uc.isValidImageSize(req.Favicon); err != nil {
			return nil, err
		}
		brandingInfo.Favicon = *req.Favicon
	}
	if req.LoginPageLogo != nil {
		if err := uc.isValidImageSize(req.LoginPageLogo); err != nil {
			return nil, err
		}
		brandingInfo.LoginPageLogo = *req.LoginPageLogo
	}
	if req.WorkspaceLogo != nil {
		if err := uc.isValidImageSize(req.WorkspaceLogo); err != nil {
			return nil, err
		}
		brandingInfo.WorkspaceLogo = *req.WorkspaceLogo
	}
	if req.ApplicationTitle != nil {
		if err := uc.isValidApplicationTitleLength(*req.ApplicationTitle); err != nil {
			return nil, err
		}
		brandingInfo.ApplicationTitle = *req.ApplicationTitle
	}

	// Save branding info
	err = sysconf.Set(ctx, uc.repo, sysconf.BRANDING_INFO, brandingInfo)
	if err != nil {
		return nil, err
	}

	return brandingInfo, nil
}

func (uc *BrandingUsecase) getBrandingInfo(ctx context.Context) (*sysconf.BrandingInfo, error) {
	brandingInfo, err := sysconf.GetOrDefault(ctx, uc.repo, sysconf.BRANDING_INFO)
	if err != nil {
		return nil, err
	}
	return brandingInfo, nil
}

func (uc *BrandingUsecase) isValidImageSize(imageBase64 *string) error {
	if imageBase64 != nil && len(*imageBase64) > MAX_IMAGE_BASE64_SIZE {
		return errors.ErrorBrandingImageSizeExceeded
	}
	return nil
}

func (uc *BrandingUsecase) isValidApplicationTitleLength(title string) error {
	if len(title) > MAX_APPLICATION_TITLE_LENGTH {
		return errors.ErrorBrandingTitleTooLong
	}
	return nil
}

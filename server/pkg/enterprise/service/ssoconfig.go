package service

import (
	"context"
	"strings"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type SSOService struct {
	v1.UnimplementedEnterpriseSSOServer
	uc  *biz.SSOUsecase
	suc *biz.SysConfigUsecase
	lic *biz.LicenseUsecase
	buc *biz.BrandingUsecase
	wuc *biz.WebAppUsecase
	puc *biz.PluginUsecase
}

func convertBizSSOSetringsToV1(s *sysconf.SSOSettings) *v1.SSOSettings {
	return &v1.SSOSettings{
		SsoEnforced:    s.SSOEnforced,
		SessionTimeout: int32(s.SessionTimeout),
		SsoIdpProvider: &v1.SSOIdPProvider{
			Protocol: s.SSOIdPProvider.Protocol,
			Provider: s.SSOIdPProvider.Provider,
			SamlConfig: &v1.SAMLConfig{
				IdpSsoUrl:   s.SSOIdPProvider.SAMLConfig.IdPSSOUrl,
				Certificate: s.SSOIdPProvider.SAMLConfig.Certificate,
			},
			OidcConfig: &v1.OIDCConfig{
				IssuerUrl:    s.SSOIdPProvider.OIDCConfig.IssuerUrl,
				ClientId:     s.SSOIdPProvider.OIDCConfig.ClientID,
				ClientSecret: s.SSOIdPProvider.OIDCConfig.ClientSecret,
				EnablePkce:   s.SSOIdPProvider.OIDCConfig.EnablePKCE,
			},
			Oauth2Config: &v1.OAuth2Config{
				ClientId:     s.SSOIdPProvider.OAuth2Config.ClientID,
				ClientSecret: s.SSOIdPProvider.OAuth2Config.ClientSecret, AuthUrl: s.SSOIdPProvider.OAuth2Config.AuthUrl,
				TokenUrl:    s.SSOIdPProvider.OAuth2Config.TokenUrl,
				UserinfoUrl: s.SSOIdPProvider.OAuth2Config.UserInfoUrl,
				Scopes:      s.SSOIdPProvider.OAuth2Config.Scopes,
				EnablePkce:  s.SSOIdPProvider.OAuth2Config.EnablePKCE,
			},
		},
	}
}

func NewSSOService(puc *biz.PluginUsecase, wuc *biz.WebAppUsecase, uc *biz.SSOUsecase, suc *biz.SysConfigUsecase, lic *biz.LicenseUsecase, buc *biz.BrandingUsecase) *SSOService {
	return &SSOService{
		uc:  uc,
		suc: suc,
		lic: lic,
		buc: buc,
		wuc: wuc,
		puc: puc,
	}
}

func (s *SSOService) GetAuthSettings(ctx context.Context, _ *emptypb.Empty) (*v1.AuthSettingsReply, error) {
	resp, err := s.suc.GetAuthentication(ctx, true)
	if err != nil {
		return nil, err
	}
	return &v1.AuthSettingsReply{
		UserSsoSettings:                convertBizSSOSetringsToV1(resp.WorkspaceSettings),
		WebSsoSettings:                 convertBizSSOSetringsToV1(resp.WebSettings),
		DashboardSsoSettings:           convertBizSSOSetringsToV1(resp.DashboardSettings),
		UserSsoSamlAcsUrl:              resp.UserSSOSamlAcsUrl,
		UserSsoOidcCallbackUrl:         resp.UserSSOOidcCallbackUrl,
		UserSsoOauth2CallbackUrl:       resp.UserSSOOauth2CallbackUrl,
		WebSsoSamlAcsUrl:               resp.WebSSOSamlAcsUrl,
		WebSsoOidcCallbackUrl:          resp.WebSSOOidcCallbackUrl,
		WebSsoOauth2CallbackUrl:        resp.WebSSOOauth2CallbackUrl,
		WebSsoMembersSamlAcsUrl:        resp.WebSSOMembersSamlAcsUrl,
		WebSsoMembersOidcCallbackUrl:   resp.WebSSOMembersOidcCallbackUrl,
		WebSsoMembersOauth2CallbackUrl: resp.WebSSOMembersOauth2CallbackUrl,
		DashboardSsoSamlAcsUrl:         resp.DashboardSsoSamlAcsUrl,
		DashboardSsoOidcCallbackUrl:    resp.DashboardSsoOidcCallbackUrl,
		DashboardSsoOauth2CallbackUrl:  resp.DashboardSsoOauth2CallbackUrl,
	}, nil
}

func (s *SSOService) UpdateAuthSettings(ctx context.Context, req *v1.AuthSettingsReq) (*v1.AuthSettingsReply, error) {
	err := s.suc.UpdateAuthentication(ctx, req.SsoType, &sysconf.SSOSettings{
		SSOEnforced:    req.SsoSettings.SsoEnforced,
		SessionTimeout: int(req.SsoSettings.SessionTimeout),
		SSOIdPProvider: sysconf.SSOIdPProvider{
			Protocol: req.SsoSettings.SsoIdpProvider.Protocol,
			Provider: req.SsoSettings.SsoIdpProvider.Provider,
			SAMLConfig: sysconf.SAMLConfig{
				IdPSSOUrl:   req.SsoSettings.SsoIdpProvider.SamlConfig.IdpSsoUrl,
				Certificate: req.SsoSettings.SsoIdpProvider.SamlConfig.Certificate,
			},
			OIDCConfig: sysconf.OIDCConfig{
				IssuerUrl:    req.SsoSettings.SsoIdpProvider.OidcConfig.IssuerUrl,
				ClientID:     req.SsoSettings.SsoIdpProvider.OidcConfig.ClientId,
				ClientSecret: req.SsoSettings.SsoIdpProvider.OidcConfig.ClientSecret,
				EnablePKCE:   req.SsoSettings.SsoIdpProvider.OidcConfig.EnablePkce,
			},
			OAuth2Config: sysconf.OAuth2Config{
				ClientID:     req.SsoSettings.SsoIdpProvider.Oauth2Config.ClientId,
				ClientSecret: req.SsoSettings.SsoIdpProvider.Oauth2Config.ClientSecret,
				AuthUrl:      req.SsoSettings.SsoIdpProvider.Oauth2Config.AuthUrl,
				TokenUrl:     req.SsoSettings.SsoIdpProvider.Oauth2Config.TokenUrl,
				UserInfoUrl:  req.SsoSettings.SsoIdpProvider.Oauth2Config.UserinfoUrl,
				Scopes:       req.SsoSettings.SsoIdpProvider.Oauth2Config.Scopes,
				EnablePKCE:   req.SsoSettings.SsoIdpProvider.Oauth2Config.EnablePkce,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	return &v1.AuthSettingsReply{}, nil
}

func (s *SSOService) DeleteAuthSettings(ctx context.Context, req *v1.AuthSettingsReq) (*v1.AuthSettingsReply, error) {
	err := s.suc.DeleteAuthentication(ctx, req.SsoType)
	if err != nil {
		return nil, err
	}
	return nil, err
}

func (s *SSOService) GetLoginTypes(ctx context.Context, _ *emptypb.Empty) (*v1.LoginTypesReply, error) {
	lt, err := s.suc.GetLoginTypes(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.LoginTypesReply{
		EnabledEmailCodeLogin:    lt.EnableEmailCodeLogin,
		EnableEmailPasswordLogin: lt.EnableEmailPasswordLogin,
		IsAllowRegister:          lt.IsAllowRegister,
		IsAllowCreateWorkspace:   lt.IsAllowCreateWorkspace,
	}, nil
}

func (s *SSOService) UpdateLoginTypes(ctx context.Context, req *v1.LoginTypesReq) (*v1.LoginTypesReply, error) {
	err := s.suc.UpdateLoginTypes(ctx, &sysconf.LoginTypes{
		EnableEmailCodeLogin:     req.EnabledEmailCodeLogin,
		EnableEmailPasswordLogin: req.EnableEmailPasswordLogin,
		IsAllowRegister:          req.IsAllowRegister,
		IsAllowCreateWorkspace:   req.IsAllowCreateWorkspace,
	})
	if err != nil {
		return nil, err
	}
	return &v1.LoginTypesReply{
		EnabledEmailCodeLogin:    req.EnabledEmailCodeLogin,
		EnableEmailPasswordLogin: req.EnableEmailPasswordLogin,
		IsAllowRegister:          req.IsAllowRegister,
		IsAllowCreateWorkspace:   req.IsAllowCreateWorkspace,
	}, nil
}

func (s *SSOService) GetSystemUserSetting(ctx context.Context, _ *emptypb.Empty) (*v1.SystemUserSettingReply, error) {
	su, err := s.suc.GetSystemUserSetting(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.SystemUserSettingReply{
		IsAllowRegister:          su.IsAllowRegister,
		EnableEmailPasswordLogin: su.EnableEmailPasswordLogin,
	}, nil
}

func (s *SSOService) UpdateSystemUserSetting(ctx context.Context, req *v1.SystemUserSettingReq) (*v1.SystemUserSettingReply, error) {
	err := s.suc.UpdateSystemUserSetting(ctx, &sysconf.SystemUserSetting{
		IsAllowRegister:          req.IsAllowRegister,
		EnableEmailPasswordLogin: req.EnableEmailPasswordLogin,
	})
	if err != nil {
		return nil, err
	}
	return &v1.SystemUserSettingReply{
		IsAllowRegister:          req.IsAllowRegister,
		EnableEmailPasswordLogin: req.EnableEmailPasswordLogin,
	}, nil
}

func (s *SSOService) GetAppSSOSettings(ctx context.Context, req *v1.AppSSOSettingGetReq) (*v1.AppSSOSettingsReply, error) {
	sc, err := s.uc.Get(ctx, req.AppId)
	if err != nil {
		return nil, err
	}
	return &v1.AppSSOSettingsReply{
		AppId:   sc.AppID,
		Enabled: sc.SSOEnabled,
	}, nil
}

func (s *SSOService) UpdateAppSSOSettings(ctx context.Context, req *v1.AppSSOSettingsReq) (*v1.AppSSOSettingsReply, error) {
	err := s.uc.UpdateSSOSetting(ctx, &biz.AppSSOConfig{
		AppID:      req.AppId,
		SSOEnabled: req.Enabled,
	})
	if err != nil {
		return nil, err
	}
	return &v1.AppSSOSettingsReply{
		AppId:   req.AppId,
		Enabled: req.Enabled,
	}, nil
}

func (s *SSOService) SSOSettings(ctx context.Context, req *v1.SSOSettingsReq) (*v1.SSOSettingsReply, error) {
	var err error
	appID := req.Appid
	if req.AppCode != "" {
		appID, err = s.uc.GetAppIDByAppCode(ctx, req.AppCode)
		if err != nil {
			return nil, err
		}
	}
	ss, err := s.uc.AppSSOStatus(ctx, appID)
	if err != nil {
		return nil, err
	}
	return &v1.SSOSettingsReply{
		Enabled: ss.SSOEnabled,
	}, nil
}

func (s *SSOService) Info(ctx context.Context, _ *emptypb.Empty) (*v1.InfoConfigReply, error) {
	sysConfig, err := s.suc.GetAuthentication(ctx, true)
	if err != nil {
		return nil, err
	}

	lt, err := s.suc.GetLoginTypes(ctx)
	if err != nil {
		return nil, err
	}
	licStatus, err := s.lic.LicenseCurrentStatus()
	if err != nil {
		return nil, err
	}
	// The over-limit state is enterprise-internal and unknown to the dify
	// consumer of this endpoint (its LicenseStatus enum would reject the string).
	// Surface it as "expired" so dify blocks non-admin access with a mechanism it
	// already has; the real over-limit status is served on the dashboard's own
	// GetLicenseStatus RPC.
	infoStatus := licStatus
	if infoStatus == sysconf.LicenseStatusOverLimit {
		infoStatus = sysconf.LicenseStatusExpired
	}
	lic, err := s.lic.GetLicense(ctx)
	if err != nil {
		return nil, err
	}
	branding, err := s.buc.GetBrandingInfo(ctx)
	if err != nil {
		return nil, err
	}
	webapp, err := s.wuc.GetSystemWebAppSetting(ctx)
	if err != nil {
		return nil, err
	}
	workspaceQuota, err := s.lic.GetWorkspaceQuota(ctx)
	if err != nil {
		return nil, err
	}
	seatQuota, err := s.lic.GetLicensedSeatQuota(ctx)
	if err != nil {
		return nil, err
	}
	pluginSettings, err := s.puc.GetPluginInstallationSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.InfoConfigReply{
		SSOEnforcedForSignin:         sysConfig.WorkspaceSettings.SSOEnforced,
		SSOEnforcedForWeb:            sysConfig.WebSettings.SSOEnforced,
		EnableEmailCodeLogin:         lt.EnableEmailCodeLogin,
		EnableEmailPasswordLogin:     lt.EnableEmailPasswordLogin,
		IsAllowRegister:              lt.IsAllowRegister,
		IsAllowCreateWorkspace:       lt.IsAllowCreateWorkspace,
		SSOEnforcedForSigninProtocol: sysConfig.WorkspaceSettings.SSOIdPProvider.Protocol,
		SSOEnforcedForWebProtocol:    sysConfig.WebSettings.SSOIdPProvider.Protocol,
		Branding: &v1.BrandingInfo{
			Enabled:          branding.Enabled,
			ApplicationTitle: branding.ApplicationTitle,
			LoginPageLogo:    branding.LoginPageLogo,
			WorkspaceLogo:    branding.WorkspaceLogo,
			Favicon:          branding.Favicon,
		},
		WebAppAuth: &v1.WebAppAuthInfo{
			AllowSso:                webapp.AllowSSO,
			AllowEmailCodeLogin:     webapp.AllowEmailCodeLogin,
			AllowEmailPasswordLogin: webapp.AllowEmailPasswordLogin,
		},
		License: &v1.LicenseStatus{
			Status:    string(infoStatus),
			ExpiredAt: lic.ExpireAt.Format(time.RFC3339),
			Workspaces: &v1.ResourceQuota{
				Used:    int32(workspaceQuota.Used),
				Limit:   int32(workspaceQuota.Limit),
				Enabled: workspaceQuota.Enabled,
			},
			LicensedSeats: &v1.ResourceQuota{
				Used:    int32(seatQuota.Used),
				Limit:   int32(seatQuota.Limit),
				Enabled: seatQuota.Enabled,
			},
		},
		PluginInstallationPermission: &v1.PluginInstallationPermissionInfo{
			PluginInstallationScope: ConvertPluginInstallationScope(
				v1.PluginInstallationScope(pluginSettings.PluginInstallationScope).String(),
			),
			RestrictToMarketplaceOnly: pluginSettings.RestrictToMarketplaceOnly,
		},
	}, nil
}

func (s *SSOService) InnerGetAppSSOLastUpdateTime(ctx context.Context, _ *emptypb.Empty) (*timestamppb.Timestamp, error) {
	ret, err := s.uc.GetAppSSOLastUpdateAt(ctx)
	if err != nil {
		return nil, err
	}
	return &timestamppb.Timestamp{
		Seconds: ret.Unix(),
		Nanos:   int32(ret.Nanosecond()),
	}, nil
}

func (s *SSOService) InnerGetWorkspaceSSOLastUpdateTime(ctx context.Context, _ *emptypb.Empty) (*timestamppb.Timestamp, error) {
	ret, err := s.uc.GetWorkspaceSSOLastUpdateAt(ctx)
	if err != nil {
		return nil, err
	}
	return &timestamppb.Timestamp{
		Seconds: ret.Unix(),
		Nanos:   int32(ret.Nanosecond()),
	}, nil
}

func ConvertPluginInstallationScope(constant string) string {
	const prefix = "PLUGIN_INSTALLATION_SCOPE_"
	withoutPrefix := strings.TrimPrefix(constant, prefix)
	return strings.ToLower(withoutPrefix)
}

func (s *SSOService) WorkspaceInfo(ctx context.Context, req *v1.WorkspaceInfoReq) (*v1.WorkspaceInfoReply, error) {
	workspaceMemberQuota, err := s.lic.GetWorkspaceMemberQuota(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}
	return &v1.WorkspaceInfoReply{
		WorkspaceMembers: &v1.ResourceQuota{
			Used:    int32(workspaceMemberQuota.Used),
			Limit:   int32(workspaceMemberQuota.Limit),
			Enabled: workspaceMemberQuota.Enabled,
		},
	}, nil
}

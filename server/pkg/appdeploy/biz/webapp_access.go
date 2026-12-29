package biz

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

// servedAccessModes must stay in step with authorize: a mode served here without
// its own authorize case is accepted and persisted, then denies every request.
var servedAccessModes = []access.Mode{
	access.ModePublic,
	access.ModePrivate,
	access.ModePrivateAll,
	access.ModeSSOVerified,
}

var errWebAppAccessDenied = errors.New("webapp route: access denied")

type WebAppMembershipReader interface {
	IsActiveTenantMember(ctx context.Context, tenantID, accountID uuid.UUID) (bool, error)
	IsAccountInAnyGroup(ctx context.Context, accountID uuid.UUID, groupIDs []uuid.UUID) (bool, error)
}

// WebAppAccess is one visitor's answer for one app. Claims is non-nil exactly
// when Decision is Allow or AccessDenied.
type WebAppAccess struct {
	Setting  *EnvironmentWebAppSetting
	Claims   *WebAppPassportClaims
	Decision apprunnerroute.WebAppDecision
}

func (a *WebAppAccess) subject() (runSubject, error) {
	if a.Decision != apprunnerroute.WebAppAllow {
		return runSubject{}, ErrInvalidArgument
	}
	return newSubject(a.Setting.EnvironmentID, RunPrincipal{
		Type:        RunPrincipalWebAppEndUser,
		EndUserID:   a.Claims.EndUserID.String(),
		IsAnonymous: a.Claims.Anonymous(),
	})
}

type WebAppLoginStatus struct {
	LoggedIn    bool
	AppLoggedIn bool
}

type WebAppVisitorCredentials struct {
	DifyLoginToken string
	Passport       string
}

type IssuedWebAppPassport struct {
	Token    string
	Decision apprunnerroute.WebAppDecision
}

type WebAppAccessUsecase struct {
	settings   EnvironmentWebAppSettingRepo
	passports  *WebAppPassportUsecase
	membership WebAppMembershipReader
}

func NewWebAppAccessUsecase(
	settings EnvironmentWebAppSettingRepo,
	passports *WebAppPassportUsecase,
	membership WebAppMembershipReader,
) *WebAppAccessUsecase {
	return &WebAppAccessUsecase{settings: settings, passports: passports, membership: membership}
}

func (uc *WebAppAccessUsecase) LoadSetting(ctx context.Context, appCode string) (*EnvironmentWebAppSetting, error) {
	return uc.settings.GetByAppCode(ctx, appCode)
}

func (uc *WebAppAccessUsecase) Authorize(ctx context.Context, appCode, passport string) (*WebAppAccess, error) {
	setting, err := uc.LoadSetting(ctx, appCode)
	if err != nil {
		return nil, err
	}
	return uc.authorizePassport(ctx, setting, passport)
}

func (uc *WebAppAccessUsecase) ResolveLoginStatus(
	ctx context.Context,
	appCode string,
	creds WebAppVisitorCredentials,
) (*WebAppLoginStatus, error) {
	setting, err := uc.LoadSetting(ctx, appCode)
	if err != nil {
		return nil, err
	}
	loggedIn := !setting.RequiresDifyLogin()
	if !loggedIn {
		_, err := uc.passports.verifyDifyLoginToken(creds.DifyLoginToken)
		loggedIn = err == nil
	}
	granted, err := uc.authorizePassport(ctx, setting, creds.Passport)
	if err != nil {
		return nil, err
	}
	return &WebAppLoginStatus{
		LoggedIn:    loggedIn,
		AppLoggedIn: granted.Decision == apprunnerroute.WebAppAllow,
	}, nil
}

func (uc *WebAppAccessUsecase) IssuePassport(
	ctx context.Context,
	setting *EnvironmentWebAppSetting,
	creds WebAppVisitorCredentials,
	userID string,
) (IssuedWebAppPassport, error) {
	if decision := webAppSettingDecision(setting); decision != apprunnerroute.WebAppAllow {
		return IssuedWebAppPassport{Decision: decision}, nil
	}

	var grant webAppPassportGrant
	var err error
	if setting.RequiresDifyLogin() {
		grant, err = uc.passports.grantFromDifyLoginToken(ctx, setting, creds.DifyLoginToken)
	} else {
		grant, err = uc.passports.grantPublic(ctx, setting, userID, creds.Passport)
	}
	if err != nil {
		if errors.Is(err, errWebAppPassportInvalid) || errors.Is(err, ErrWebAppEndUserNotFound) {
			return IssuedWebAppPassport{Decision: apprunnerroute.WebAppPassportInvalid}, nil
		}
		return IssuedWebAppPassport{}, err
	}
	if err := validateWebAppPassportIdentity(setting.Mode, &grant.claims); err != nil {
		return IssuedWebAppPassport{Decision: apprunnerroute.WebAppPassportInvalid}, nil
	}

	token, err := uc.passports.sign(grant)
	if err != nil {
		return IssuedWebAppPassport{}, err
	}
	return IssuedWebAppPassport{Token: token, Decision: apprunnerroute.WebAppAllow}, nil
}

func (uc *WebAppAccessUsecase) authorizePassport(
	ctx context.Context,
	setting *EnvironmentWebAppSetting,
	passport string,
) (*WebAppAccess, error) {
	if decision := webAppSettingDecision(setting); decision != apprunnerroute.WebAppAllow {
		return &WebAppAccess{Setting: setting, Decision: decision}, nil
	}
	claims, err := uc.passports.Verify(passport, setting.ID)
	if err != nil {
		return &WebAppAccess{Setting: setting, Decision: apprunnerroute.WebAppPassportInvalid}, nil
	}
	if err := uc.authorize(ctx, setting, claims); err != nil {
		if errors.Is(err, errWebAppAccessDenied) {
			return &WebAppAccess{Setting: setting, Claims: claims, Decision: apprunnerroute.WebAppAccessDenied}, nil
		}
		return nil, err
	}
	return &WebAppAccess{Setting: setting, Claims: claims, Decision: apprunnerroute.WebAppAllow}, nil
}

func (uc *WebAppAccessUsecase) authorize(
	ctx context.Context,
	setting *EnvironmentWebAppSetting,
	claims *WebAppPassportClaims,
) error {
	if err := validateWebAppPassportIdentity(setting.Mode, claims); err != nil {
		return err
	}
	switch setting.Mode {
	case access.ModePublic, access.ModeSSOVerified:
		return nil
	case access.ModePrivateAll, access.ModePrivate:
		accountID, err := accountIDFromWebAppClaims(claims)
		if err != nil {
			return err
		}
		active, err := uc.membership.IsActiveTenantMember(ctx, setting.TenantID, accountID)
		if err != nil {
			return err
		}
		if !active {
			return errWebAppAccessDenied
		}
		if setting.Mode == access.ModePrivateAll {
			return nil
		}
		accountIDs := make([]uuid.UUID, 0, len(setting.Subjects))
		groupIDs := make([]uuid.UUID, 0, len(setting.Subjects))
		for _, subject := range setting.Subjects {
			switch subject.SubjectType {
			case access.SubjectTypeAccount:
				accountIDs = append(accountIDs, subject.SubjectID)
			case access.SubjectTypeGroup:
				groupIDs = append(groupIDs, subject.SubjectID)
			}
		}
		if slices.Contains(accountIDs, accountID) {
			return nil
		}
		if len(groupIDs) > 0 {
			inGroup, err := uc.membership.IsAccountInAnyGroup(ctx, accountID, groupIDs)
			if err != nil {
				return err
			}
			if inGroup {
				return nil
			}
		}
		return errWebAppAccessDenied
	default:
		return errWebAppAccessDenied
	}
}

func validateWebAppPassportIdentity(mode access.Mode, claims *WebAppPassportClaims) error {
	switch mode {
	case access.ModePublic:
		if claims.AuthType == runtimeidentity.UserAuthTypePublic {
			return nil
		}
	case access.ModeSSOVerified:
		if claims.AuthType == runtimeidentity.UserAuthTypeExternal && claims.EndUserID != uuid.Nil {
			return nil
		}
	case access.ModePrivateAll, access.ModePrivate:
		_, err := accountIDFromWebAppClaims(claims)
		return err
	}
	return errWebAppAccessDenied
}

func webAppSettingDecision(setting *EnvironmentWebAppSetting) apprunnerroute.WebAppDecision {
	if !setting.Enabled {
		return apprunnerroute.WebAppDisabled
	}
	return apprunnerroute.WebAppAllow
}

func accountIDFromWebAppClaims(claims *WebAppPassportClaims) (uuid.UUID, error) {
	if claims.AuthType != runtimeidentity.UserAuthTypeInternal {
		return uuid.Nil, errWebAppAccessDenied
	}
	accountID, err := uuid.Parse(claims.AccountID)
	if err != nil {
		return uuid.Nil, errWebAppAccessDenied
	}
	return accountID, nil
}

package biz

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
)

type allowAllWebAppAuthorizer struct{}

func (allowAllWebAppAuthorizer) IsActiveTenantMember(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}

func (allowAllWebAppAuthorizer) IsAccountInAnyGroup(context.Context, uuid.UUID, []uuid.UUID) (bool, error) {
	return true, nil
}

func TestWebAppAccessUsecase_AuthorizeCoversEveryServedAccessMode(t *testing.T) {
	accountID := uuid.New()
	credentials := map[access.Mode]*WebAppPassportClaims{
		access.ModePublic:      {AuthType: runtimeidentity.UserAuthTypePublic, EndUserID: uuid.New()},
		access.ModePrivate:     {AuthType: runtimeidentity.UserAuthTypeInternal, EndUserID: uuid.New(), AccountID: accountID.String()},
		access.ModePrivateAll:  {AuthType: runtimeidentity.UserAuthTypeInternal, EndUserID: uuid.New(), AccountID: accountID.String()},
		access.ModeSSOVerified: {AuthType: runtimeidentity.UserAuthTypeExternal, EndUserID: uuid.New()},
	}
	uc := &WebAppAccessUsecase{membership: allowAllWebAppAuthorizer{}}

	for _, mode := range servedAccessModes {
		t.Run(mode.String(), func(t *testing.T) {
			claims, ok := credentials[mode]
			require.Truef(t, ok, "served access mode %q has no credentialed subject here; add one with its authorize case", mode)
			setting := &EnvironmentWebAppSetting{
				TenantID: uuid.New(),
				Mode:     mode,
				Subjects: []EnvironmentWebAppACL{{
					SubjectType: access.SubjectTypeAccount,
					SubjectID:   accountID,
				}},
			}

			err := uc.authorize(t.Context(), setting, claims)

			require.NoErrorf(t, err, "served access mode %q has no authorize case, so every request is denied", mode)
		})
	}
}

func TestWebAppAccessUsecase_AuthorizeSSOVerifiedRejectsNonExternalSubjects(t *testing.T) {
	setting := &EnvironmentWebAppSetting{TenantID: uuid.New(), Mode: access.ModeSSOVerified}
	// A nil authorizer panics if the mode consults tenant membership.
	uc := &WebAppAccessUsecase{}

	for _, tt := range []struct {
		name   string
		claims *WebAppPassportClaims
	}{
		{"public identity", &WebAppPassportClaims{AuthType: runtimeidentity.UserAuthTypePublic, EndUserID: uuid.New()}},
		{"internal identity", &WebAppPassportClaims{AuthType: runtimeidentity.UserAuthTypeInternal, EndUserID: uuid.New()}},
		{"blank external identity", &WebAppPassportClaims{AuthType: runtimeidentity.UserAuthTypeExternal}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.ErrorIs(t, uc.authorize(t.Context(), setting, tt.claims), errWebAppAccessDenied)
		})
	}
}

func TestWebAppAccessUsecase_AuthorizePublicRejectsAuthenticatedSubjects(t *testing.T) {
	setting := &EnvironmentWebAppSetting{TenantID: uuid.New(), Mode: access.ModePublic}
	uc := &WebAppAccessUsecase{}

	for _, authType := range []runtimeidentity.UserAuthType{runtimeidentity.UserAuthTypeInternal, runtimeidentity.UserAuthTypeExternal} {
		t.Run(string(authType), func(t *testing.T) {
			claims := &WebAppPassportClaims{AuthType: authType, EndUserID: uuid.New()}

			require.ErrorIs(t, uc.authorize(t.Context(), setting, claims), errWebAppAccessDenied)
		})
	}
}

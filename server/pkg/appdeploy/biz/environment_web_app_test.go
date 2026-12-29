package biz_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

type fakeEnvironmentWebAppACLLookup struct{}

func (fakeEnvironmentWebAppACLLookup) Lookup(_ context.Context, refs []biz.EnvironmentWebAppACLRef) ([]biz.ResolvedSubject, error) {
	subjects := make([]biz.ResolvedSubject, 0, len(refs))
	for _, ref := range refs {
		subjects = append(subjects, biz.ResolvedSubject{SubjectType: ref.SubjectType, SubjectID: ref.SubjectID})
	}
	return subjects, nil
}

type environmentWebAppSettingTestUsecase struct {
	*biz.EnvironmentWebAppSettingUsecase
	t            *testing.T
	environments biz.EnvironmentRepo
}

func newEnvironmentWebAppSettingUsecase(t *testing.T) (*environmentWebAppSettingTestUsecase, biz.EnvironmentWebAppSettingRepo) {
	t.Helper()
	d := newTestData(t)
	repo := data.NewEnvironmentWebAppSettingRepo(d.enterprise)
	environments := data.NewEnvironmentRepo(d.enterprise)
	return &environmentWebAppSettingTestUsecase{
		EnvironmentWebAppSettingUsecase: biz.NewEnvironmentWebAppSettingUsecase(repo, environments, fakeEnvironmentWebAppACLLookup{}),
		t:                               t,
		environments:                    environments,
	}, repo
}

func (uc *environmentWebAppSettingTestUsecase) seedEnvironment(ref biz.DeploymentRef) {
	_, err := uc.environments.Get(uc.t.Context(), ref.EnvironmentID)
	if err == nil {
		return
	}
	require.ErrorIs(uc.t, err, biz.ErrEnvironmentNotFound)
	environment := newTestEnvironment(ref.EnvironmentID, "web-app-setting", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(uc.t, uc.environments, environment, seedCPUQuota)
}

func (uc *environmentWebAppSettingTestUsecase) Put(ctx context.Context, cmd biz.PutEnvironmentWebAppSettingCmd) (*biz.EnvironmentWebAppSetting, error) {
	if cmd.Ref.Validate() == nil {
		uc.seedEnvironment(cmd.Ref)
	}
	return uc.EnvironmentWebAppSettingUsecase.Put(ctx, cmd)
}

func (uc *environmentWebAppSettingTestUsecase) SetEnabled(ctx context.Context, ref biz.DeploymentRef, enabled bool) (*biz.EnvironmentWebAppSetting, error) {
	if ref.Validate() == nil {
		uc.seedEnvironment(ref)
	}
	return uc.EnvironmentWebAppSettingUsecase.SetEnabled(ctx, ref, enabled)
}

func TestEnvironmentWebAppSettingUsecase_PutThenGet(t *testing.T) {
	uc, _ := newEnvironmentWebAppSettingUsecase(t)
	ctx := context.Background()

	appID := uuid.New()
	tenantID := uuid.New()
	envID := uuid.New()
	subjectID := uuid.New()

	put, err := uc.Put(ctx, biz.PutEnvironmentWebAppSettingCmd{
		Ref:  biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: envID},
		Mode: access.ModePrivate,
		Subjects: []biz.EnvironmentWebAppACLRef{
			{SubjectType: access.SubjectTypeAccount, SubjectID: subjectID},
		},
	})
	require.NoError(t, err)
	require.NotNil(t, put)

	got, err := uc.GetOrDefault(ctx, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: envID})
	require.NoError(t, err)
	assert.Equal(t, access.ModePrivate, got.Mode)
	assert.False(t, got.Enabled)
	require.Len(t, got.Subjects, 1)
	assert.Equal(t, access.SubjectTypeAccount, got.Subjects[0].SubjectType)
	assert.Equal(t, subjectID, got.Subjects[0].SubjectID)
	assert.Equal(t, got.ID, got.Subjects[0].WebAppSettingID)
}

func TestEnvironmentWebAppSettingUsecase_PutPreservesEnabled(t *testing.T) {
	uc, _ := newEnvironmentWebAppSettingUsecase(t)
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	setting, err := uc.SetEnabled(t.Context(), scope, true)
	require.NoError(t, err)
	require.True(t, setting.Enabled)

	setting, err = uc.Put(t.Context(), biz.PutEnvironmentWebAppSettingCmd{
		Ref:  scope,
		Mode: access.ModePublic,
	})
	require.NoError(t, err)
	require.True(t, setting.Enabled)

	got, err := uc.GetOrDefault(t.Context(), scope)
	require.NoError(t, err)
	require.True(t, got.Enabled)
	require.Equal(t, access.ModePublic, got.Mode)
}

func TestEnvironmentWebAppSettingUsecase_GetMissingReturnsDefaultPrivateAll(t *testing.T) {
	uc, repo := newEnvironmentWebAppSettingUsecase(t)
	ctx := context.Background()

	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}
	got, err := uc.GetOrDefault(ctx, scope)
	require.NoError(t, err)
	require.NotNil(t, got)

	assert.Equal(t, uuid.Nil, got.ID)
	assert.Equal(t, scope.AppID, got.AppID)
	assert.Equal(t, scope.EnvironmentID, got.EnvironmentID)
	assert.Equal(t, access.ModePrivateAll, got.Mode)
	assert.False(t, got.Enabled)
	assert.Empty(t, got.Subjects)

	_, err = repo.Get(ctx, scope)
	assert.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)
}

func TestEnvironmentWebAppSettingUsecase_Put_RejectsUnsupportedMode(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode access.Mode
	}{
		{"unknown value", access.Mode("bogus")},
		{"empty value", access.Mode("")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uc, _ := newEnvironmentWebAppSettingUsecase(t)
			_, err := uc.Put(context.Background(), biz.PutEnvironmentWebAppSettingCmd{
				Ref:  biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
				Mode: tc.mode,
			})
			assert.ErrorIs(t, err, biz.ErrInvalidArgument)
		})
	}
}

func TestEnvironmentWebAppSettingUsecase_Put_ServesSSOVerified(t *testing.T) {
	uc, _ := newEnvironmentWebAppSettingUsecase(t)
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	_, err := uc.Put(t.Context(), biz.PutEnvironmentWebAppSettingCmd{
		Ref:  scope,
		Mode: access.ModeSSOVerified,
	})
	require.NoError(t, err)

	got, err := uc.GetOrDefault(t.Context(), scope)
	require.NoError(t, err)
	assert.Equal(t, access.ModeSSOVerified, got.Mode)
	assert.Empty(t, got.Subjects)
}

func TestEnvironmentWebAppSettingUsecase_Put_RejectsSubjectsOutsidePrivate(t *testing.T) {
	uc, _ := newEnvironmentWebAppSettingUsecase(t)

	_, err := uc.Put(t.Context(), biz.PutEnvironmentWebAppSettingCmd{
		Ref:  biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Mode: access.ModeSSOVerified,
		Subjects: []biz.EnvironmentWebAppACLRef{
			{SubjectType: access.SubjectTypeAccount, SubjectID: uuid.New()},
		},
	})

	assert.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestEnvironmentWebAppSettingUsecase_Put_RejectsDuplicateSubjects(t *testing.T) {
	uc, _ := newEnvironmentWebAppSettingUsecase(t)
	subject := biz.EnvironmentWebAppACLRef{SubjectType: access.SubjectTypeAccount, SubjectID: uuid.New()}

	_, err := uc.Put(context.Background(), biz.PutEnvironmentWebAppSettingCmd{
		Ref:      biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Mode:     access.ModePrivate,
		Subjects: []biz.EnvironmentWebAppACLRef{subject, subject},
	})

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

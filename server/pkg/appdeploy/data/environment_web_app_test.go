package data

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	entenvironmentwebappacl "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentwebappacl"
)

func TestEnvironmentWebAppSettingUsecase_EnsureReturnsConcurrentWinner(t *testing.T) {
	client := newConcurrentEnterpriseClient(t)
	repo := NewEnvironmentWebAppSettingRepo(client)
	environments := NewEnvironmentRepo(client)
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	environment := newEnvironment()
	environment.ID = scope.EnvironmentID
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, environment, seedCPUQuota))
	uc := biz.NewEnvironmentWebAppSettingUsecase(repo, environments, nil)
	start := make(chan struct{})
	results := make(chan *biz.EnvironmentWebAppSetting, 8)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			setting, err := uc.SetEnabled(t.Context(), scope, false)
			results <- setting
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	var winnerID uuid.UUID
	var winnerCode string
	for setting := range results {
		require.NotNil(t, setting)
		if winnerID == uuid.Nil {
			winnerID = setting.ID
			winnerCode = setting.AppCode
		}
		require.Equal(t, winnerID, setting.ID)
		require.Equal(t, winnerCode, setting.AppCode)
	}
	settings, err := repo.ListByApp(t.Context(), scope.TenantID, scope.AppID)
	require.NoError(t, err)
	require.Len(t, settings, 1)
}

func TestEnvironmentWebAppSettingRepo_CreateDefaultClassifiesOnlyScopeConflict(t *testing.T) {
	repo := NewEnvironmentWebAppSettingRepo(newConcurrentEnterpriseClient(t))
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	winner := newEnvironmentWebAppSetting(scope, access.ModePrivateAll)
	winner.AppCode = "existing-app-code"
	require.NoError(t, createDefaultEnvironmentWebAppSetting(t.Context(), repo, winner))

	sameRef := newEnvironmentWebAppSetting(scope, access.ModePrivateAll)
	require.ErrorIs(t, createDefaultEnvironmentWebAppSetting(t.Context(), repo, sameRef), biz.ErrEnvironmentWebAppSettingAlreadyExists)

	appCodeCollision := newEnvironmentWebAppSetting(biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
	}, access.ModePrivateAll)
	appCodeCollision.AppCode = winner.AppCode
	err := createDefaultEnvironmentWebAppSetting(t.Context(), repo, appCodeCollision)
	require.Error(t, err)
	require.NotErrorIs(t, err, biz.ErrEnvironmentWebAppSettingAlreadyExists)
	_, getErr := repo.Get(t.Context(), biz.DeploymentRef{
		TenantID:      appCodeCollision.TenantID,
		AppID:         appCodeCollision.AppID,
		EnvironmentID: appCodeCollision.EnvironmentID,
	})
	require.ErrorIs(t, getErr, biz.ErrEnvironmentWebAppSettingNotFound)
}

func newEnvironmentWebAppSetting(scope biz.DeploymentRef, mode access.Mode, subjectIDs ...uuid.UUID) *biz.EnvironmentWebAppSetting {
	now := time.Now().UTC()
	settingID := uuid.New()
	subjects := make([]biz.EnvironmentWebAppACL, 0, len(subjectIDs))
	for _, sid := range subjectIDs {
		subjects = append(subjects, biz.EnvironmentWebAppACL{
			ID:              uuid.New(),
			WebAppSettingID: settingID,
			SubjectType:     access.SubjectTypeAccount,
			SubjectID:       sid,
			CreatedAt:       now,
		})
	}
	return &biz.EnvironmentWebAppSetting{
		ID:            settingID,
		TenantID:      scope.TenantID,
		AppID:         scope.AppID,
		EnvironmentID: scope.EnvironmentID,
		AppCode:       uuid.NewString(),
		Mode:          mode,
		Subjects:      subjects,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

// seedEnvironmentWebAppSetting creates the row the way production does (CreateDefault)
// and then applies the mode/ACLs through Put, which only updates.
func seedEnvironmentWebAppSetting(
	t *testing.T,
	ctx context.Context,
	repo biz.EnvironmentWebAppSettingRepo,
	setting *biz.EnvironmentWebAppSetting,
) {
	t.Helper()
	require.NoError(t, createDefaultEnvironmentWebAppSetting(ctx, repo, setting))
	require.NoError(t, putEnvironmentWebAppSetting(ctx, repo, setting))
}

func putEnvironmentWebAppSetting(
	ctx context.Context,
	repo biz.EnvironmentWebAppSettingRepo,
	setting *biz.EnvironmentWebAppSetting,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
		return txSettings.Update(ctx, setting)
	})
}

func createDefaultEnvironmentWebAppSetting(
	ctx context.Context,
	repo biz.EnvironmentWebAppSettingRepo,
	setting *biz.EnvironmentWebAppSetting,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
		return txSettings.CreateDefault(ctx, setting)
	})
}

func setEnvironmentWebAppEnabled(ctx context.Context, repo biz.EnvironmentWebAppSettingRepo, ref biz.DeploymentRef, enabled bool) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
		return txSettings.SetEnabled(ctx, ref, enabled)
	})
}

func setEnvironmentWebAppCode(ctx context.Context, repo biz.EnvironmentWebAppSettingRepo, ref biz.DeploymentRef, code string, updatedAt time.Time) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
		return txSettings.SetAppCode(ctx, ref, code, updatedAt)
	})
}

func subjectIDSet(p *biz.EnvironmentWebAppSetting) map[uuid.UUID]struct{} {
	m := make(map[uuid.UUID]struct{}, len(p.Subjects))
	for _, s := range p.Subjects {
		m[s.SubjectID] = struct{}{}
	}
	return m
}

func TestEnvironmentWebAppSettingRepo_PutThenGet(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	ctx := context.Background()
	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}

	s1, s2 := uuid.New(), uuid.New()
	p := newEnvironmentWebAppSetting(scope, access.ModePrivate, s1, s2)
	p.Enabled = true
	seedEnvironmentWebAppSetting(t, ctx, repo, p)

	got, err := repo.Get(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, p.ID, got.ID)
	require.True(t, got.Enabled)
	require.Equal(t, access.ModePrivate, got.Mode)
	require.Len(t, got.Subjects, 2)
	set := subjectIDSet(got)
	require.Contains(t, set, s1)
	require.Contains(t, set, s2)
	for _, s := range got.Subjects {
		require.Equal(t, got.ID, s.WebAppSettingID)
	}
}

func TestEnvironmentWebAppSettingRepo_ListByAppScopesTenantAndApp(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	ctx := t.Context()
	tenantID := uuid.New()
	appID := uuid.New()
	enabledSubjectID := uuid.New()
	disabledSubjectID := uuid.New()

	enabled := newEnvironmentWebAppSetting(biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: uuid.New()}, access.ModePrivate, enabledSubjectID)
	enabled.Enabled = true
	disabled := newEnvironmentWebAppSetting(biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: uuid.New()}, access.ModePrivate, disabledSubjectID)
	otherTenant := newEnvironmentWebAppSetting(biz.DeploymentRef{TenantID: uuid.New(), AppID: appID, EnvironmentID: uuid.New()}, access.ModePrivateAll)
	otherApp := newEnvironmentWebAppSetting(biz.DeploymentRef{TenantID: tenantID, AppID: uuid.New(), EnvironmentID: uuid.New()}, access.ModePrivateAll)
	for _, setting := range []*biz.EnvironmentWebAppSetting{enabled, disabled, otherTenant, otherApp} {
		seedEnvironmentWebAppSetting(t, ctx, repo, setting)
	}

	got, err := repo.ListByApp(ctx, tenantID, appID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	byEnvironmentID := make(map[uuid.UUID]*biz.EnvironmentWebAppSetting, len(got))
	for _, setting := range got {
		byEnvironmentID[setting.EnvironmentID] = setting
	}
	listedEnabled, ok := byEnvironmentID[enabled.EnvironmentID]
	require.True(t, ok)
	require.True(t, listedEnabled.Enabled)
	require.Equal(t, map[uuid.UUID]struct{}{enabledSubjectID: {}}, subjectIDSet(listedEnabled))
	listedDisabled, ok := byEnvironmentID[disabled.EnvironmentID]
	require.True(t, ok)
	require.False(t, listedDisabled.Enabled)
	require.Equal(t, map[uuid.UUID]struct{}{disabledSubjectID: {}}, subjectIDSet(listedDisabled))
}

func TestEnvironmentWebAppSettingRepo_SetEnabledScopesTenant(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	ctx := t.Context()
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	seedEnvironmentWebAppSetting(t, ctx, repo, newEnvironmentWebAppSetting(scope, access.ModePrivateAll))

	err := setEnvironmentWebAppEnabled(ctx, repo, biz.DeploymentRef{TenantID: uuid.New(), AppID: scope.AppID, EnvironmentID: scope.EnvironmentID}, true)
	require.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)
	require.NoError(t, setEnvironmentWebAppEnabled(ctx, repo, scope, true))

	got, err := repo.Get(ctx, scope)
	require.NoError(t, err)
	require.True(t, got.Enabled)
}

func TestEnvironmentWebAppSettingRepo_SetAppCodeOnlyUpdatesCode(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	subjectID := uuid.New()
	setting := newEnvironmentWebAppSetting(scope, access.ModePrivate, subjectID)
	seedEnvironmentWebAppSetting(t, t.Context(), repo, setting)
	require.NoError(t, setEnvironmentWebAppEnabled(t.Context(), repo, scope, true))

	updatedAt := setting.UpdatedAt.Add(time.Minute)
	require.NoError(t, setEnvironmentWebAppCode(t.Context(), repo, scope, "new-app-code", updatedAt))

	stored, err := repo.Get(t.Context(), scope)
	require.NoError(t, err)
	require.Equal(t, "new-app-code", stored.AppCode)
	require.True(t, stored.Enabled)
	require.Equal(t, access.ModePrivate, stored.Mode)
	require.Equal(t, map[uuid.UUID]struct{}{subjectID: {}}, subjectIDSet(stored))
	require.Equal(t, updatedAt.UTC(), stored.UpdatedAt)
}

func TestEnvironmentWebAppSettingRepo_PutDoesNotOverwriteEnabled(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	setting := newEnvironmentWebAppSetting(scope, access.ModePrivateAll)
	seedEnvironmentWebAppSetting(t, t.Context(), repo, setting)
	require.NoError(t, setEnvironmentWebAppEnabled(t.Context(), repo, scope, true))

	setting.Enabled = false
	setting.Mode = access.ModePublic
	require.NoError(t, putEnvironmentWebAppSetting(t.Context(), repo, setting))

	stored, err := repo.Get(t.Context(), scope)
	require.NoError(t, err)
	require.True(t, stored.Enabled)
	require.Equal(t, access.ModePublic, stored.Mode)
}

func TestEnvironmentWebAppSettingRepo_PutReplacesSubjectSet(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	ctx := context.Background()
	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}

	old1, old2 := uuid.New(), uuid.New()
	seedEnvironmentWebAppSetting(t, ctx, repo, newEnvironmentWebAppSetting(scope, access.ModePrivate, old1, old2))

	firstGet, err := repo.Get(ctx, scope)
	require.NoError(t, err)
	settingID := firstGet.ID

	new1 := uuid.New()
	replacement := newEnvironmentWebAppSetting(scope, access.ModePublic, new1)
	require.NoError(t, putEnvironmentWebAppSetting(ctx, repo, replacement))
	require.Equal(t, settingID, replacement.ID)

	got, err := repo.Get(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, settingID, got.ID)
	require.Equal(t, access.ModePublic, got.Mode)
	require.Len(t, got.Subjects, 1)
	set := subjectIDSet(got)
	require.Contains(t, set, new1)
	require.NotContains(t, set, old1)
	require.NotContains(t, set, old2)
}

func TestEnvironmentWebAppSettingRepo_PutMissingRowDoesNotResurrectAppCode(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	ctx := context.Background()
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	setting := newEnvironmentWebAppSetting(scope, access.ModePrivate, uuid.New())
	seedEnvironmentWebAppSetting(t, ctx, repo, setting)

	client := repo.(*environmentWebAppSettingRepo).client
	_, err := client.EnvironmentWebAppACL.Delete().
		Where(entenvironmentwebappacl.WebAppSettingID(setting.ID)).
		Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, client.EnvironmentWebAppSetting.DeleteOneID(setting.ID).Exec(ctx))

	require.ErrorIs(t, putEnvironmentWebAppSetting(ctx, repo, setting), biz.ErrEnvironmentWebAppSettingNotFound)
	_, err = repo.GetByAppCode(ctx, setting.AppCode)
	require.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)
}

func TestEnvironmentWebAppSettingRepo_GetUnknownReturnsNotFound(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())

	_, err := repo.Get(context.Background(), biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()})
	require.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)
}

func TestEnvironmentWebAppSettingRepo_GetByAppCodeReturnsSettingAndSubjects(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	setting := newEnvironmentWebAppSetting(
		biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		access.ModePrivate,
		uuid.New(),
		uuid.New(),
	)
	seedEnvironmentWebAppSetting(t, t.Context(), repo, setting)

	got, err := repo.GetByAppCode(t.Context(), setting.AppCode)
	require.NoError(t, err)
	require.Equal(t, setting.ID, got.ID)
	require.Equal(t, setting.TenantID, got.TenantID)
	require.Equal(t, setting.AppID, got.AppID)
	require.Equal(t, setting.EnvironmentID, got.EnvironmentID)
	require.Equal(t, setting.AppCode, got.AppCode)
	require.Equal(t, subjectIDSet(setting), subjectIDSet(got))

}

func TestEnvironmentWebAppSettingRepo_GetByAppCodeReturnsNotFound(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())

	_, err := repo.GetByAppCode(t.Context(), "missing-app-code")
	require.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)
}

func TestEnvironmentWebAppSettingRepo_Get_TenantIsolation(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentWebAppSettingRepo(d.EnterpriseClient())
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}

	p := newEnvironmentWebAppSetting(scope, access.ModePrivate, uuid.New())
	p.TenantID = tenantA
	seedEnvironmentWebAppSetting(t, ctx, repo, p)

	// Another tenant scoping the same (app, environment) cannot read the setting.
	_, err := repo.Get(ctx, biz.DeploymentRef{TenantID: tenantB, AppID: scope.AppID, EnvironmentID: scope.EnvironmentID})
	require.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)

	// The owning tenant reads it.
	got, err := repo.Get(ctx, biz.DeploymentRef{TenantID: tenantA, AppID: scope.AppID, EnvironmentID: scope.EnvironmentID})
	require.NoError(t, err)
	require.Equal(t, p.ID, got.ID)
	require.Equal(t, tenantA, got.TenantID)
}

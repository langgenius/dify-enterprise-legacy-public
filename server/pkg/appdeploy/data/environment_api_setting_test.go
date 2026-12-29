package data

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

func setEnvironmentAPISettingInTx(
	ctx context.Context,
	repo biz.EnvironmentAPISettingRepo,
	ref biz.DeploymentRef,
	enabled bool,
) (*biz.EnvironmentAPISetting, error) {
	var setting *biz.EnvironmentAPISetting
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, settings biz.EnvironmentAPISettingTxRepo) error {
		var err error
		setting, err = settings.SetEnabled(ctx, ref, enabled)
		return err
	})
	return setting, err
}

func TestEnvironmentAPISettingRepo_GetAndListByApp(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentAPISettingRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	setting, err := setEnvironmentAPISettingInTx(t.Context(), repo, scope, true)
	require.NoError(t, err)

	stored, err := repo.Get(t.Context(), scope)
	require.NoError(t, err)
	require.Equal(t, setting, stored)

	items, err := repo.ListByApp(t.Context(), scope.TenantID, scope.AppID)
	require.NoError(t, err)
	require.Equal(t, []*biz.EnvironmentAPISetting{setting}, items)
}

func TestEnvironmentAPISettingRepo_SetEnabledAdvancesGeneration(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentAPISettingRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	first, err := setEnvironmentAPISettingInTx(t.Context(), repo, scope, true)
	require.NoError(t, err)
	require.True(t, first.Enabled)
	require.Equal(t, int64(1), first.Generation)

	second, err := setEnvironmentAPISettingInTx(t.Context(), repo, scope, false)
	require.NoError(t, err)
	require.False(t, second.Enabled)
	require.Equal(t, int64(2), second.Generation)
}

func TestEnvironmentAPISettingRepo_EnforcesTenantScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewEnvironmentAPISettingRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	_, err := setEnvironmentAPISettingInTx(t.Context(), repo, scope, true)
	require.NoError(t, err)

	_, err = repo.Get(t.Context(), biz.DeploymentRef{
		TenantID: uuid.New(), AppID: scope.AppID, EnvironmentID: scope.EnvironmentID,
	})
	require.ErrorIs(t, err, biz.ErrEnvironmentAPISettingNotFound)
}

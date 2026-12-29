package data

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

var (
	_ basedata.AttachableTransactionalRepository[biz.EnvironmentWebAppSettingTxRepo] = (*environmentWebAppSettingRepo)(nil)
)

func TestCPUQuotaWritesUseCallerTransaction(t *testing.T) {
	deployments, environments, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	deployment := addDeployment(t, deployments, environment.ID)
	pool := milliCPU(4)

	cases := []struct {
		name string
		call func(t *testing.T) error
		want error
	}{
		{
			name: "environment create",
			call: func(t *testing.T) error {
				return basedata.WithTx(t.Context(), environments, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
					return txEnvironments.Create(ctx, newEnvironment(), seedCPUQuota)
				})
			},
		},
		{
			name: "environment update",
			call: func(t *testing.T) error {
				return basedata.WithTx(t.Context(), environments, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
					_, err := txEnvironments.Update(ctx, biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &pool})
					return err
				})
			},
		},
		{
			name: "environment update within cpu quota",
			call: func(t *testing.T) error {
				return basedata.WithTx(t.Context(), environments, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
					_, err := txEnvironments.UpdateWithinAppRunnerCPUQuota(ctx, biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &pool}, seedCPUQuota)
					return err
				})
			},
		},
		{
			name: "environment bootstrap retry",
			call: func(t *testing.T) error {
				return basedata.WithTx(t.Context(), environments, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
					_, err := txEnvironments.RetryFailedWithinAppRunnerCPUQuota(ctx, environment.ID, seedCPUQuota)
					return err
				})
			},
			want: biz.ErrEnvironmentNotFailed,
		},
		{
			name: "deployment resources",
			call: func(t *testing.T) error {
				return basedata.WithTx(t.Context(), deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
					_, err := txDeployments.SetResourcesWithinEnvironmentPool(ctx, biz.AllocateDeploymentResourcesCmd{
						EnvironmentID: environment.ID,
						DeploymentID:  deployment.ID,
						IsolatedCPU:   milliCPU(2),
					}, seedCPUQuota)
					return err
				})
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.want != nil {
				require.ErrorIs(t, tc.call(t), tc.want)
				return
			}
			require.NoError(t, tc.call(t))
		})
	}
}

func TestGetForUpdateRunsInsideTransaction(t *testing.T) {
	testData, _ := newTestData(t)
	id := uuid.New()
	deployments := NewDeploymentRepo(testData.EnterpriseClient(), testData.DifyClient())
	environments := NewEnvironmentRepo(testData.EnterpriseClient())
	revisions := NewDeploymentRevisionRepo(testData.EnterpriseClient())
	operations := NewDeploymentOperationRepo(testData.EnterpriseClient())

	cases := []struct {
		name       string
		inside     func(context.Context) error
		insideWant error
	}{
		{
			name: "deployment",
			inside: func(ctx context.Context) error {
				return basedata.WithTx(ctx, deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
					_, err := txDeployments.GetForUpdate(ctx, id)
					return err
				})
			},
			insideWant: biz.ErrDeploymentNotFound,
		},
		{
			name: "environment",
			inside: func(ctx context.Context) error {
				return basedata.WithTx(ctx, environments, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
					_, err := txEnvironments.GetForUpdate(ctx, id)
					return err
				})
			},
			insideWant: biz.ErrEnvironmentNotFound,
		},
		{
			name: "revision",
			inside: func(ctx context.Context) error {
				return basedata.WithTx(ctx, revisions, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
					_, err := txRevisions.GetForUpdate(ctx, id)
					return err
				})
			},
			insideWant: biz.ErrRevisionNotFound,
		},
		{
			name: "deployment operation",
			inside: func(ctx context.Context) error {
				return basedata.WithTx(ctx, operations, func(ctx context.Context, txOperations biz.DeploymentOperationTxRepo) error {
					_, err := txOperations.GetForUpdate(ctx, id)
					return err
				})
			},
			insideWant: biz.ErrDeploymentOperationNotFound,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorIs(t, tc.inside(t.Context()), tc.insideWant)
		})
	}
}

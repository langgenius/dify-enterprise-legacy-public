package biz

import (
	"context"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

// AllocateDeploymentResourcesCmd names the environment as well as the deployment. The
// pair is checked together under the environment's lock, so a deployment reached
// through the wrong environment's path cannot spend that environment's pool.
type AllocateDeploymentResourcesCmd struct {
	EnvironmentID uuid.UUID
	DeploymentID  uuid.UUID
	IsolatedCPU   appdeploy.MilliCPU
	MaxMemoryMiB  *int64
}

// DeploymentResourceAllocation reports the new share alongside the totals the check
// actually saw, so a caller can show what is left without asking again — and
// without reading numbers the validating transaction never agreed to.
type DeploymentResourceAllocation struct {
	Deployment *Deployment
	Allocated  appdeploy.MilliCPU
	Pool       appdeploy.MilliCPU
}

// DeploymentResourcesUsecase sizes a deployment's own runner: its share of the
// environment's CPU pool, and the memory that runner may use.
type DeploymentResourcesUsecase struct {
	deployments DeploymentRepo
	cpuLimiter  AppRunnerEnvCPULimiter
	converge    EnvironmentConvergeRequester
}

func NewDeploymentResourcesUsecase(
	deployments DeploymentRepo,
	cpuLimiter AppRunnerEnvCPULimiter,
	converge EnvironmentConvergeRequester,
) *DeploymentResourcesUsecase {
	return &DeploymentResourcesUsecase{deployments: deployments, cpuLimiter: cpuLimiter, converge: converge}
}

// Allocate sizes one deployment's runner.
//
// The share is written under the environment's own lock, and only deployments
// holding a share are summed against the pool, so neither way in — a first
// deploy or a deliberate allocation — can hand out more than the pool holds.
// The repository returns the totals from inside that lock, so nothing here has
// to re-derive them. Memory takes no lock: it is not pooled.
func (uc *DeploymentResourcesUsecase) Allocate(
	ctx context.Context,
	cmd AllocateDeploymentResourcesCmd,
) (*DeploymentResourceAllocation, error) {
	if !cmd.IsolatedCPU.Valid() || !ValidMaxMemoryMiB(cmd.IsolatedCPU, cmd.MaxMemoryMiB) {
		return nil, ErrInvalidArgument
	}
	limit, err := licenseCPULimit(ctx, uc.cpuLimiter)
	if err != nil {
		return nil, err
	}
	var allocation *DeploymentResourceAllocation
	err = data.WithTx(ctx, uc.deployments, func(ctx context.Context, txDeployments DeploymentTxRepo) error {
		var err error
		allocation, err = txDeployments.SetResourcesWithinEnvironmentPool(ctx, cmd, limit)
		return err
	})
	if err != nil {
		return nil, err
	}
	uc.converge.RequestEnvironmentConverge(cmd.EnvironmentID)
	return allocation, nil
}

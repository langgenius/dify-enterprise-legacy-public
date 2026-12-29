package data

import (
	"context"
	"fmt"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entenv "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
)

// CPU admission enforces two bounds:
//
// licenseCPULimit
// └── sum(Environment.CPUPool)
//     └── sum(occupying Deployment.IsolatedCPU) per isolated environment
//
// sum(Environment.CPUPool) <= licenseCPULimit
// sum(occupying Deployment.IsolatedCPU) <= Environment.CPUPool

// admitLicense verifies the persisted environment pools against the license.
func admitLicense(ctx context.Context, client *enterprise_ent.Client, licenseCPULimit appdeploy.MilliCPU) error {
	var totals []struct {
		Sum sql.NullInt64 `json:"sum"`
	}
	err := appRunnerCPUAllocationQuery(client.Environment.Query(), uuid.Nil).
		Aggregate(enterprise_ent.Sum(entenv.FieldCPUPool)).
		Scan(ctx, &totals)
	if err != nil {
		return fmt.Errorf("sum environment cpu pools: %w", err)
	}
	var allocated appdeploy.MilliCPU
	if len(totals) > 0 && totals[0].Sum.Valid {
		allocated = appdeploy.MilliCPU(totals[0].Sum.Int64)
	}
	if !biz.ShareFits(licenseCPULimit, allocated, 0) {
		return biz.ErrAppRunnerEnvCPULimitExceeded
	}
	return nil
}

// admitShare returns the other deployments' occupied CPU and admits want when
// it does not raise the current occupancy or fits both bounds.
func admitShare(
	ctx context.Context,
	client *enterprise_ent.Client,
	environment *enterprise_ent.Environment,
	deployment *enterprise_ent.Deployment,
	want appdeploy.MilliCPU,
	licenseCPULimit appdeploy.MilliCPU,
) (appdeploy.MilliCPU, error) {
	occupied, err := deploymentCPUAllocatedExcluding(ctx, client, environment.ID, deployment.ID)
	if err != nil {
		return 0, err
	}
	var held appdeploy.MilliCPU
	if toDeployment(deployment).OccupiesPool() {
		held = deployment.IsolatedCPU
	}
	if want > held {
		if err := admitLicense(ctx, client, licenseCPULimit); err != nil {
			return 0, err
		}
		if !biz.ShareFits(environment.CPUPool, occupied, want) {
			return 0, biz.ErrEnvironmentCPUPoolExhausted
		}
	}
	return occupied, nil
}

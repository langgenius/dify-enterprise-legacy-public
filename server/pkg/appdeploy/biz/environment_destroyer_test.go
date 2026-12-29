package biz_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

type cleanupProvisioner struct {
	spec   biz.EnvironmentSpec
	called bool
	err    error
}

func (*cleanupProvisioner) Backend() appdeploy.EnvironmentBackend {
	return appdeploy.EnvironmentBackendKubernetes
}

func (*cleanupProvisioner) CheckEnvironmentAccess(context.Context, biz.EnvironmentSpec) error {
	return nil
}

func (*cleanupProvisioner) ReconcileEnvironment(context.Context, biz.EnvironmentSpec) error {
	return nil
}

func (p *cleanupProvisioner) TeardownEnvironment(_ context.Context, spec biz.EnvironmentSpec) error {
	p.called = true
	p.spec = spec
	return p.err
}

func (*cleanupProvisioner) TestConnection(context.Context, biz.EnvironmentSpec) (biz.ConnectionResult, error) {
	return biz.ConnectionResult{}, nil
}

type fenceFailingEnvironmentDeletionRepo struct {
	err         error
	transaction basedata.Transaction
}

func (r *fenceFailingEnvironmentDeletionRepo) Begin(
	context.Context,
) (basedata.TransactionalRepository[biz.EnvironmentDeletionTxRepo], error) {
	return &fenceFailingEnvironmentDeletionRepo{
		err:         r.err,
		transaction: &environmentDeletionTestTransaction{},
	}, nil
}

func (r *fenceFailingEnvironmentDeletionRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *fenceFailingEnvironmentDeletionRepo) Unwrap() biz.EnvironmentDeletionTxRepo {
	return r
}

func (r *fenceFailingEnvironmentDeletionRepo) FenceEnvironmentDeletion(
	context.Context,
	biz.FenceEnvironmentDeletionCmd,
) (*biz.Environment, error) {
	return nil, r.err
}

func (*fenceFailingEnvironmentDeletionRepo) PurgeDeletingEnvironment(
	context.Context,
	biz.PurgeDeletingEnvironmentCmd,
) error {
	return nil
}

type environmentDeletionTestTransaction struct{}

func (*environmentDeletionTestTransaction) Commit() error   { return nil }
func (*environmentDeletionTestTransaction) Rollback() error { return nil }

// The deleting fence is what stops the gateway from serving the environment.
// Nothing may be torn down until it lands, or a live environment would lose its
// resources while still routing traffic.
func TestEnvironmentDestroyer_SkipsTeardownWhenFenceFails(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environment := newTestEnvironment(uuid.New(), "cancel-cleanup", appdeploy.EnvironmentStatusPending)
	createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
	fenceErr := errors.New("fence unavailable")
	repo := &fenceFailingEnvironmentDeletionRepo{err: fenceErr}
	provisioner := &cleanupProvisioner{}
	uc := biz.NewEnvironmentDestroyer(
		repo,
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		biz.EnvironmentProvisioners{provisioner.Backend(): provisioner},
	)

	err := uc.Destroy(t.Context(), environment.ID)
	if !errors.Is(err, fenceErr) {
		t.Fatalf("Destroy err = %v, want %v", err, fenceErr)
	}
	if provisioner.called {
		t.Fatal("teardown called without a deleting fence")
	}
}

func TestEnvironmentDestroyer_TeardownUsesDeletingVersion(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environment := newTestEnvironment(uuid.New(), "cleanup-version", appdeploy.EnvironmentStatusPending)
	createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
	teardownErr := errors.New("stop after teardown")
	provisioner := &cleanupProvisioner{err: teardownErr}
	uc := biz.NewEnvironmentDestroyer(
		db.deletion,
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		biz.EnvironmentProvisioners{provisioner.Backend(): provisioner},
	)

	err := uc.Destroy(t.Context(), environment.ID)
	if !errors.Is(err, teardownErr) {
		t.Fatalf("Destroy err = %v, want teardown error", err)
	}
	if !provisioner.called {
		t.Fatal("teardown was not called")
	}
	if provisioner.spec.Version != environment.Version+1 {
		t.Fatalf("teardown version = %d, want %d", provisioner.spec.Version, environment.Version+1)
	}
	stored, err := db.environments.Get(t.Context(), environment.ID)
	requireNoError(t, err)
	if stored.Status != appdeploy.EnvironmentStatusDeleting {
		t.Fatalf("stored status = %s, want deleting", stored.Status)
	}
}

func TestEnvironmentDestroyer_CascadeFinalizesActiveDeploymentOperations(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environment := newTestEnvironment(uuid.New(), "cleanup-operations", appdeploy.EnvironmentStatusDeleting)
	createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
	processing := newProcessingDeploymentOperation(environment.ID, time.Now().UTC())
	deploying := newProcessingDeploymentOperation(environment.ID, processing.RequestedAt.Add(time.Second))
	requireNoError(t, db.operations.CreateProcessing(t.Context(), processing))
	requireNoError(t, db.operations.CreateProcessing(t.Context(), deploying))
	requireNoError(t, db.operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID:        deploying.ID,
		StartedAt: deploying.RequestedAt.Add(time.Second),
	}))

	provisioner := &cleanupProvisioner{}
	uc := biz.NewEnvironmentDestroyer(
		db.deletion,
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		biz.EnvironmentProvisioners{provisioner.Backend(): provisioner},
	)

	requireNoError(t, uc.Destroy(t.Context(), environment.ID))

	refused, err := db.operations.Get(t.Context(), processing.ID)
	requireNoError(t, err)
	if refused.Status != biz.DeploymentOperationStatusFailed {
		t.Fatalf("processing operation status = %s, want failed", refused.Status)
	}
	if refused.FailureCode == nil || *refused.FailureCode != biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved {
		t.Fatalf("processing failure code = %v, want TARGET_ENVIRONMENT_REMOVED", refused.FailureCode)
	}
	failed, err := db.operations.Get(t.Context(), deploying.ID)
	requireNoError(t, err)
	if failed.Status != biz.DeploymentOperationStatusFailed {
		t.Fatalf("deploying operation status = %s, want failed", failed.Status)
	}
	if failed.FailureCode == nil || *failed.FailureCode != biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved {
		t.Fatalf("deploying failure code = %v, want TARGET_ENVIRONMENT_REMOVED", failed.FailureCode)
	}
}

func TestEnvironmentDestroyer_KeepsDeletingWhenNamespaceAccessIsRejected(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
	}{
		{name: "forbidden", err: fmt.Errorf("list app runners: %w", biz.ErrK8sForbidden)},
		{name: "unauthorized", err: fmt.Errorf("list app runners: %w", biz.ErrK8sUnauthorized)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := newEnvironmentTestDB(t)
			environment := newTestEnvironment(uuid.New(), "unreachable-"+tt.name, appdeploy.EnvironmentStatusFailed)
			createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
			provisioner := &cleanupProvisioner{err: tt.err}
			uc := newEnvironmentDestroyer(t, db, provisioner)

			if err := uc.Destroy(t.Context(), environment.ID); !errors.Is(err, tt.err) {
				t.Fatalf("Destroy err = %v, want access failure", err)
			}
			stored, err := db.environments.Get(t.Context(), environment.ID)
			requireNoError(t, err)
			if stored.Status != appdeploy.EnvironmentStatusDeleting {
				t.Fatalf("status = %s, want deleting so restored access can retry", stored.Status)
			}
		})
	}
}

// Any other teardown failure still blocks the delete. Giving up on all of them
// would turn a transient cluster problem into an abandoned namespace.
func TestEnvironmentDestroyer_KeepsDeletingWhenTeardownMayStillSucceed(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environment := newTestEnvironment(uuid.New(), "transient-teardown", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
	provisioner := &cleanupProvisioner{err: errBoom}
	uc := newEnvironmentDestroyer(t, db, provisioner)

	if err := uc.Destroy(t.Context(), environment.ID); !errors.Is(err, errBoom) {
		t.Fatalf("Destroy err = %v, want the teardown failure", err)
	}
	stored, err := db.environments.Get(t.Context(), environment.ID)
	requireNoError(t, err)
	if stored.Status != appdeploy.EnvironmentStatusDeleting {
		t.Fatalf("status = %s, want deleting so unfinished recovery retries", stored.Status)
	}
}

func newEnvironmentDestroyer(
	t *testing.T,
	db *environmentTestDB,
	provisioner *cleanupProvisioner,
) *biz.EnvironmentDestroyer {
	t.Helper()
	return biz.NewEnvironmentDestroyer(
		db.deletion,
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		biz.EnvironmentProvisioners{provisioner.Backend(): provisioner},
	)
}

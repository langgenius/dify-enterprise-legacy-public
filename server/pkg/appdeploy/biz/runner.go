package biz

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type RunnerOwnerType string

const (
	RunnerOwnerTypeEnvironment RunnerOwnerType = "environment"
	RunnerOwnerTypeDeployment  RunnerOwnerType = "deployment"
)

var runnerOwnerTypes = []RunnerOwnerType{
	RunnerOwnerTypeEnvironment,
	RunnerOwnerTypeDeployment,
}

func (t RunnerOwnerType) Valid() bool {
	return slices.Contains(runnerOwnerTypes, t)
}

type Runner struct {
	ID                        uuid.UUID
	OwnerType                 RunnerOwnerType
	OwnerID                   uuid.UUID
	EnvironmentID             uuid.UUID
	Endpoint                  string
	JoinTokenDigest           string
	LastConnectedAt           *time.Time
	AppliedAssignmentRevision int64
	AppliedRegressedAt        *time.Time
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// RunnerObservation is what one reconcile leaves on the runner row. Nothing
// downstream of it drives the control plane: it exists so the console can say
// whether a deployment is actually being served, which is why a failed write
// costs only that answer.
type RunnerObservation struct {
	RunnerID                  uuid.UUID
	ReconciledAt              time.Time
	AppliedAssignmentRevision int64
}

type CreateRunnerCmd struct {
	ID              uuid.UUID
	OwnerType       RunnerOwnerType
	OwnerID         uuid.UUID
	EnvironmentID   uuid.UUID
	Endpoint        string
	JoinTokenDigest string
}

type RunnerRepo interface {
	data.AttachableTransactionalRepository[RunnerTxRepo]
	Get(ctx context.Context, id uuid.UUID) (*Runner, error)
	GetByOwner(ctx context.Context, ownerType RunnerOwnerType, ownerID uuid.UUID) (*Runner, error)
	// ListByOwners answers a whole console page in one query per owner kind;
	// asking per deployment would be a query per row of the list.
	ListByOwners(ctx context.Context, ownerType RunnerOwnerType, ownerIDs []uuid.UUID) ([]*Runner, error)
	TouchConnection(ctx context.Context, id uuid.UUID, connectedAt time.Time) error
	// RecordReconcile stamps one reconcile touch on the runner row: the
	// connection time, the revision the runner reported applying, and whether
	// that revision moved backwards since the last report.
	RecordReconcile(ctx context.Context, observation RunnerObservation) error
	InitializeJoinTokenDigest(ctx context.Context, id uuid.UUID, digest string) error
	RotateJoinTokenDigest(ctx context.Context, id uuid.UUID, digest string) error
}

// RunnerTxRepo is available only inside a RunnerRepo transaction.
type RunnerTxRepo interface {
	GetOrCreate(ctx context.Context, cmd CreateRunnerCmd) (*Runner, error)
}

type RunnerScope = controltoken.RunnerScope

func authorizeScope(scope RunnerScope, deployment *Deployment) error {
	if deployment == nil || deployment.EnvironmentID != scope.EnvironmentID {
		return controltoken.ErrInvalidControlTokenScope
	}
	if scope.Isolated() &&
		(deployment.ID != scope.DeploymentID || deployment.TenantID != scope.TenantID) {
		return controltoken.ErrInvalidControlTokenScope
	}
	return nil
}

type AssignedRevisionRef struct {
	DeploymentID         uuid.UUID
	RevisionID           uuid.UUID
	AssignmentGeneration int64
}

func (r AssignedRevisionRef) Validate() error {
	if r.DeploymentID == uuid.Nil || r.RevisionID == uuid.Nil || r.AssignmentGeneration < 1 {
		return ErrInvalidArgument
	}
	return nil
}

// authorizeAssignedRevision admits a revision a runner claims to be working on.
// Fetching runtime materials accepts both active roles, while starting a run
// accepts only the serving role. A superseded assignment is no longer admitted.
func authorizeAssignedRevision(
	ctx context.Context,
	retirements RevisionRetirementRepo,
	deployment *Deployment,
	revision *DeploymentRevision,
	ref AssignedRevisionRef,
	allowPreparing bool,
) error {
	retirement, err := assignedRevisionRetirement(ctx, retirements, deployment, revision, ref, allowPreparing)
	if err != nil {
		return err
	}
	if retirement != nil {
		return ErrRevisionRetired
	}
	return nil
}

// requireAssignedGeneration holds a runner to a generation it was really
// handed: the live assignment, or a retirement that still names it. It says
// nothing about whether that generation may still run; see
// authorizeAssignedRevision for the window.
func requireAssignedGeneration(
	ctx context.Context,
	retirements RevisionRetirementRepo,
	deployment *Deployment,
	revision *DeploymentRevision,
	ref AssignedRevisionRef,
) error {
	_, err := assignedRevisionRetirement(ctx, retirements, deployment, revision, ref, false)
	return err
}

// assignedRevisionRetirement resolves the generation a runner claims into the
// row that still carries it: nil when the ref names an active assignment, the
// retirement when it names a superseded one.
func assignedRevisionRetirement(
	ctx context.Context,
	retirements RevisionRetirementRepo,
	deployment *Deployment,
	revision *DeploymentRevision,
	ref AssignedRevisionRef,
	allowPreparing bool,
) (*RevisionRetirement, error) {
	assignmentGeneration := int64(0)
	switch {
	case deployment.ServingRevisionID != nil && *deployment.ServingRevisionID == revision.ID:
		assignmentGeneration = revision.ServingAssignmentGeneration
	case allowPreparing && deployment.CandidateRevisionID != nil && *deployment.CandidateRevisionID == revision.ID:
		assignmentGeneration = deployment.Generation
	}
	if assignmentGeneration == ref.AssignmentGeneration {
		return nil, nil
	}
	retirement, err := retirements.GetRuntime(ctx, RevisionRetirementRef{
		TenantID:             deployment.TenantID,
		EnvironmentID:        deployment.EnvironmentID,
		DeploymentID:         deployment.ID,
		RevisionID:           ref.RevisionID,
		AssignmentGeneration: ref.AssignmentGeneration,
	})
	if err != nil {
		if errors.Is(err, ErrRevisionRetirementNotFound) {
			return nil, ErrRevisionNotFound
		}
		return nil, err
	}
	return retirement, nil
}

// resolveAssignedRevision reads the pair a runner names and holds it to the
// runner's scope. What the pair may still do is the caller's question.
func resolveAssignedRevision(
	ctx context.Context,
	deployments DeploymentRepo,
	revisions DeploymentRevisionRepo,
	scope RunnerScope,
	ref AssignedRevisionRef,
) (*Deployment, *DeploymentRevision, error) {
	deployment, err := deployments.Get(ctx, ref.DeploymentID)
	if err != nil {
		return nil, nil, err
	}
	if err := authorizeScope(scope, deployment); err != nil {
		return nil, nil, err
	}
	revision, err := revisions.Get(ctx, ref.RevisionID)
	if err != nil {
		return nil, nil, err
	}
	if revision.DeploymentID != deployment.ID || revision.IsUndeploy() {
		return nil, nil, ErrRevisionNotFound
	}
	return deployment, revision, nil
}

// confirmRevisionStillAssigned repeats the authorization against freshly read
// state once the work it guards has finished. Materializing a revision or
// resolving a run's files takes long enough for the deployment to retire or
// replace the revision and for the environment to start deleting, and neither may
// be handed results decided on state read before that work began.
func confirmRevisionStillAssigned(
	ctx context.Context,
	environments EnvironmentRepo,
	deployments DeploymentRepo,
	revisions DeploymentRevisionRepo,
	retirements RevisionRetirementRepo,
	environmentID uuid.UUID,
	ref AssignedRevisionRef,
	allowPreparing bool,
) error {
	latest, err := deployments.Get(ctx, ref.DeploymentID)
	if err != nil {
		return err
	}
	revision, err := revisions.Get(ctx, ref.RevisionID)
	if err != nil {
		return err
	}
	if revision.DeploymentID != latest.ID || revision.IsUndeploy() {
		return ErrRevisionNotFound
	}
	if err := authorizeAssignedRevision(ctx, retirements, latest, revision, ref, allowPreparing); err != nil {
		return err
	}
	return requireRuntimeEnvironment(ctx, environments, environmentID)
}

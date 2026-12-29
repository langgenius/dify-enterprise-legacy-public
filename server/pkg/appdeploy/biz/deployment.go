package biz

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type DeploymentRef struct {
	TenantID      uuid.UUID
	AppID         uuid.UUID
	EnvironmentID uuid.UUID
}

func (r DeploymentRef) Validate() error {
	if r.TenantID == uuid.Nil || r.AppID == uuid.Nil || r.EnvironmentID == uuid.Nil {
		return ErrInvalidArgument
	}
	return nil
}

const defaultDeploymentCPU appdeploy.MilliCPU = 500

type Deployment struct {
	ID                  uuid.UUID
	TenantID            uuid.UUID
	AppID               uuid.UUID
	EnvironmentID       uuid.UUID
	ServingRevisionID   *uuid.UUID
	CandidateRevisionID *uuid.UUID
	// Admission controls whether the deployment accepts new requests.
	Admission  AdmissionState
	Generation int64
	// ServingAssignmentRevision is the environment AssignmentRevision the apply
	// transaction recorded, the baseline a runner's applied revision is compared
	// against when projecting instance state.
	ServingAssignmentRevision int64
	// IsolatedCPU is this deployment's share of its environment's CPU pool, read
	// only for isolated environments; see EnvironmentRepo's second-level quota.
	IsolatedCPU appdeploy.MilliCPU
	// MaxMemoryMiB sizes this deployment's own runner, and like IsolatedCPU is
	// read only for isolated environments. Nil is sized from IsolatedCPU.
	MaxMemoryMiB *int64
	// ServingReport is the runner's last residency report for the serving
	// revision; observation only, never read by the control loop.
	ServingReport *DeploymentServingObservation
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type RevisionResidency string

const (
	RevisionResidencyResident RevisionResidency = "resident"
	RevisionResidencyLoading  RevisionResidency = "loading"
	RevisionResidencyFailed   RevisionResidency = "failed"
)

func (r RevisionResidency) Valid() bool {
	switch r {
	case RevisionResidencyResident, RevisionResidencyLoading, RevisionResidencyFailed:
		return true
	default:
		return false
	}
}

type DeploymentServingObservation struct {
	RevisionID   uuid.UUID
	Residency    RevisionResidency
	FailureStage string
	Message      string
	ReportedAt   time.Time
}

// NewDeployment constructs the complete persisted state for a new deployment.
func NewDeployment(ref DeploymentRef, now time.Time) *Deployment {
	now = now.UTC()
	return &Deployment{
		ID:            uuid.New(),
		TenantID:      ref.TenantID,
		AppID:         ref.AppID,
		EnvironmentID: ref.EnvironmentID,
		Admission:     AdmissionStateOpen,
		Generation:    0,
		IsolatedCPU:   defaultDeploymentCPU,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
}

func (d *Deployment) Ref() DeploymentRef {
	return DeploymentRef{TenantID: d.TenantID, AppID: d.AppID, EnvironmentID: d.EnvironmentID}
}

type AdmissionState string

const (
	AdmissionStateOpen   AdmissionState = "OPEN"
	AdmissionStateClosed AdmissionState = "CLOSED"
)

type RevisionProjection struct {
	ID                          uuid.UUID
	Status                      appdeploy.RevisionStatus
	ArtifactID                  *uuid.UUID
	HasTarget                   bool
	ServingAssignmentGeneration int64
}

type DeploymentProjection struct {
	Status           appdeploy.DeploymentStatus
	ActiveArtifactID *uuid.UUID
	Serving          *RevisionProjection
	Candidate        *RevisionProjection
}

func uuidPtrEqual(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func projectionMatches(id *uuid.UUID, projection *RevisionProjection, status appdeploy.RevisionStatus) bool {
	return id != nil &&
		projection != nil &&
		projection.ID == *id &&
		projection.Status == status &&
		projection.HasTarget &&
		projection.ArtifactID != nil
}

func matchingProjection(id *uuid.UUID, projection *RevisionProjection, status appdeploy.RevisionStatus) *RevisionProjection {
	if !projectionMatches(id, projection, status) {
		return nil
	}
	return projection
}

func (d *Deployment) Projection(
	serving *RevisionProjection,
	candidate *RevisionProjection,
) DeploymentProjection {
	projection := DeploymentProjection{
		Serving:   matchingProjection(d.ServingRevisionID, serving, appdeploy.RevisionStatusApplied),
		Candidate: matchingCandidateProjection(d.CandidateRevisionID, candidate),
	}
	projection.Status = d.projectStatus(projection)
	if projection.Status != appdeploy.DeploymentStatusInvalid && projection.Serving != nil {
		projection.ActiveArtifactID = projection.Serving.ArtifactID
	}
	return projection
}

func matchingCandidateProjection(id *uuid.UUID, projection *RevisionProjection) *RevisionProjection {
	if projectionMatches(id, projection, appdeploy.RevisionStatusPreparing) || projectionMatches(id, projection, appdeploy.RevisionStatusReady) {
		return projection
	}
	if id != nil && projection != nil && projection.ID == *id && !projection.HasTarget && projection.Status == appdeploy.RevisionStatusReady {
		return projection
	}
	return nil
}

func (d *Deployment) projectStatus(projection DeploymentProjection) appdeploy.DeploymentStatus {
	if !d.rolesValid() ||
		(d.ServingRevisionID != nil && projection.Serving == nil) ||
		(d.CandidateRevisionID != nil && projection.Candidate == nil) {
		return appdeploy.DeploymentStatusInvalid
	}

	if d.CandidateRevisionID != nil {
		if projection.Candidate != nil && !projection.Candidate.HasTarget {
			return appdeploy.DeploymentStatusUndeploying
		}
		return appdeploy.DeploymentStatusDeploying
	}
	if d.ServingRevisionID != nil {
		return appdeploy.DeploymentStatusRunning
	}
	return appdeploy.DeploymentStatusUndeployed
}

func (d *Deployment) rolesValid() bool {
	if !roleIDValid(d.ServingRevisionID) || !roleIDValid(d.CandidateRevisionID) {
		return false
	}
	if sameRevision(d.ServingRevisionID, d.CandidateRevisionID) {
		return false
	}
	return d.Admission == AdmissionStateOpen || d.Admission == AdmissionStateClosed
}

func roleIDValid(id *uuid.UUID) bool {
	return id == nil || *id != uuid.Nil
}

func sameRevision(a, b *uuid.UUID) bool {
	return a != nil && b != nil && *a == *b
}

func (d *Deployment) Status(
	serving *RevisionProjection,
	candidate *RevisionProjection,
) appdeploy.DeploymentStatus {
	return d.Projection(serving, candidate).Status
}

type AdmitCandidateCmd struct {
	DeploymentID               uuid.UUID
	ExpectedEnvironmentVersion int
	Transition                 DeploymentTransition
}

func (cmd AdmitCandidateCmd) Validate() (DeploymentControlState, DeploymentControlState, error) {
	if cmd.DeploymentID == uuid.Nil {
		return DeploymentControlState{}, DeploymentControlState{}, fmt.Errorf("deployment id is required: %w", ErrInvalidArgument)
	}
	if cmd.ExpectedEnvironmentVersion <= 0 {
		return DeploymentControlState{}, DeploymentControlState{}, fmt.Errorf("environment version must be positive: %w", ErrInvalidArgument)
	}
	from, to, err := cmd.Transition.States()
	if err != nil {
		return DeploymentControlState{}, DeploymentControlState{}, err
	}
	if to.CandidateRevisionID == nil {
		return DeploymentControlState{}, DeploymentControlState{}, fmt.Errorf("admit candidate transition must name a candidate: %w", ErrInvalidArgument)
	}
	return from, to, nil
}

type OperationFinalization struct {
	OperationID uuid.UUID
	Failure     *DeploymentOperationFailure
	FinalizedAt time.Time
}

// SubTransitions are the writes ApplyTransition carries in the same
// transaction as the control-state swap: I10 is the succeed set plus the
// retirement and the recorded assignment revision, I11 is the fail set.
type SubTransitions struct {
	SucceedRevision                 *SucceedRevisionCmd
	FailRevision                    *FailRevisionCmd
	FinalizeOperation               *OperationFinalization
	CreateRetirement                *RevisionRetirement
	RecordServingAssignmentRevision bool
}

// OccupiesPool reports whether this deployment is holding its share of the
// environment's pool: it is serving a revision, or in the middle of deploying
// one. The data layer evaluates the same rule in SQL to decide what the pool
// sum counts.
func (d *Deployment) OccupiesPool() bool {
	return d != nil && (d.ServingRevisionID != nil || d.CandidateRevisionID != nil)
}

type DeploymentRepo interface {
	data.AttachableTransactionalRepository[DeploymentTxRepo]
	GetByRef(ctx context.Context, ref DeploymentRef) (*Deployment, error)
	// GetInEnvironment scopes the lookup so a deployment reached through the
	// wrong environment's path is not found.
	GetInEnvironment(ctx context.Context, environmentID, deploymentID uuid.UUID) (*Deployment, error)

	Get(ctx context.Context, id uuid.UUID) (*Deployment, error)
	LoadLifecycleSnapshot(ctx context.Context, deploymentID uuid.UUID) (LifecycleSnapshot, error)
	// LoadLifecycleSnapshotInEnvironment scopes the load the way GetInEnvironment
	// scopes the lookup.
	LoadLifecycleSnapshotInEnvironment(ctx context.Context, environmentID, deploymentID uuid.UUID) (LifecycleSnapshot, error)
	ListByApp(ctx context.Context, tenantID, appID uuid.UUID) ([]*Deployment, error)
	ListByApps(ctx context.Context, tenantIDs, appIDs []uuid.UUID) ([]*Deployment, error)
	ListByEnvironment(ctx context.Context, environmentID uuid.UUID) ([]*Deployment, error)
	ListAll(ctx context.Context) ([]*Deployment, error)

	// ListRecoveryTargets pages the unfinished operations of the whole
	// deployment ledger in a stable keyset order, so a row that never settles
	// cannot keep the scan from reaching the rows behind it.
	ListRecoveryTargets(ctx context.Context, scan DeploymentRecoveryScan) ([]DeploymentRecoveryTarget, error)

	// RecordServingObservations stamps runner residency observations onto deployment
	// rows. A report lands only while its row still serves the reported revision
	// in the given environment; anything else is skipped, not an error.
	RecordServingObservations(ctx context.Context, environmentID uuid.UUID, reportedAt time.Time, reports []ServingObservation) error

	// PoolUsageByEnvironment answers a whole page of environments in one query.
	// Asking per environment would be a query per row of the list.
	PoolUsageByEnvironment(ctx context.Context, environmentIDs []uuid.UUID) (map[uuid.UUID]EnvironmentPoolUsage, error)

	// ListLargestPoolShares returns at most limit of the biggest deployments
	// occupying an environment's pool, largest first.
	ListLargestPoolShares(ctx context.Context, environmentID uuid.UUID, limit int) ([]EnvironmentPoolShare, error)

	AppDeletionBlocked(ctx context.Context, tenantID, appID uuid.UUID) (bool, error)
	WorkspaceDeletionBlocked(ctx context.Context, tenantID uuid.UUID) (bool, error)
	ActiveIsolatedTargets(ctx context.Context, environmentID uuid.UUID) ([]IsolatedDeploymentTarget, error)
	ListServingBySourceVersions(ctx context.Context, tenantID, appID uuid.UUID, sourceVersionIDs []uuid.UUID) ([]SourceVersionDeployment, error)
	Names(ctx context.Context, workspaceIDs, appIDs []uuid.UUID) (EnvironmentDeploymentNames, error)
}

// DeploymentTxRepo is available only inside a DeploymentRepo transaction.
type DeploymentTxRepo interface {
	Create(ctx context.Context, deployment *Deployment) error
	GetForUpdate(ctx context.Context, id uuid.UUID) (*Deployment, error)
	GetForUpdateInEnvironment(ctx context.Context, environmentID, deploymentID uuid.UUID) (*Deployment, error)
	DeleteByEnvironment(ctx context.Context, environmentID uuid.UUID) error
	PurgeInactive(ctx context.Context, limit int) (int, error)
	AdmitCandidate(ctx context.Context, cmd AdmitCandidateCmd, licenseCPULimit appdeploy.MilliCPU) error
	// ApplyTransition applies one control-state CAS together with its
	// SubTransitions and the derived assignment revision bump. A CAS miss is
	// (false, nil) with nothing written.
	ApplyTransition(ctx context.Context, deploymentID uuid.UUID, transition DeploymentTransition, sub SubTransitions) (bool, error)
	// SetResourcesWithinEnvironmentPool keeps one deployment's CPU share within
	// its environment pool while updating the requested runner resources.
	SetResourcesWithinEnvironmentPool(
		ctx context.Context,
		cmd AllocateDeploymentResourcesCmd,
		licenseCPULimit appdeploy.MilliCPU,
	) (*DeploymentResourceAllocation, error)
}

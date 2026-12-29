package biz

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

// DeploymentRevision is an immutable desired-runtime revision and its
// lifecycle record for one Deployment. A successful revision may become
// the Deployment's serving revision.
type DeploymentRevision struct {
	ID                          uuid.UUID
	DeploymentID                uuid.UUID
	OperationID                 uuid.UUID
	Status                      appdeploy.RevisionStatus
	Target                      *DeploymentTarget
	ServingAssignmentGeneration int64
	CreatedAt                   time.Time
	FinalizedAt                 *time.Time
}

// DeploymentTarget freezes the runtime target selected by a revision.
type DeploymentTarget struct {
	ArtifactID      uuid.UUID
	SourceVersionID uuid.UUID
	Kind            appdeploy.Kind
	// MemoryMessageLimit is the deepest memory window the graph declares. Nil
	// means the revision predates the field, not that it needs no history.
	MemoryMessageLimit *int
	// FilePolicy is what the DSL lets a run attach. Nil means the revision
	// predates the field, not that it forbids every file.
	FilePolicy *appdeploy.FilePolicy
}

// IsUndeploy reports whether the revision retires what is serving rather than
// deploying something: a revision that names no target has nothing to run.
func (r *DeploymentRevision) IsUndeploy() bool {
	if r == nil {
		return false
	}
	return r.Target == nil
}

func (r *DeploymentRevision) CanServe() bool {
	return r != nil &&
		r.Status == appdeploy.RevisionStatusApplied &&
		r.Target != nil &&
		r.Target.ArtifactID != uuid.Nil
}

func (r *DeploymentRevision) Projection() *RevisionProjection {
	if r == nil {
		return nil
	}
	projection := &RevisionProjection{
		ID:                          r.ID,
		Status:                      r.Status,
		HasTarget:                   r.Target != nil,
		ServingAssignmentGeneration: r.ServingAssignmentGeneration,
	}
	if r.Target != nil && r.Target.ArtifactID != uuid.Nil {
		id := r.Target.ArtifactID
		projection.ArtifactID = &id
	}
	return projection
}

type RevisionEnvValue struct {
	ID         uuid.UUID
	RevisionID uuid.UUID
	// TemplateID is the workflow tool template the value was frozen from, and
	// is empty for the deployed workflow itself. Only a root value is collected
	// from the deploy form; a template value comes from the published workflow
	// that declared it.
	TemplateID             string
	Key                    string
	ValueType              appdeploy.EnvVarValueType
	ValueSource            appdeploy.EnvVarValueSource
	PlaintextValue         string
	EncryptedValue         []byte
	PluginUniqueIdentifier string
	// MaskedValue is how a secret reads in the deploy form. It is sealed at
	// write time because the plaintext is only in hand then; decryption stays
	// confined to runtime materialization.
	MaskedValue string
	CreatedAt   time.Time
}

func (e *RevisionEnvValue) IsSecret() bool {
	return e.ValueType == appdeploy.EnvVarValueTypeSecret
}

type RevisionCredential struct {
	ID           uuid.UUID
	RevisionID   uuid.UUID
	SlotKey      string
	ProviderID   string
	Category     appdeploy.PluginCategory
	CredentialID uuid.UUID
	CreatedAt    time.Time
}

type FailRevisionCmd struct {
	RevisionID  uuid.UUID
	FinalizedAt time.Time
}

type SucceedRevisionCmd struct {
	RevisionID                  uuid.UUID
	ServingAssignmentGeneration int64
	FinalizedAt                 time.Time
}

// MarkRevisionReadyCmd fences the PREPARING to READY promotion on the exact
// deployment generation and candidate role the runner's report named.
type MarkRevisionReadyCmd struct {
	RevisionID           uuid.UUID
	DeploymentID         uuid.UUID
	AssignmentGeneration int64
}

type ArtifactRepo interface {
	data.AttachableTransactionalRepository[ArtifactTxRepo]
	Get(ctx context.Context, id uuid.UUID) (*appdeploy.Artifact, error)
}

// ArtifactTxRepo is available only inside an ArtifactRepo transaction.
type ArtifactTxRepo interface {
	Create(ctx context.Context, tenantID, appID uuid.UUID, artifact *appdeploy.Artifact) (uuid.UUID, error)
}

type DeploymentRevisionRepo interface {
	data.AttachableTransactionalRepository[DeploymentRevisionTxRepo]
	SourceVersionActive(ctx context.Context, tenantID, appID, sourceVersionID uuid.UUID) (bool, error)

	Get(ctx context.Context, id uuid.UUID) (*DeploymentRevision, error)
	ListByIDs(ctx context.Context, ids []uuid.UUID) ([]*DeploymentRevision, error)
	// MarkReady is a CAS: a miss on the revision status, the candidate role or
	// the deployment generation is (false, nil) with nothing written.
	MarkReady(ctx context.Context, cmd MarkRevisionReadyCmd) (bool, error)

	ListEnvValues(ctx context.Context, revisionID uuid.UUID) ([]*RevisionEnvValue, error)

	ListCredentialRefs(ctx context.Context, revisionID uuid.UUID) ([]*RevisionCredential, error)

	LastSucceededSource(ctx context.Context, deploymentID uuid.UUID) (*DeploymentRevision, error)
}

// DeploymentRevisionTxRepo is available only inside a DeploymentRevisionRepo transaction.
type DeploymentRevisionTxRepo interface {
	Create(ctx context.Context, revision *DeploymentRevision, envs []*RevisionEnvValue, refs []*RevisionCredential) error
	GetForUpdate(ctx context.Context, id uuid.UUID) (*DeploymentRevision, error)
	Fail(ctx context.Context, cmd FailRevisionCmd) error
	Succeed(ctx context.Context, cmd SucceedRevisionCmd) error
	DeleteByDeployments(ctx context.Context, deploymentIDs []uuid.UUID) error
}

type DeploymentStateQueryUsecase struct {
	deployments DeploymentRepo
	revisions   DeploymentRevisionRepo
	operations  DeploymentOperationRepo
}

func NewDeploymentStateQueryUsecase(
	deployments DeploymentRepo,
	revisions DeploymentRevisionRepo,
	operations DeploymentOperationRepo,
) *DeploymentStateQueryUsecase {
	return &DeploymentStateQueryUsecase{
		deployments: deployments,
		revisions:   revisions,
		operations:  operations,
	}
}

type DeploymentState struct {
	Deployment       *Deployment
	Projection       DeploymentProjection
	ServingRevision  *DeploymentRevision
	ServingOperation *DeploymentOperation
	LatestOperation  *DeploymentOperation
}

func (uc *DeploymentStateQueryUsecase) ListByApp(
	ctx context.Context,
	tenantID, appID uuid.UUID,
) ([]DeploymentState, error) {
	deployments, err := uc.deployments.ListByApp(ctx, tenantID, appID)
	if err != nil {
		return nil, err
	}
	return uc.load(ctx, deployments)
}

func (uc *DeploymentStateQueryUsecase) ListByApps(
	ctx context.Context,
	tenantIDs, appIDs []uuid.UUID,
) ([]DeploymentState, error) {
	deployments, err := uc.deployments.ListByApps(ctx, tenantIDs, appIDs)
	if err != nil {
		return nil, err
	}
	return uc.load(ctx, deployments)
}

func (uc *DeploymentStateQueryUsecase) ListAll(ctx context.Context) ([]DeploymentState, error) {
	deployments, err := uc.deployments.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	return uc.load(ctx, deployments)
}

func (uc *DeploymentStateQueryUsecase) ListByEnvironment(
	ctx context.Context,
	environmentID uuid.UUID,
) ([]DeploymentState, error) {
	deployments, err := uc.deployments.ListByEnvironment(ctx, environmentID)
	if err != nil {
		return nil, err
	}
	return uc.load(ctx, deployments)
}

func (uc *DeploymentStateQueryUsecase) load(
	ctx context.Context,
	deployments []*Deployment,
) ([]DeploymentState, error) {
	refs := make([]DeploymentRef, 0, len(deployments))
	for _, deployment := range deployments {
		refs = append(refs, deployment.Ref())
	}
	byID, err := servingAndCandidateRevisions(ctx, uc.revisions, deployments)
	if err != nil {
		return nil, err
	}
	latestOperations, err := uc.operations.ListLatestByRefs(ctx, refs)
	if err != nil {
		return nil, err
	}
	views := visibleDeploymentViews(deployments, byID, latestOperations)
	operationsByID, err := uc.operations.ListByIDs(ctx, servingOperationIDs(views))
	if err != nil {
		return nil, err
	}
	states := make([]DeploymentState, 0, len(views))
	for _, view := range views {
		state := DeploymentState{
			Deployment:      view.Deployment,
			Projection:      view.Projection,
			LatestOperation: view.LatestOperation,
		}
		if view.Projection.Serving != nil {
			state.ServingRevision = view.Serving
			state.ServingOperation = operationsByID[view.Serving.OperationID]
		}
		states = append(states, state)
	}
	return states, nil
}

type deploymentView struct {
	Deployment      *Deployment
	Serving         *DeploymentRevision
	Projection      DeploymentProjection
	LatestOperation *DeploymentOperation
}

func visibleDeploymentViews(
	deployments []*Deployment,
	revisionByID map[uuid.UUID]*DeploymentRevision,
	latestOperations map[DeploymentRef]*DeploymentOperation,
) []deploymentView {
	views := make([]deploymentView, 0, len(deployments))
	for _, deployment := range deployments {
		serving := scopedRevision(deployment, deployment.ServingRevisionID, revisionByID)
		candidate := scopedRevision(deployment, deployment.CandidateRevisionID, revisionByID)
		projection := deployment.Projection(serving.Projection(), candidate.Projection())
		latestOperation := latestOperations[deployment.Ref()]
		if projection.Candidate == nil && latestOperation == nil {
			continue
		}
		views = append(views, deploymentView{
			Deployment:      deployment,
			Serving:         serving,
			Projection:      projection,
			LatestOperation: latestOperation,
		})
	}
	return views
}

func servingOperationIDs(views []deploymentView) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(views))
	for _, view := range views {
		if view.Projection.Serving != nil && view.Serving.OperationID != uuid.Nil {
			ids = append(ids, view.Serving.OperationID)
		}
	}
	return ids
}

// servingAndCandidateRevisions loads, in one query, the revision rows the
// deployments' serving and candidate pointers reference, keyed by id for
// scopedRevision. Reading them a deployment at a time costs 2N round trips
// over a list nothing bounds.
func servingAndCandidateRevisions(
	ctx context.Context,
	revisions DeploymentRevisionRepo,
	deployments []*Deployment,
) (map[uuid.UUID]*DeploymentRevision, error) {
	ids := make([]uuid.UUID, 0, len(deployments)*2)
	for _, deployment := range deployments {
		for _, id := range []*uuid.UUID{
			deployment.ServingRevisionID,
			deployment.CandidateRevisionID,
		} {
			if id != nil {
				ids = append(ids, *id)
			}
		}
	}
	byID := make(map[uuid.UUID]*DeploymentRevision, len(ids))
	if len(ids) == 0 {
		return byID, nil
	}
	loaded, err := revisions.ListByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, revision := range loaded {
		byID[revision.ID] = revision
	}
	return byID, nil
}

func scopedRevision(deployment *Deployment, id *uuid.UUID, revisions map[uuid.UUID]*DeploymentRevision) *DeploymentRevision {
	if id == nil {
		return nil
	}
	revision := revisions[*id]
	if revision == nil || revision.DeploymentID != deployment.ID {
		return nil
	}
	return revision
}

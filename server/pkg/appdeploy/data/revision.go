package data

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entdeploymentartifact "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentartifact"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	entcredref "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisioncredentialref"
	entenvvalue "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionenvvalue"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
)

var _ biz.DeploymentRevisionRepo = (*revisionRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.DeploymentRevisionTxRepo] = (*revisionRepo)(nil)

type revisionRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewDeploymentRevisionRepo(enterpriseClient basedata.EnterpriseClient) biz.DeploymentRevisionRepo {
	return &revisionRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *revisionRepo) SourceVersionActive(ctx context.Context, tenantID, appID, sourceVersionID uuid.UUID) (bool, error) {
	active, err := r.client.Deployment.Query().
		Where(
			entdeployment.TenantID(tenantID),
			entdeployment.AppID(appID),
			func(deployments *entsql.Selector) {
				revisions := entsql.Table(entrevision.Table)
				deployments.Where(entsql.Exists(
					entsql.Select(revisions.C(entrevision.FieldID)).
						From(revisions).
						Where(entsql.And(
							entsql.EQ(revisions.C(entrevision.FieldSourceVersionID), sourceVersionID),
							entsql.Or(
								entsql.ColumnsEQ(
									deployments.C(entdeployment.FieldServingRevisionID),
									revisions.C(entrevision.FieldID),
								),
								entsql.ColumnsEQ(
									deployments.C(entdeployment.FieldCandidateRevisionID),
									revisions.C(entrevision.FieldID),
								),
							),
						)),
				))
			},
		).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check active deployments by source version: %w", err)
	}
	return active, nil
}

func (r *revisionRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.DeploymentRevisionTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start deployment revision transaction: %w", err)
	}
	return &revisionRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *revisionRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *revisionRepo) Unwrap() biz.DeploymentRevisionTxRepo {
	return r
}

func (r *revisionRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.DeploymentRevisionTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.DeploymentRevisionTxRepo {
		return &revisionRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *revisionRepo) Create(ctx context.Context, revision *biz.DeploymentRevision, envs []*biz.RevisionEnvValue, refs []*biz.RevisionCredential) error {
	if err := validateNewRevision(revision, envs, refs); err != nil {
		return err
	}
	for _, value := range envs {
		if value == nil ||
			value.ID == uuid.Nil ||
			value.RevisionID != revision.ID ||
			value.Key == "" ||
			!value.ValueType.Valid() ||
			!value.ValueSource.Valid() {
			return biz.ErrInvalidArgument
		}
		if value.IsSecret() {
			if len(value.EncryptedValue) == 0 || value.PlaintextValue != "" {
				return fmt.Errorf("secret revision environment value must be encrypted: %w", biz.ErrInvalidArgument)
			}
		} else if len(value.EncryptedValue) != 0 {
			return fmt.Errorf("non-secret revision environment value must not be encrypted: %w", biz.ErrInvalidArgument)
		}
		hasPlugin := strings.TrimSpace(value.PluginUniqueIdentifier) != ""
		if value.ValueType != appdeploy.EnvVarValueTypeLLM && hasPlugin {
			return fmt.Errorf("revision environment plugin does not match value type: %w", biz.ErrInvalidArgument)
		}
	}
	for _, ref := range refs {
		if ref == nil || ref.ID == uuid.Nil || ref.RevisionID != revision.ID || ref.CredentialID == uuid.Nil {
			return biz.ErrInvalidArgument
		}
	}
	deployment, err := r.client.Deployment.Query().
		Where(entdeployment.ID(revision.DeploymentID)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrDeploymentNotFound
		}
		return fmt.Errorf("check revision deployment: %w", err)
	}
	if revision.Target != nil {
		exists, err := r.client.DeploymentArtifact.Query().
			Where(
				entdeploymentartifact.ID(revision.Target.ArtifactID),
				entdeploymentartifact.TenantID(deployment.TenantID),
				entdeploymentartifact.AppID(deployment.AppID),
			).
			Exist(ctx)
		if err != nil {
			return fmt.Errorf("check revision artifact: %w", err)
		}
		if !exists {
			return biz.ErrArtifactCorrupted
		}
	}
	var artifactID, sourceVersionID *uuid.UUID
	var memoryMessageLimit *int
	var kind appdeploy.Kind
	if revision.Target != nil {
		artifactID = &revision.Target.ArtifactID
		sourceVersionID = &revision.Target.SourceVersionID
		memoryMessageLimit = revision.Target.MemoryMessageLimit
		kind = revision.Target.Kind
	}
	create := r.client.DeploymentRevision.Create().
		SetID(revision.ID).
		SetDeploymentID(revision.DeploymentID).
		SetOperationID(revision.OperationID).
		SetStatus(revision.Status).
		SetNillableArtifactID(artifactID).
		SetNillableSourceVersionID(sourceVersionID).
		SetNillableMemoryMessageLimit(memoryMessageLimit).
		SetCreatedAt(revision.CreatedAt)
	if revision.Target != nil {
		create.SetKind(string(kind))
		if revision.Target.FilePolicy != nil {
			create.SetFilePolicy(revision.Target.FilePolicy)
		}
	}
	if revision.FinalizedAt != nil {
		create.SetFinalizedAt(*revision.FinalizedAt)
	}
	if err := create.Exec(ctx); err != nil {
		return fmt.Errorf("create deployment revision: %w", err)
	}

	if len(envs) > 0 {
		builders := make([]*enterprise_ent.RevisionEnvValueCreate, 0, len(envs))
		for _, value := range envs {
			builder := r.client.RevisionEnvValue.Create().
				SetID(value.ID).
				SetRevisionID(value.RevisionID).
				SetTemplateID(value.TemplateID).
				SetKey(value.Key).
				SetValueType(value.ValueType).
				SetValueSource(value.ValueSource).
				SetPluginUniqueIdentifier(value.PluginUniqueIdentifier).
				SetCreatedAt(value.CreatedAt)
			if len(value.EncryptedValue) > 0 {
				builder.SetEncryptedValue(value.EncryptedValue).SetMaskedValue(value.MaskedValue)
			} else {
				builder.SetPlaintextValue(value.PlaintextValue)
			}
			builders = append(builders, builder)
		}
		if err := r.client.RevisionEnvValue.CreateBulk(builders...).Exec(ctx); err != nil {
			if enterprise_ent.IsConstraintError(err) {
				return biz.ErrEnvVarKeyConflict
			}
			return fmt.Errorf("create revision environment values: %w", err)
		}
	}

	if len(refs) > 0 {
		builders := make([]*enterprise_ent.RevisionCredentialRefCreate, 0, len(refs))
		for _, ref := range refs {
			builders = append(builders, r.client.RevisionCredentialRef.Create().
				SetID(ref.ID).
				SetRevisionID(ref.RevisionID).
				SetSlotKey(ref.SlotKey).
				SetProviderID(ref.ProviderID).
				SetCategory(ref.Category).
				SetCredentialID(ref.CredentialID).
				SetCreatedAt(ref.CreatedAt))
		}
		if err := r.client.RevisionCredentialRef.CreateBulk(builders...).Exec(ctx); err != nil {
			return fmt.Errorf("create revision credential references: %w", err)
		}
	}
	return nil
}

func (r *revisionRepo) Get(ctx context.Context, id uuid.UUID) (*biz.DeploymentRevision, error) {
	return r.get(ctx, id, false)
}

func (r *revisionRepo) GetForUpdate(ctx context.Context, id uuid.UUID) (*biz.DeploymentRevision, error) {
	return r.get(ctx, id, true)
}

func (r *revisionRepo) get(ctx context.Context, id uuid.UUID, forUpdate bool) (*biz.DeploymentRevision, error) {
	query := r.client.DeploymentRevision.Query().Where(entrevision.ID(id))
	if forUpdate {
		query.Where(func(selector *entsql.Selector) { lockSelector(selector) })
	}
	row, err := query.Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrRevisionNotFound
		}
		return nil, fmt.Errorf("get deployment revision: %w", err)
	}
	revision, err := toDeploymentRevision(row)
	if err != nil {
		return nil, fmt.Errorf("map deployment revision: %w", err)
	}
	return revision, nil
}

func (r *revisionRepo) ListByIDs(ctx context.Context, ids []uuid.UUID) ([]*biz.DeploymentRevision, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.client.DeploymentRevision.Query().
		Where(entrevision.IDIn(ids...)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployment revisions by ids: %w", err)
	}
	revisions, err := toDeploymentRevisions(rows)
	if err != nil {
		return nil, fmt.Errorf("map deployment revisions by ids: %w", err)
	}
	return revisions, nil
}

func (r *revisionRepo) Fail(ctx context.Context, cmd biz.FailRevisionCmd) error {
	if cmd.RevisionID == uuid.Nil || cmd.FinalizedAt.IsZero() {
		return biz.ErrInvalidArgument
	}
	update := r.client.DeploymentRevision.Update().
		Where(
			entrevision.ID(cmd.RevisionID),
			entrevision.StatusIn(appdeploy.RevisionStatusPreparing, appdeploy.RevisionStatusReady),
		).
		SetStatus(appdeploy.RevisionStatusFailed).
		SetFinalizedAt(persistedTime(cmd.FinalizedAt))
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("fail deployment revision: %w", err)
	}
	if n != 0 {
		return nil
	}
	revision, err := r.client.DeploymentRevision.Get(ctx, cmd.RevisionID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrRevisionNotFound
		}
		return fmt.Errorf("check deployment revision existence: %w", err)
	}
	if revision.Status == appdeploy.RevisionStatusFailed {
		return nil
	}
	return biz.ErrRevisionAlreadyTerminal
}

func (r *revisionRepo) MarkReady(ctx context.Context, cmd biz.MarkRevisionReadyCmd) (bool, error) {
	n, err := r.client.DeploymentRevision.Update().
		Where(
			entrevision.ID(cmd.RevisionID),
			entrevision.DeploymentID(cmd.DeploymentID),
			entrevision.StatusEQ(appdeploy.RevisionStatusPreparing),
			func(selector *entsql.Selector) {
				deployments := entsql.Table(entdeployment.Table)
				selector.Where(entsql.Exists(entsql.Select().From(deployments).Where(entsql.And(
					entsql.EQ(deployments.C(entdeployment.FieldID), cmd.DeploymentID),
					entsql.EQ(deployments.C(entdeployment.FieldGeneration), cmd.AssignmentGeneration),
					entsql.EQ(deployments.C(entdeployment.FieldCandidateRevisionID), cmd.RevisionID),
				))))
			},
		).
		SetStatus(appdeploy.RevisionStatusReady).
		Save(ctx)
	if err != nil {
		return false, fmt.Errorf("mark deployment revision ready: %w", err)
	}
	return n != 0, nil
}

func (r *revisionRepo) Succeed(ctx context.Context, cmd biz.SucceedRevisionCmd) error {
	if cmd.RevisionID == uuid.Nil || cmd.FinalizedAt.IsZero() || cmd.ServingAssignmentGeneration < 0 {
		return biz.ErrInvalidArgument
	}
	update := r.client.DeploymentRevision.Update().
		Where(
			entrevision.ID(cmd.RevisionID),
			entrevision.StatusEQ(appdeploy.RevisionStatusReady),
		).
		SetStatus(appdeploy.RevisionStatusApplied).
		SetFinalizedAt(persistedTime(cmd.FinalizedAt))
	if cmd.ServingAssignmentGeneration > 0 {
		update.Where(entrevision.ArtifactIDNotNil()).SetServingAssignmentGeneration(cmd.ServingAssignmentGeneration)
	} else {
		update.Where(entrevision.ArtifactIDIsNil())
	}
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("succeed ready deployment revision: %w", err)
	}
	if n != 0 {
		return nil
	}
	return r.classifySucceededRevision(ctx, cmd.RevisionID)
}

func (r *revisionRepo) classifySucceededRevision(ctx context.Context, revisionID uuid.UUID) error {
	revision, err := r.client.DeploymentRevision.Get(ctx, revisionID)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrRevisionNotFound
		}
		return fmt.Errorf("get deployment revision: %w", err)
	}
	if revision.Status == appdeploy.RevisionStatusApplied {
		return nil
	}
	return biz.ErrRevisionAlreadyTerminal
}

func (r *revisionRepo) ListEnvValues(ctx context.Context, revisionID uuid.UUID) ([]*biz.RevisionEnvValue, error) {
	rows, err := r.client.RevisionEnvValue.Query().
		Where(entenvvalue.RevisionID(revisionID)).
		Order(enterprise_ent.Asc(entenvvalue.FieldTemplateID), enterprise_ent.Asc(entenvvalue.FieldKey)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list revision environment values: %w", err)
	}
	items := make([]*biz.RevisionEnvValue, 0, len(rows))
	for _, row := range rows {
		items = append(items, toRevisionEnvValue(row))
	}
	return items, nil
}

func (r *revisionRepo) ListCredentialRefs(ctx context.Context, revisionID uuid.UUID) ([]*biz.RevisionCredential, error) {
	rows, err := r.client.RevisionCredentialRef.Query().
		Where(entcredref.RevisionID(revisionID)).
		Order(enterprise_ent.Asc(entcredref.FieldSlotKey)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list revision credential references: %w", err)
	}
	items := make([]*biz.RevisionCredential, 0, len(rows))
	for _, row := range rows {
		items = append(items, toRevisionCredentialRef(row))
	}
	return items, nil
}

func (r *revisionRepo) LastSucceededSource(ctx context.Context, deploymentID uuid.UUID) (*biz.DeploymentRevision, error) {
	row, err := r.client.DeploymentRevision.Query().
		Where(
			entrevision.DeploymentID(deploymentID),
			entrevision.StatusEQ(appdeploy.RevisionStatusApplied),
			entrevision.ArtifactIDNotNil(),
		).
		Order(enterprise_ent.Desc(entrevision.FieldCreatedAt), enterprise_ent.Desc(entrevision.FieldID)).
		First(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrRevisionNotFound
		}
		return nil, fmt.Errorf("get last succeeded revision source: %w", err)
	}
	revision, err := toDeploymentRevision(row)
	if err != nil {
		return nil, fmt.Errorf("map last succeeded revision source: %w", err)
	}
	return revision, nil
}

func (r *revisionRepo) DeleteByDeployments(ctx context.Context, deploymentIDs []uuid.UUID) error {
	if len(deploymentIDs) == 0 {
		return nil
	}
	revisionIDs, err := r.client.DeploymentRevision.Query().
		Where(entrevision.DeploymentIDIn(deploymentIDs...)).
		Order(enterprise_ent.Asc(entrevision.FieldID)).
		IDs(ctx)
	if err != nil {
		return fmt.Errorf("list revision ids for deletion: %w", err)
	}
	return deleteRevisionsByIDs(ctx, r.client, revisionIDs)
}

func deleteRevisionsByIDs(ctx context.Context, client *enterprise_ent.Client, revisionIDs []uuid.UUID) error {
	if len(revisionIDs) == 0 {
		return nil
	}
	retiring, err := client.RevisionRetirement.Query().
		Where(
			entretirement.RevisionIDIn(revisionIDs...),
			entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
		).
		Exist(ctx)
	if err != nil {
		return fmt.Errorf("check active revision retirements before deletion: %w", err)
	}
	if retiring {
		return fmt.Errorf("delete active retiring revision: %w", biz.ErrDeploymentConflict)
	}
	artifactIDs := make([]uuid.UUID, 0)
	seenArtifactIDs := make(map[uuid.UUID]struct{})
	if err := forEachUUIDBatch(revisionIDs, func(ids []uuid.UUID) error {
		rows, err := client.DeploymentRevision.Query().
			Where(entrevision.IDIn(ids...), entrevision.ArtifactIDNotNil()).
			Select(entrevision.FieldArtifactID).
			All(ctx)
		if err != nil {
			return fmt.Errorf("list revision artifact ids for deletion: %w", err)
		}
		for _, row := range rows {
			if row.ArtifactID == nil {
				continue
			}
			id := *row.ArtifactID
			if _, ok := seenArtifactIDs[id]; ok {
				continue
			}
			seenArtifactIDs[id] = struct{}{}
			artifactIDs = append(artifactIDs, id)
		}
		return nil
	}); err != nil {
		return err
	}
	slices.SortFunc(artifactIDs, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if err := forEachUUIDBatch(artifactIDs, func(ids []uuid.UUID) error {
		if _, err := client.DeploymentArtifact.Query().
			Where(
				entdeploymentartifact.IDIn(ids...),
				func(selector *entsql.Selector) { lockSelector(selector) },
			).
			Order(enterprise_ent.Asc(entdeploymentartifact.FieldID)).
			IDs(ctx); err != nil {
			return fmt.Errorf("lock deployment artifacts for deletion: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := forEachUUIDBatch(revisionIDs, func(ids []uuid.UUID) error {
		if _, err := client.RevisionEnvValue.Delete().Where(entenvvalue.RevisionIDIn(ids...)).Exec(ctx); err != nil {
			return fmt.Errorf("delete revision environment values: %w", err)
		}
		if _, err := client.RevisionCredentialRef.Delete().Where(entcredref.RevisionIDIn(ids...)).Exec(ctx); err != nil {
			return fmt.Errorf("delete revision credential references: %w", err)
		}
		if _, err := client.DeploymentRevision.Delete().Where(entrevision.IDIn(ids...)).Exec(ctx); err != nil {
			return fmt.Errorf("delete deployment revisions: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := forEachUUIDBatch(artifactIDs, func(ids []uuid.UUID) error {
		rows, err := client.DeploymentRevision.Query().
			Where(entrevision.ArtifactIDIn(ids...)).
			Select(entrevision.FieldArtifactID).
			All(ctx)
		if err != nil {
			return fmt.Errorf("check deployment artifact references: %w", err)
		}
		referenced := make(map[uuid.UUID]struct{}, len(rows))
		for _, row := range rows {
			if row.ArtifactID != nil {
				referenced[*row.ArtifactID] = struct{}{}
			}
		}
		unreferenced := make([]uuid.UUID, 0, len(ids))
		for _, id := range ids {
			if _, ok := referenced[id]; !ok {
				unreferenced = append(unreferenced, id)
			}
		}
		if len(unreferenced) == 0 {
			return nil
		}
		if _, err := client.DeploymentArtifact.Delete().
			Where(entdeploymentartifact.IDIn(unreferenced...)).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete unreferenced deployment artifact: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	return nil
}

const deleteBatchSize = 1000

func forEachUUIDBatch(ids []uuid.UUID, fn func([]uuid.UUID) error) error {
	for start := 0; start < len(ids); start += deleteBatchSize {
		end := min(start+deleteBatchSize, len(ids))
		if err := fn(ids[start:end]); err != nil {
			return err
		}
	}
	return nil
}

type revisionDataIntegrityError struct {
	revisionID uuid.UUID
	reason     string
}

func (e *revisionDataIntegrityError) Error() string {
	return fmt.Sprintf("deployment revision %s is corrupt: %s", e.revisionID, e.reason)
}

func validateNewRevision(
	revision *biz.DeploymentRevision,
	envs []*biz.RevisionEnvValue,
	refs []*biz.RevisionCredential,
) error {
	if revision == nil || revision.ID == uuid.Nil || revision.DeploymentID == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	if revision.OperationID == uuid.Nil {
		return fmt.Errorf("new revision must reference a deployment operation: %w", biz.ErrInvalidArgument)
	}
	if revision.FinalizedAt != nil ||
		revision.ServingAssignmentGeneration != 0 {
		return fmt.Errorf("new revision must not be finalized: %w", biz.ErrInvalidArgument)
	}
	if revision.IsUndeploy() {
		if revision.Status != appdeploy.RevisionStatusReady {
			return fmt.Errorf("targetless revision must start ready: %w", biz.ErrInvalidArgument)
		}
		if len(envs) > 0 || len(refs) > 0 {
			return fmt.Errorf("targetless revision forbids runtime payload: %w", biz.ErrInvalidArgument)
		}
		return nil
	}
	if revision.Status != appdeploy.RevisionStatusPreparing {
		return fmt.Errorf("target revision must start preparing: %w", biz.ErrInvalidArgument)
	}
	if !completeDeploymentTarget(revision.Target) {
		return fmt.Errorf("revision target is incomplete: %w", biz.ErrInvalidArgument)
	}
	return nil
}

func validateStoredRevision(revision *biz.DeploymentRevision) error {
	corrupt := func(reason string) error {
		return &revisionDataIntegrityError{revisionID: revision.ID, reason: reason}
	}
	if revision.OperationID == uuid.Nil {
		return corrupt("missing deployment operation")
	}
	if revision.IsUndeploy() && revision.Status == appdeploy.RevisionStatusPreparing {
		return corrupt("targetless revision is preparing")
	}
	switch revision.Status {
	case appdeploy.RevisionStatusPreparing, appdeploy.RevisionStatusReady:
		if revision.FinalizedAt != nil || revision.ServingAssignmentGeneration != 0 {
			return corrupt("active revision has terminal fields")
		}
	case appdeploy.RevisionStatusApplied:
		if revision.FinalizedAt == nil {
			return corrupt("succeeded revision has invalid terminal fields")
		}
		if !revision.IsUndeploy() && revision.ServingAssignmentGeneration <= 0 {
			return corrupt("serving revision has no serving generation")
		}
		if revision.IsUndeploy() && revision.ServingAssignmentGeneration != 0 {
			return corrupt("undeploy revision has a serving generation")
		}
	case appdeploy.RevisionStatusFailed:
		if revision.FinalizedAt == nil || revision.ServingAssignmentGeneration != 0 {
			return corrupt("failed revision has invalid terminal fields")
		}
	default:
		return corrupt("unknown status")
	}
	return nil
}

func toDeploymentRevisions(rows []*enterprise_ent.DeploymentRevision) ([]*biz.DeploymentRevision, error) {
	items := make([]*biz.DeploymentRevision, 0, len(rows))
	for _, row := range rows {
		revision, err := toDeploymentRevision(row)
		if err != nil {
			return nil, err
		}
		items = append(items, revision)
	}
	return items, nil
}

func toDeploymentRevision(row *enterprise_ent.DeploymentRevision) (*biz.DeploymentRevision, error) {
	revision := &biz.DeploymentRevision{
		ID:           row.ID,
		DeploymentID: row.DeploymentID,
		OperationID:  row.OperationID,
		Status:       row.Status,
		CreatedAt:    row.CreatedAt.UTC(),
	}
	if row.ServingAssignmentGeneration != nil {
		revision.ServingAssignmentGeneration = *row.ServingAssignmentGeneration
	}
	targetFields := 0
	if row.ArtifactID != nil {
		targetFields++
	}
	if row.SourceVersionID != nil {
		targetFields++
	}
	if row.Kind != "" {
		targetFields++
	}
	if targetFields != 0 {
		if targetFields != 3 {
			return nil, &revisionDataIntegrityError{revisionID: row.ID, reason: "target fields are partially populated"}
		}
		revision.Target = &biz.DeploymentTarget{
			ArtifactID:      *row.ArtifactID,
			SourceVersionID: *row.SourceVersionID,
			Kind:            appdeploy.Kind(row.Kind),
			// Left out of the completeness count on purpose: revisions
			// written before the column exists carry a null here.
			MemoryMessageLimit: row.MemoryMessageLimit,
			FilePolicy:         row.FilePolicy,
		}
		if !completeDeploymentTarget(revision.Target) {
			return nil, &revisionDataIntegrityError{revisionID: row.ID, reason: "target fields are invalid"}
		}
	}
	revision.FinalizedAt = cloneTime(row.FinalizedAt)
	if err := validateStoredRevision(revision); err != nil {
		return nil, err
	}
	return revision, nil
}

func toRevisionEnvValue(row *enterprise_ent.RevisionEnvValue) *biz.RevisionEnvValue {
	return &biz.RevisionEnvValue{
		ID:                     row.ID,
		RevisionID:             row.RevisionID,
		TemplateID:             row.TemplateID,
		Key:                    row.Key,
		ValueType:              row.ValueType,
		ValueSource:            row.ValueSource,
		PlaintextValue:         row.PlaintextValue,
		MaskedValue:            row.MaskedValue,
		EncryptedValue:         row.EncryptedValue,
		PluginUniqueIdentifier: row.PluginUniqueIdentifier,
		CreatedAt:              row.CreatedAt.UTC(),
	}
}

func toRevisionCredentialRef(row *enterprise_ent.RevisionCredentialRef) *biz.RevisionCredential {
	return &biz.RevisionCredential{
		ID:           row.ID,
		RevisionID:   row.RevisionID,
		SlotKey:      row.SlotKey,
		ProviderID:   row.ProviderID,
		Category:     row.Category,
		CredentialID: row.CredentialID,
		CreatedAt:    row.CreatedAt.UTC(),
	}
}

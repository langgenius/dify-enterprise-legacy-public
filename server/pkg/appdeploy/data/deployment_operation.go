package data

import (
	"context"
	"fmt"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entoperation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
	entenvironment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

var _ biz.DeploymentOperationRepo = (*deploymentOperationRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.DeploymentOperationTxRepo] = (*deploymentOperationRepo)(nil)

type deploymentOperationRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewDeploymentOperationRepo(enterpriseClient basedata.EnterpriseClient) biz.DeploymentOperationRepo {
	return &deploymentOperationRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *deploymentOperationRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.DeploymentOperationTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start deployment operation transaction: %w", err)
	}
	return &deploymentOperationRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *deploymentOperationRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *deploymentOperationRepo) Unwrap() biz.DeploymentOperationTxRepo {
	return r
}

func (r *deploymentOperationRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.DeploymentOperationTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.DeploymentOperationTxRepo {
		return &deploymentOperationRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *deploymentOperationRepo) CreateProcessing(ctx context.Context, operation *biz.DeploymentOperation) error {
	if err := validateProcessingOperation(operation); err != nil {
		return err
	}
	if r.transaction == nil {
		return basedata.WithTx(ctx, r, func(ctx context.Context, operations biz.DeploymentOperationTxRepo) error {
			return operations.CreateProcessing(ctx, operation)
		})
	}
	_, err := r.client.Environment.Query().
		Where(entenvironment.ID(operation.EnvironmentID)).
		Where(func(selector *entsql.Selector) { lockSelector(selector) }).
		Only(ctx)
	if err != nil && !basedata.IsNotFound(err) {
		return fmt.Errorf("lock deployment operation environment: %w", err)
	}
	create := r.client.DeploymentOperation.Create().
		SetID(operation.ID).
		SetTenantID(operation.TenantID).
		SetTenantName(operation.TenantName).
		SetOperatorType(entoperation.OperatorType(operation.OperatorType)).
		SetNillableOperatorID(operation.OperatorID).
		SetNillableOperatorName(operation.OperatorName).
		SetAppID(operation.AppID).
		SetAppName(operation.AppName).
		SetEnvironmentID(operation.EnvironmentID).
		SetSourceVersionID(operation.SourceVersionID).
		SetOperationType(entoperation.OperationType(operation.Type)).
		SetStatus(entoperation.Status(operation.Status)).
		SetRequestedAt(persistedTime(operation.RequestedAt))
	if err := create.Exec(ctx); err != nil {
		if enterprise_ent.IsConstraintError(err) {
			return biz.ErrDeploymentOperationConflict
		}
		return fmt.Errorf("create deployment operation: %w", err)
	}
	return nil
}

func validateProcessingOperation(operation *biz.DeploymentOperation) error {
	if operation == nil ||
		operation.ID == uuid.Nil ||
		operation.TenantID == uuid.Nil ||
		operation.AppID == uuid.Nil ||
		operation.EnvironmentID == uuid.Nil ||
		operation.SourceVersionID == uuid.Nil ||
		operation.TenantName == "" ||
		operation.AppName == "" ||
		!operation.OperatorType.Valid() ||
		!operation.Type.Valid() ||
		operation.Status != biz.DeploymentOperationStatusProcessing ||
		operation.FailureCode != nil ||
		operation.EnvironmentName != nil ||
		operation.SourceVersion != nil ||
		operation.SourceVersionName != nil ||
		operation.RequestedAt.IsZero() ||
		operation.StartedAt != nil ||
		operation.FinalizedAt != nil {
		return biz.ErrInvalidArgument
	}
	if operation.OperatorType != biz.DeploymentOperatorTypeSystem &&
		(operation.OperatorID == nil || *operation.OperatorID == uuid.Nil) {
		return biz.ErrInvalidArgument
	}
	if operation.OperatorID != nil && *operation.OperatorID == uuid.Nil {
		return biz.ErrInvalidArgument
	}
	return nil
}

func (r *deploymentOperationRepo) MarkDeploying(ctx context.Context, cmd biz.MarkDeploymentOperationDeployingCmd) error {
	update := r.client.DeploymentOperation.Update().
		Where(
			entoperation.ID(cmd.ID),
			entoperation.StatusEQ(entoperation.StatusProcessing),
		).
		SetStatus(entoperation.StatusDeploying).
		SetStartedAt(persistedTime(cmd.StartedAt))
	setDeploymentOperationSnapshot(update, cmd.Snapshot)
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("mark deployment operation deploying: %w", err)
	}
	if n != 0 {
		return nil
	}
	return r.classifyDeploying(ctx, cmd)
}

func (r *deploymentOperationRepo) FailProcessing(ctx context.Context, cmd biz.FinalizeDeploymentOperationCmd) error {
	if err := cmd.ValidateFailure(); err != nil {
		return err
	}
	return r.finalize(ctx, cmd, biz.DeploymentOperationStatusProcessing, biz.DeploymentOperationStatusFailed)
}

func (r *deploymentOperationRepo) Fail(ctx context.Context, cmd biz.FinalizeDeploymentOperationCmd) error {
	if err := cmd.ValidateFailure(); err != nil {
		return err
	}
	return r.finalize(ctx, cmd, biz.DeploymentOperationStatusDeploying, biz.DeploymentOperationStatusFailed)
}

func (r *deploymentOperationRepo) Succeed(ctx context.Context, cmd biz.FinalizeDeploymentOperationCmd) error {
	if err := cmd.ValidateSuccess(); err != nil {
		return err
	}
	return r.finalize(ctx, cmd, biz.DeploymentOperationStatusDeploying, biz.DeploymentOperationStatusSucceeded)
}

func (r *deploymentOperationRepo) finalize(
	ctx context.Context,
	cmd biz.FinalizeDeploymentOperationCmd,
	from biz.DeploymentOperationStatus,
	to biz.DeploymentOperationStatus,
) error {
	update := r.client.DeploymentOperation.Update().
		Where(
			entoperation.ID(cmd.ID),
			entoperation.StatusEQ(entoperation.Status(from)),
		).
		SetStatus(entoperation.Status(to)).
		SetFinalizedAt(persistedTime(cmd.FinalizedAt))
	if from == biz.DeploymentOperationStatusProcessing {
		setDeploymentOperationSnapshot(update, cmd.Snapshot)
	}
	if cmd.Failure != nil {
		update.SetFailureCode(entoperation.FailureCode(cmd.Failure.Code))
		if cmd.Failure.Message != "" {
			update.SetFailureMessage(cmd.Failure.Message)
		}
	}
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("finalize deployment operation: %w", err)
	}
	if n != 0 {
		return nil
	}
	return r.classifyTerminal(ctx, cmd, to)
}

func setDeploymentOperationSnapshot(
	update *enterprise_ent.DeploymentOperationUpdate,
	snapshot biz.DeploymentOperationSnapshot,
) {
	update.
		SetNillableEnvironmentName(snapshot.EnvironmentName).
		SetNillableSourceVersion(snapshot.SourceVersion).
		SetNillableSourceVersionName(snapshot.SourceVersionName).
		SetNillableSourceVersionNumber(snapshot.SourceVersionNumber).
		SetNillableSourceDslHash(snapshot.SourceDSLHash)
}

func (r *deploymentOperationRepo) classifyDeploying(
	ctx context.Context,
	cmd biz.MarkDeploymentOperationDeployingCmd,
) error {
	row, err := r.client.DeploymentOperation.Query().
		Where(entoperation.ID(cmd.ID)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrDeploymentOperationNotFound
		}
		return fmt.Errorf("check deployment operation transition: %w", err)
	}
	operation := toDeploymentOperation(row)
	if operation.Status != biz.DeploymentOperationStatusDeploying ||
		operation.StartedAt == nil ||
		!operation.StartedAt.Equal(persistedTime(cmd.StartedAt)) ||
		!deploymentOperationSnapshotEqual(operation, cmd.Snapshot) {
		return biz.ErrDeploymentOperationConflict
	}
	return nil
}

func (r *deploymentOperationRepo) classifyTerminal(
	ctx context.Context,
	cmd biz.FinalizeDeploymentOperationCmd,
	expected biz.DeploymentOperationStatus,
) error {
	row, err := r.client.DeploymentOperation.Query().
		Where(entoperation.ID(cmd.ID)).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.ErrDeploymentOperationNotFound
		}
		return fmt.Errorf("check terminal deployment operation transition: %w", err)
	}
	operation := toDeploymentOperation(row)
	if operation.Status != expected ||
		operation.FinalizedAt == nil ||
		!deploymentOperationFailureCodeEqual(operation, cmd.Failure) {
		return biz.ErrDeploymentOperationConflict
	}
	return nil
}

func deploymentOperationSnapshotEqual(
	operation *biz.DeploymentOperation,
	snapshot biz.DeploymentOperationSnapshot,
) bool {
	return pointerEqual(operation.EnvironmentName, snapshot.EnvironmentName) &&
		pointerEqual(operation.SourceVersion, snapshot.SourceVersion) &&
		pointerEqual(operation.SourceVersionName, snapshot.SourceVersionName) &&
		pointerEqual(operation.SourceVersionNumber, snapshot.SourceVersionNumber) &&
		pointerEqual(operation.SourceDSLHash, snapshot.SourceDSLHash)
}

// deploymentOperationFailureCodeEqual decides whether a row that lost the update
// race already carries this command's outcome. The message is left out: a retry
// reporting the same code may word it differently.
func deploymentOperationFailureCodeEqual(
	operation *biz.DeploymentOperation,
	failure *biz.DeploymentOperationFailure,
) bool {
	if failure == nil {
		return operation.FailureCode == nil
	}
	return operation.FailureCode != nil && *operation.FailureCode == failure.Code
}

func pointerEqual[T comparable](left, right *T) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

func (r *deploymentOperationRepo) FailActiveByEnvironment(
	ctx context.Context,
	cmd biz.FailDeploymentOperationsByEnvironmentCmd,
) (int, error) {
	failed, err := r.client.DeploymentOperation.Update().
		Where(
			entoperation.EnvironmentID(cmd.EnvironmentID),
			entoperation.StatusIn(entoperation.StatusProcessing, entoperation.StatusDeploying),
		).
		SetStatus(entoperation.StatusFailed).
		SetFailureCode(entoperation.FailureCodeTARGET_ENVIRONMENT_REMOVED).
		SetFinalizedAt(persistedTime(cmd.FinalizedAt)).
		Save(ctx)
	if err != nil {
		return 0, fmt.Errorf("fail active deployment operations by environment: %w", err)
	}
	return failed, nil
}

func (r *deploymentOperationRepo) Get(ctx context.Context, id uuid.UUID) (*biz.DeploymentOperation, error) {
	return r.get(ctx, id, false)
}

func (r *deploymentOperationRepo) GetForUpdate(ctx context.Context, id uuid.UUID) (*biz.DeploymentOperation, error) {
	return r.get(ctx, id, true)
}

func (r *deploymentOperationRepo) LatestForUpdate(
	ctx context.Context,
	ref biz.DeploymentRef,
) (*biz.DeploymentOperation, error) {
	row, err := r.client.DeploymentOperation.Query().
		Where(
			entoperation.TenantID(ref.TenantID),
			entoperation.AppID(ref.AppID),
			entoperation.EnvironmentID(ref.EnvironmentID),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Order(
			enterprise_ent.Desc(entoperation.FieldRequestedAt),
			enterprise_ent.Desc(entoperation.FieldID),
		).
		First(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentOperationNotFound
		}
		return nil, fmt.Errorf("get latest deployment operation: %w", err)
	}
	return toDeploymentOperation(row), nil
}

func (r *deploymentOperationRepo) get(ctx context.Context, id uuid.UUID, forUpdate bool) (*biz.DeploymentOperation, error) {
	query := r.client.DeploymentOperation.Query().Where(entoperation.ID(id))
	if forUpdate {
		query.Where(func(selector *entsql.Selector) { lockSelector(selector) })
	}
	row, err := query.Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrDeploymentOperationNotFound
		}
		return nil, fmt.Errorf("get deployment operation: %w", err)
	}
	return toDeploymentOperation(row), nil
}

func (r *deploymentOperationRepo) ListPage(
	ctx context.Context,
	selector biz.DeploymentOperationSelector,
	page pagination.PageOption,
) ([]*biz.DeploymentOperation, int, error) {
	page = pagination.NormalizePageOption(page, 20)
	query := r.operationQuery(selector)
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count deployment operations: %w", err)
	}
	rows, err := query.
		Order(
			enterprise_ent.Desc(entoperation.FieldRequestedAt),
			enterprise_ent.Desc(entoperation.FieldID),
		).
		Offset(pagination.CalcOffset(page.PageNumber, page.ResultPerPage)).
		Limit(int(page.ResultPerPage)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list deployment operations: %w", err)
	}
	return toDeploymentOperations(rows), total, nil
}

func (r *deploymentOperationRepo) CountByEnvironment(
	ctx context.Context,
	selector biz.DeploymentOperationSelector,
) (map[uuid.UUID]int64, error) {
	var buckets []struct {
		EnvironmentID uuid.UUID `json:"environment_id"`
		Count         int       `json:"count"`
	}
	err := r.operationQuery(selector).
		GroupBy(entoperation.FieldEnvironmentID).
		Aggregate(enterprise_ent.Count()).
		Scan(ctx, &buckets)
	if err != nil {
		return nil, fmt.Errorf("count deployment operations by environment: %w", err)
	}
	out := make(map[uuid.UUID]int64, len(buckets))
	for _, bucket := range buckets {
		out[bucket.EnvironmentID] = int64(bucket.Count)
	}
	return out, nil
}

func (r *deploymentOperationRepo) operationQuery(selector biz.DeploymentOperationSelector) *enterprise_ent.DeploymentOperationQuery {
	query := r.client.DeploymentOperation.Query()
	if len(selector.TenantIDs) > 0 {
		query.Where(entoperation.TenantIDIn(selector.TenantIDs...))
	}
	if len(selector.AppIDs) > 0 {
		query.Where(entoperation.AppIDIn(selector.AppIDs...))
	}
	if len(selector.EnvironmentIDs) > 0 {
		query.Where(entoperation.EnvironmentIDIn(selector.EnvironmentIDs...))
	}
	if len(selector.OperatorIDs) > 0 {
		query.Where(entoperation.OperatorIDIn(selector.OperatorIDs...))
	}
	if len(selector.Types) > 0 {
		values := make([]entoperation.OperationType, 0, len(selector.Types))
		for _, value := range selector.Types {
			values = append(values, entoperation.OperationType(value))
		}
		query.Where(entoperation.OperationTypeIn(values...))
	}
	if len(selector.Statuses) > 0 {
		values := make([]entoperation.Status, 0, len(selector.Statuses))
		for _, value := range selector.Statuses {
			values = append(values, entoperation.Status(value))
		}
		query.Where(entoperation.StatusIn(values...))
	}
	if len(selector.FailureCodes) > 0 {
		values := make([]entoperation.FailureCode, 0, len(selector.FailureCodes))
		for _, value := range selector.FailureCodes {
			values = append(values, entoperation.FailureCode(value))
		}
		query.Where(entoperation.FailureCodeIn(values...))
	}
	if selector.Since != nil {
		query.Where(
			entoperation.RequestedAtGTE(selector.Since.UTC()),
			entoperation.RequestedAtLT(selector.Until.UTC()),
		)
	}
	return query
}

func (r *deploymentOperationRepo) ListApps(
	ctx context.Context,
	query biz.DeploymentOperationAppQuery,
) ([]*biz.DeploymentOperationApp, int, error) {
	page := pagination.NormalizePageOption(query.Page, 20)
	filters := deploymentOperationAppFilters(query)
	total, err := r.client.DeploymentOperation.Query().
		Where(filters...).
		Unique(true).
		Select(entoperation.FieldAppID).
		Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count deployment operation apps: %w", err)
	}
	var groups []struct {
		AppID uuid.UUID `json:"app_id"`
	}
	err = r.client.DeploymentOperation.Query().
		Where(filters...).
		Order(byLatestRequestedAt, enterprise_ent.Asc(entoperation.FieldAppID)).
		Offset(pagination.CalcOffset(page.PageNumber, page.ResultPerPage)).
		Limit(int(page.ResultPerPage)).
		GroupBy(entoperation.FieldAppID).
		Scan(ctx, &groups)
	if err != nil {
		return nil, 0, fmt.Errorf("page deployment operation apps: %w", err)
	}
	apps := make([]*biz.DeploymentOperationApp, 0, len(groups))
	for _, group := range groups {
		row, err := r.client.DeploymentOperation.Query().
			Where(filters...).
			Where(entoperation.AppID(group.AppID)).
			Order(
				enterprise_ent.Desc(entoperation.FieldRequestedAt),
				enterprise_ent.Desc(entoperation.FieldID),
			).
			First(ctx)
		if err != nil {
			if basedata.IsNotFound(err) {
				continue
			}
			return nil, 0, fmt.Errorf("list deployment operation apps: %w", err)
		}
		apps = append(apps, &biz.DeploymentOperationApp{
			AppID:    row.AppID,
			TenantID: row.TenantID,
			AppName:  row.AppName,
		})
	}
	return apps, total, nil
}

func byLatestRequestedAt(selector *entsql.Selector) {
	selector.OrderBy(entsql.Desc(entsql.Max(selector.C(entoperation.FieldRequestedAt))))
}

func deploymentOperationAppFilters(
	query biz.DeploymentOperationAppQuery,
) []predicate.DeploymentOperation {
	filters := make([]predicate.DeploymentOperation, 0, 3)
	if query.EnvironmentID != uuid.Nil {
		filters = append(filters, entoperation.EnvironmentID(query.EnvironmentID))
	}
	if query.TenantID != uuid.Nil {
		filters = append(filters, entoperation.TenantID(query.TenantID))
	}
	if search := strings.TrimSpace(query.Search); search != "" {
		filters = append(filters, entoperation.AppNameContainsFold(search))
	}
	return filters
}

func (r *deploymentOperationRepo) ListLatestByRefs(
	ctx context.Context,
	refs []biz.DeploymentRef,
) (map[biz.DeploymentRef]*biz.DeploymentOperation, error) {
	out := make(map[biz.DeploymentRef]*biz.DeploymentOperation, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	wanted := make(map[biz.DeploymentRef]bool, len(refs))
	tenants, apps, environments := newIDSet(), newIDSet(), newIDSet()
	for _, ref := range refs {
		if wanted[ref] {
			continue
		}
		wanted[ref] = true
		tenants.add(ref.TenantID)
		apps.add(ref.AppID)
		environments.add(ref.EnvironmentID)
	}
	// The IN lists match the cross product of the refs, so unasked-for combinations are dropped below.
	rows, err := r.client.DeploymentOperation.Query().
		Where(
			entoperation.TenantIDIn(tenants.ids...),
			entoperation.AppIDIn(apps.ids...),
			entoperation.EnvironmentIDIn(environments.ids...),
			latestOperationPerRef(),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list latest deployment operations by refs: %w", err)
	}
	for _, row := range rows {
		ref := biz.DeploymentRef{
			TenantID:      row.TenantID,
			AppID:         row.AppID,
			EnvironmentID: row.EnvironmentID,
		}
		if wanted[ref] {
			out[ref] = toDeploymentOperation(row)
		}
	}
	return out, nil
}

// An anti-join, so a page of deployments costs one query rather than one each.
func latestOperationPerRef() predicate.DeploymentOperation {
	return func(s *entsql.Selector) {
		later := entsql.Table(entoperation.Table).As("later")
		s.Where(entsql.NotExists(
			entsql.Select(later.C(entoperation.FieldID)).
				From(later).
				Where(entsql.And(
					entsql.ColumnsEQ(later.C(entoperation.FieldTenantID), s.C(entoperation.FieldTenantID)),
					entsql.ColumnsEQ(later.C(entoperation.FieldAppID), s.C(entoperation.FieldAppID)),
					entsql.ColumnsEQ(later.C(entoperation.FieldEnvironmentID), s.C(entoperation.FieldEnvironmentID)),
					entsql.Or(
						entsql.ColumnsGT(later.C(entoperation.FieldRequestedAt), s.C(entoperation.FieldRequestedAt)),
						entsql.And(
							entsql.ColumnsEQ(later.C(entoperation.FieldRequestedAt), s.C(entoperation.FieldRequestedAt)),
							entsql.ColumnsGT(later.C(entoperation.FieldID), s.C(entoperation.FieldID)),
						),
					),
				)),
		))
	}
}

type idSet struct {
	seen map[uuid.UUID]bool
	ids  []uuid.UUID
}

func newIDSet() *idSet { return &idSet{seen: map[uuid.UUID]bool{}} }

func (s *idSet) add(id uuid.UUID) {
	if s.seen[id] {
		return
	}
	s.seen[id] = true
	s.ids = append(s.ids, id)
}

func (r *deploymentOperationRepo) ListByIDs(
	ctx context.Context,
	ids []uuid.UUID,
) (map[uuid.UUID]*biz.DeploymentOperation, error) {
	out := make(map[uuid.UUID]*biz.DeploymentOperation, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.client.DeploymentOperation.Query().
		Where(entoperation.IDIn(ids...)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list deployment operations by ids: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = toDeploymentOperation(row)
	}
	return out, nil
}

func toDeploymentOperations(rows []*enterprise_ent.DeploymentOperation) []*biz.DeploymentOperation {
	operations := make([]*biz.DeploymentOperation, 0, len(rows))
	for _, row := range rows {
		operations = append(operations, toDeploymentOperation(row))
	}
	return operations
}

func toDeploymentOperation(row *enterprise_ent.DeploymentOperation) *biz.DeploymentOperation {
	operation := &biz.DeploymentOperation{
		ID:                  row.ID,
		TenantID:            row.TenantID,
		TenantName:          row.TenantName,
		OperatorType:        biz.DeploymentOperatorType(row.OperatorType),
		OperatorID:          row.OperatorID,
		OperatorName:        row.OperatorName,
		AppID:               row.AppID,
		AppName:             row.AppName,
		EnvironmentID:       row.EnvironmentID,
		EnvironmentName:     row.EnvironmentName,
		SourceVersionID:     row.SourceVersionID,
		SourceVersion:       row.SourceVersion,
		SourceVersionName:   row.SourceVersionName,
		SourceVersionNumber: row.SourceVersionNumber,
		SourceDSLHash:       row.SourceDslHash,
		Type:                biz.DeploymentOperationType(row.OperationType),
		Status:              biz.DeploymentOperationStatus(row.Status),
		RequestedAt:         row.RequestedAt,
		StartedAt:           row.StartedAt,
		FinalizedAt:         row.FinalizedAt,
	}
	if row.FailureCode != nil {
		code := biz.DeploymentOperationFailureCode(*row.FailureCode)
		operation.FailureCode = &code
	}
	operation.FailureMessage = row.FailureMessage
	return operation
}

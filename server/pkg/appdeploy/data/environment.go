package data

import (
	"context"
	"fmt"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/bootstrap"
	entenv "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
	entguard "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentmutationguard"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/schema"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

var _ basedata.AttachableTransactionalRepository[biz.EnvironmentTxRepo] = (*environmentRepo)(nil)

type environmentRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewEnvironmentRepo(enterpriseClient basedata.EnterpriseClient) biz.EnvironmentRepo {
	return &environmentRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *environmentRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.EnvironmentTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start environment transaction: %w", err)
	}
	return &environmentRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *environmentRepo) GetTx() basedata.Transaction {
	return r.transaction
}

func (r *environmentRepo) Unwrap() biz.EnvironmentTxRepo {
	return r
}

func (r *environmentRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.EnvironmentTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.EnvironmentTxRepo {
		return &environmentRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *environmentRepo) Create(ctx context.Context, e *biz.Environment, cpuLimit appdeploy.MilliCPU) error {
	if !cpuLimit.Valid() || invalidEnvironmentCapacity(e) {
		return biz.ErrInvalidArgument
	}
	if err := r.createWithinCPUQuota(ctx, e, cpuLimit); err != nil {
		return fmt.Errorf("create environment: %w", err)
	}
	return nil
}

func (r *environmentRepo) UpdateWithinAppRunnerCPUQuota(ctx context.Context, cmd biz.UpdateEnvironmentCmd, limit appdeploy.MilliCPU) (biz.EnvironmentChange, error) {
	if !limit.Valid() {
		return biz.EnvironmentChange{}, biz.ErrInvalidArgument
	}
	change, err := r.updateWithinConstraints(ctx, cmd, &limit)
	if err != nil {
		return biz.EnvironmentChange{}, fmt.Errorf("update environment within app runner cpu quota: %w", err)
	}
	return change, nil
}

func invalidEnvironmentCapacity(e *biz.Environment) bool {
	if e == nil ||
		e.ID == uuid.Nil ||
		e.CreatedBy == uuid.Nil ||
		e.AssignmentRevision <= 0 ||
		e.Version <= 0 ||
		!e.CPUPool.Valid() ||
		!e.Mode.Valid() ||
		!e.Backend.Valid() {
		return true
	}
	namespace := strings.TrimSpace(e.Namespace)
	switch e.Backend {
	case appdeploy.EnvironmentBackendKubernetes:
		return namespace == ""
	case appdeploy.EnvironmentBackendExternal:
		return namespace != "" || e.Mode != appdeploy.EnvironmentModeShared
	default:
		return true
	}
}

func saveEnvironment(ctx context.Context, create *enterprise_ent.EnvironmentCreate, e *biz.Environment) error {
	create.
		SetID(e.ID).
		SetName(e.Name).
		SetDescription(e.Description).
		SetMode(e.Mode).
		SetBackend(e.Backend).
		SetNamespace(e.Namespace).
		SetCPUPool(e.CPUPool).
		SetNillableMaxMemoryMib(e.MaxMemoryMiB).
		SetStatus(e.Status).
		SetStatusMessage(e.StatusMessage).
		SetAssignmentRevision(e.AssignmentRevision).
		SetVersion(e.Version).
		SetCreatedBy(e.CreatedBy).
		SetCreatedAt(e.CreatedAt).
		SetUpdatedAt(e.UpdatedAt)
	if le := lastErrorToSchema(e.LastError); le != nil {
		create.SetLastError(le)
	}
	if _, err := create.Save(ctx); err != nil {
		if enterprise_ent.IsConstraintError(err) {
			return biz.ErrEnvironmentConflict
		}
		return err
	}
	return nil
}

func (r *environmentRepo) createWithinCPUQuota(ctx context.Context, e *biz.Environment, cpuLimit appdeploy.MilliCPU) error {
	if err := lockEnvironmentMutationGuard(ctx, r.client); err != nil {
		return err
	}
	allocated, err := appRunnerCPUAllocated(ctx, r.client)
	if err != nil {
		return err
	}
	if !biz.ShareFits(cpuLimit, allocated, e.CPUPool) {
		return biz.ErrAppRunnerEnvCPULimitExceeded
	}
	return saveEnvironment(ctx, r.client.Environment.Create(), e)
}

func (r *environmentRepo) updateWithinConstraints(ctx context.Context, cmd biz.UpdateEnvironmentCmd, cpuLimit *appdeploy.MilliCPU) (biz.EnvironmentChange, error) {
	if err := lockEnvironmentMutationGuard(ctx, r.client); err != nil {
		return biz.EnvironmentChange{}, err
	}
	row, err := lockEnvironmentRow(ctx, r.client, cmd.ID)
	if err != nil {
		return biz.EnvironmentChange{}, err
	}
	current := r.toEnvironment(row)
	change, err := biz.ResolveEnvironmentUpdate(*current, cmd)
	if err != nil {
		return biz.EnvironmentChange{}, err
	}
	if !change.Changed() {
		return change, nil
	}
	if cpuLimit != nil && change.CPUPoolGrew() {
		allocated, err := appRunnerCPUAllocatedExcluding(ctx, r.client, change.To.ID)
		if err != nil {
			return biz.EnvironmentChange{}, err
		}
		if !biz.ShareFits(*cpuLimit, allocated, change.To.CPUPool) {
			return biz.EnvironmentChange{}, biz.ErrAppRunnerEnvCPULimitExceeded
		}
	}
	// Shrinking the pool is the other way its deployments can stop fitting it.
	// Only isolated environments hand CPU out per deployment, so only they can be
	// squeezed from below; elsewhere the column carries an unread default that
	// would reject perfectly valid shrinks. The environment row is already locked
	// above, which is what keeps this from racing SetResourcesWithinEnvironmentPool.
	if change.DividedCPUPoolShrank() {
		allocated, err := deploymentCPUAllocated(ctx, r.client, change.To.ID)
		if err != nil {
			return biz.EnvironmentChange{}, err
		}
		// Shrinking hands out nothing, so it asks whether what is already held
		// still fits -- the same question, through the same predicate.
		if !biz.ShareFits(change.To.CPUPool, allocated, 0) {
			return biz.EnvironmentChange{}, biz.ErrEnvironmentCPUPoolBelowAllocated
		}
	}
	// The resolved target carries the complete state, ceiling included, so the
	// write says it outright rather than skipping a nil it cannot distinguish
	// from "unchanged".
	update := r.client.Environment.UpdateOneID(change.To.ID).
		SetName(change.To.Name).
		SetDescription(change.To.Description).
		SetCPUPool(change.To.CPUPool).
		AddVersion(1)
	if change.To.MaxMemoryMiB != nil {
		update.SetMaxMemoryMib(*change.To.MaxMemoryMiB)
	} else {
		update.ClearMaxMemoryMib()
	}
	row, err = update.Save(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return biz.EnvironmentChange{}, biz.ErrEnvironmentNotFound
		}
		if enterprise_ent.IsConstraintError(err) {
			return biz.EnvironmentChange{}, biz.ErrEnvironmentConflict
		}
		return biz.EnvironmentChange{}, err
	}
	change.To = *r.toEnvironment(row)
	return change, nil
}

func (r *environmentRepo) RetryFailedWithinAppRunnerCPUQuota(ctx context.Context, id uuid.UUID, limit appdeploy.MilliCPU) (*biz.Environment, error) {
	if id == uuid.Nil || !limit.Valid() {
		return nil, biz.ErrInvalidArgument
	}
	if err := lockEnvironmentMutationGuard(ctx, r.client); err != nil {
		return nil, err
	}
	row, err := r.client.Environment.Query().
		Where(entenv.ID(id), func(selector *entsql.Selector) { lockSelector(selector) }).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentNotFound
		}
		return nil, fmt.Errorf("lock environment for retry: %w", err)
	}
	if row.Status != appdeploy.EnvironmentStatusFailed {
		return nil, biz.ErrEnvironmentNotFailed
	}
	allocated, err := appRunnerCPUAllocated(ctx, r.client)
	if err != nil {
		return nil, err
	}
	if !biz.ShareFits(limit, allocated, row.CPUPool) {
		return nil, biz.ErrAppRunnerEnvCPULimitExceeded
	}
	updated, err := r.client.Environment.UpdateOneID(id).
		Where(entenv.VersionEQ(row.Version), entenv.StatusEQ(appdeploy.EnvironmentStatusFailed)).
		SetStatus(appdeploy.EnvironmentStatusPending).
		SetStatusMessage("bootstrap retry requested").
		ClearLastError().
		AddVersion(1).
		Save(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentConflict
		}
		return nil, fmt.Errorf("retry failed environment: %w", err)
	}
	return r.toEnvironment(updated), nil
}

func lockEnvironmentMutationGuard(ctx context.Context, client *enterprise_ent.Client) error {
	_, err := client.EnvironmentMutationGuard.Query().
		Where(
			entguard.ID(bootstrap.EnvironmentMutationGuardID),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		return fmt.Errorf("lock environment mutation guard: %w", err)
	}
	return nil
}

// lockEnvironmentRow is the serialisation point both CPU quota levels share:
// changing a pool and changing what the pool contains take this same row lock.
func lockEnvironmentRow(
	ctx context.Context,
	client *enterprise_ent.Client,
	environmentID uuid.UUID,
) (*enterprise_ent.Environment, error) {
	row, err := client.Environment.Query().
		Where(
			entenv.ID(environmentID),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentNotFound
		}
		return nil, fmt.Errorf("lock environment: %w", err)
	}
	return row, nil
}

func appRunnerCPUAllocated(ctx context.Context, client *enterprise_ent.Client) (appdeploy.MilliCPU, error) {
	return appRunnerCPUAllocatedExcluding(ctx, client, uuid.Nil)
}

// appRunnerCPUAllocatedExcluding sums the environment pools counted against the
// license.
//
// This one adds in Go rather than in SQL, and has to: it locks the rows it sums,
// and PostgreSQL rejects FOR UPDATE on a query with aggregate functions ("FOR
// UPDATE is not allowed with aggregate functions") because an aggregate row
// cannot be identified with individual table rows. Its level-two counterpart
// takes no row lock and does aggregate.
func appRunnerCPUAllocatedExcluding(ctx context.Context, client *enterprise_ent.Client, excludeID uuid.UUID) (appdeploy.MilliCPU, error) {
	query := appRunnerCPUAllocationQuery(client.Environment.Query(), excludeID)
	rows, err := query.
		Where(func(selector *entsql.Selector) { lockSelector(selector) }).
		Select(entenv.FieldCPUPool).
		All(ctx)
	if err != nil {
		return 0, err
	}
	return sumEnvironmentCPU(rows), nil
}

func appRunnerCPUAllocationQuery(query *enterprise_ent.EnvironmentQuery, excludeID uuid.UUID) *enterprise_ent.EnvironmentQuery {
	query.Where(
		entenv.StatusNotIn(appdeploy.EnvironmentStatusFailed, appdeploy.EnvironmentStatusDeleting),
	)
	if excludeID != uuid.Nil {
		query = query.Where(entenv.IDNEQ(excludeID))
	}
	return query
}

func sumEnvironmentCPU(rows []*enterprise_ent.Environment) appdeploy.MilliCPU {
	var total appdeploy.MilliCPU
	for _, row := range rows {
		total += row.CPUPool
	}
	return total
}

func (r *environmentRepo) AppRunnerEnvCPUAllocated(ctx context.Context) (appdeploy.MilliCPU, error) {
	rows, err := appRunnerCPUAllocationQuery(r.client.Environment.Query(), uuid.Nil).
		Select(entenv.FieldCPUPool).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("sum app-runner environment cpu allocation: %w", err)
	}
	return sumEnvironmentCPU(rows), nil
}

func (r *environmentRepo) Get(ctx context.Context, id uuid.UUID) (*biz.Environment, error) {
	return r.get(ctx, id, false)
}

func (r *environmentRepo) GetForUpdate(ctx context.Context, id uuid.UUID) (*biz.Environment, error) {
	return r.get(ctx, id, true)
}

func (r *environmentRepo) get(ctx context.Context, id uuid.UUID, forUpdate bool) (*biz.Environment, error) {
	query := r.client.Environment.Query().Where(entenv.ID(id))
	if forUpdate {
		query.Where(func(selector *entsql.Selector) { lockSelector(selector) })
	}
	row, err := query.Only(ctx)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, biz.ErrEnvironmentNotFound
		}
		return nil, fmt.Errorf("get environment: %w", err)
	}
	return r.toEnvironment(row), nil
}

func (r *environmentRepo) List(ctx context.Context, filter biz.ListEnvironmentsFilter) ([]*biz.Environment, error) {
	rows, err := environmentListQuery(r.client, filter).
		Order(enterprise_ent.Desc(entenv.FieldCreatedAt), enterprise_ent.Desc(entenv.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list environments: %w", err)
	}
	return r.toEnvironments(rows), nil
}

func (r *environmentRepo) ListPaged(ctx context.Context, filter biz.ListEnvironmentsFilter, page pagination.PageOption) ([]*biz.Environment, int, error) {
	page = pagination.NormalizePageOption(page, 20)
	base := environmentListQuery(r.client, filter)
	total, err := base.Clone().Count(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count environments: %w", err)
	}
	rows, err := base.
		Order(enterprise_ent.Desc(entenv.FieldCreatedAt), enterprise_ent.Desc(entenv.FieldID)).
		Offset(pagination.CalcOffset(page.PageNumber, page.ResultPerPage)).
		Limit(int(page.ResultPerPage)).
		All(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("list environments: %w", err)
	}
	return r.toEnvironments(rows), total, nil
}

func environmentListQuery(client *enterprise_ent.Client, filter biz.ListEnvironmentsFilter) *enterprise_ent.EnvironmentQuery {
	query := client.Environment.Query()
	if filter.EnvironmentID != uuid.Nil {
		query.Where(entenv.ID(filter.EnvironmentID))
	}
	if name := strings.TrimSpace(filter.Name); name != "" {
		query.Where(entenv.NameContainsFold(name))
	}
	if filter.Status != "" {
		query.Where(entenv.StatusEQ(filter.Status))
	}
	if filter.ExcludeDeleting {
		query.Where(entenv.StatusNEQ(appdeploy.EnvironmentStatusDeleting))
	}
	if filter.Mode != "" {
		query.Where(entenv.ModeEQ(filter.Mode))
	}
	if namespace := strings.TrimSpace(filter.Namespace); namespace != "" {
		query.Where(entenv.NamespaceContainsFold(namespace))
	}
	return query
}

func (r *environmentRepo) Update(ctx context.Context, cmd biz.UpdateEnvironmentCmd) (biz.EnvironmentChange, error) {
	change, err := r.updateWithinConstraints(ctx, cmd, nil)
	if err != nil {
		return biz.EnvironmentChange{}, fmt.Errorf("update environment: %w", err)
	}
	return change, nil
}

func (r *environmentRepo) CASStatus(ctx context.Context, id uuid.UUID, expectedVersion int, newStatus appdeploy.EnvironmentStatus, statusMsg string, lastErr *biz.EnvironmentError) error {
	upd := r.client.Environment.Update().
		Where(entenv.ID(id), entenv.VersionEQ(expectedVersion)).
		SetStatus(newStatus).
		SetStatusMessage(statusMsg).
		AddVersion(1)
	if le := lastErrorToSchema(lastErr); le != nil {
		upd.SetLastError(le)
	} else {
		upd.ClearLastError()
	}
	n, err := upd.Save(ctx)
	if err != nil {
		return fmt.Errorf("update environment status: %w", err)
	}
	if n == 0 {
		exists, existErr := r.client.Environment.Query().Where(entenv.ID(id)).Exist(ctx)
		if existErr != nil {
			return fmt.Errorf("check environment existence: %w", existErr)
		}
		if !exists {
			return biz.ErrEnvironmentNotFound
		}
		return biz.ErrEnvironmentConflict
	}
	return nil
}

// ListUnfinished returns the environments with unfinished provisioning or
// teardown: a Kubernetes environment that has not had its spec applied, or any
// environment whose teardown has not finished. External environments are left
// out of the pending set — nothing can be applied for them, they wait on their
// own runner. Oldest first, so a stuck environment cannot starve the queue
// behind it.
func (r *environmentRepo) ListUnfinished(ctx context.Context) ([]*biz.Environment, error) {
	rows, err := r.client.Environment.Query().
		Where(entenv.Or(
			entenv.And(
				entenv.StatusEQ(appdeploy.EnvironmentStatusPending),
				entenv.BackendEQ(appdeploy.EnvironmentBackendKubernetes),
			),
			entenv.StatusEQ(appdeploy.EnvironmentStatusDeleting),
		)).
		Order(enterprise_ent.Asc(entenv.FieldUpdatedAt), enterprise_ent.Asc(entenv.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list unfinished environments: %w", err)
	}
	return r.toEnvironments(rows), nil
}

// ListReadyEnvironmentIDs returns every serving environment whose runners the
// runner convergence sweep should re-derive.
//
// Status alone cannot decide this one the way it decides ListUnfinished. A ready
// environment has no pending work, yet it still has a desired set of runners,
// and once the request that last changed it is over nothing re-derives that
// set — so an image bump or a hand-edited spec would otherwise never reach it.
//
// Both shapes are included deliberately. A shared environment has one
// environment-level runner and an isolated one has a runner per revision; the
// sweep asks each environment to re-derive whichever it has.
func (r *environmentRepo) ListReadyEnvironmentIDs(ctx context.Context) ([]uuid.UUID, error) {
	return r.client.Environment.Query().
		Where(entenv.StatusEQ(appdeploy.EnvironmentStatusReady)).
		Order(enterprise_ent.Asc(entenv.FieldID)).
		IDs(ctx)
}

func (r *environmentRepo) toEnvironments(rows []*enterprise_ent.Environment) []*biz.Environment {
	items := make([]*biz.Environment, 0, len(rows))
	for _, row := range rows {
		items = append(items, r.toEnvironment(row))
	}
	return items
}

func (r *environmentRepo) toEnvironment(row *enterprise_ent.Environment) *biz.Environment {
	return &biz.Environment{
		ID:                 row.ID,
		Name:               row.Name,
		Description:        row.Description,
		Mode:               row.Mode,
		Backend:            row.Backend,
		Namespace:          row.Namespace,
		CPUPool:            row.CPUPool,
		MaxMemoryMiB:       row.MaxMemoryMib,
		Status:             row.Status,
		StatusMessage:      row.StatusMessage,
		LastError:          lastErrorFromSchema(row.LastError),
		AssignmentRevision: row.AssignmentRevision,
		Version:            row.Version,
		CreatedBy:          row.CreatedBy,
		CreatedAt:          row.CreatedAt.UTC(),
		UpdatedAt:          row.UpdatedAt.UTC(),
	}
}

func lastErrorToSchema(e *biz.EnvironmentError) *schema.EnvironmentLastError {
	if e == nil {
		return nil
	}
	return &schema.EnvironmentLastError{Code: e.Code, Message: e.Message}
}

func lastErrorFromSchema(e *schema.EnvironmentLastError) *biz.EnvironmentError {
	if e == nil {
		return nil
	}
	return &biz.EnvironmentError{Code: e.Code, Message: e.Message}
}

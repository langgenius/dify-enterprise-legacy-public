package workspace

import (
	"context"
	stderrors "errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyaccount"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenant"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/workspacepermission"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

// ErrOwnerChanged is returned by TransferOwnerRole when the workspace's owner
// set no longer matches the expected old owner when the conditional demote runs
// (concurrent transfer or ownerless workspace).
var ErrOwnerChanged = stderrors.New("workspace owner changed concurrently")

const tenantLookupBatchSize = 1000

type OwnerRoleTransferRepo interface {
	data.TransactionalRepository[OwnerRoleTransferRepo]
	TransferOwnerRole(ctx context.Context, p TransferOwnerRoleParams) (newOwnerPrevRole string, err error)
}

// AccountWorkspacesSummary holds a member's normal workspaces (deterministically sorted)
// along with whether the member owns any workspace across all tenant statuses.
type AccountWorkspacesSummary struct {
	Workspaces       []*account.AccountInWorkspace
	OwnsAnyWorkspace bool
}

type WorkspaceRepo interface {
	OwnerRoleTransferRepo
	FindByID(ctx context.Context, id string) (*Workspace, error)
	ListAll(ctx context.Context, op ListOption) ([]*Workspace, *Pagination, error)
	Update(ctx context.Context, w *Workspace) error
	FindByAccountID(ctx context.Context, accoundID string) ([]*account.AccountInWorkspace, error)
	FindByAccountIDs(ctx context.Context, accountIDs []string) (map[string]*AccountWorkspacesSummary, error)
	Delete(ctx context.Context, id string) error
	Join(ctx context.Context, accountID string, aiw account.AccountInWorkspace) error
	GetTenantOwnerByTenantID(ctx context.Context, id string) (*account.Account, error)
	UpdateRoleInWorkspace(ctx context.Context, workspaceID string, accountID string, role string) error
	CountAll(ctx context.Context) (int, error)
	ListWithoutPagination(ctx context.Context, op Selector) ([]*Workspace, error)
	GetWorkspacesByCreatedAt(ctx context.Context, createdAt time.Time) ([]*Workspace, error)
	GetCurrentWorkspace(ctx context.Context, accountID string) (*Workspace, error)
	TransferOwnerRole(ctx context.Context, p TransferOwnerRoleParams) (newOwnerPrevRole string, err error)
}

type WorkspacePermissionRepo interface {
	GetByWorkspaceID(ctx context.Context, workspaceID string) (*WorkspacePermission, error)
	Create(ctx context.Context, permission *WorkspacePermission) (*WorkspacePermission, error)
	Update(ctx context.Context, permission *WorkspacePermission) (*WorkspacePermission, error)
	Delete(ctx context.Context, workspaceID string) error
}

type workspaceRepo struct {
	enterpriseClient *enterprise_ent.Client
	difyClient       *dify_ent.Client
	logger           *slog.Logger
	tx               *dify_ent.Tx
}

func (w *workspaceRepo) client() *dify_ent.Client {
	if w.tx != nil {
		return w.tx.Client()
	}
	return w.difyClient
}

func (w *workspaceRepo) Begin(ctx context.Context) (data.TransactionalRepository[OwnerRoleTransferRepo], error) {
	tx, err := w.difyClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &workspaceRepo{
		enterpriseClient: w.enterpriseClient,
		difyClient:       w.difyClient,
		logger:           w.logger,
		tx:               tx,
	}, nil
}

func (w *workspaceRepo) GetTx() data.Transaction {
	return w.tx
}

func (w *workspaceRepo) Unwrap() OwnerRoleTransferRepo {
	return w
}

func (w *workspaceRepo) FindByID(ctx context.Context, id string) (*Workspace, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrorInvalidID
	}

	// Get tenant directly - always required
	tenant, err := w.difyClient.Tenant.Query().
		Where(tenant.ID(uid)).
		First(ctx)
	if err != nil {
		return nil, err
	}

	// Try to get owner, but don't fail if missing
	var owner *account.Account
	ownerJoin, err := w.difyClient.TenantAccountJoin.Query().
		Where(
			tenantaccountjoin.TenantID(uid),
			tenantaccountjoin.RoleEQ(account.WorkspaceMemberRoleOwner.String()),
		).
		WithAccount().
		First(ctx)

	if err == nil && ownerJoin.Edges.Account != nil {
		acc := ownerJoin.Edges.Account
		owner = &account.Account{
			ID:    acc.ID.String(),
			Email: acc.Email,
			Name:  acc.Name,
		}
	}

	return &Workspace{
		ID:               tenant.ID.String(),
		Name:             tenant.Name,
		Status:           tenant.Status,
		CreatedAt:        tenant.CreatedAt,
		EncryptPublicKey: tenant.EncryptPublicKey,
		Owner:            owner, // Can be nil
	}, nil
}
func (w *workspaceRepo) ListAll(ctx context.Context, op ListOption) ([]*Workspace, *Pagination, error) {
	limit := op.ResultPerPage
	pn := op.PageNumber
	offset := pagination.CalcOffset(pn, limit)

	order := dify_ent.Asc(tenant.FieldCreatedAt)
	if op.Reverse {
		order = dify_ent.Desc(tenant.FieldCreatedAt)
	}
	filters, err := selectorToTenantFilter(op.Selector)
	if err != nil {
		return nil, nil, err
	}
	baseQuery := w.difyClient.Tenant.Query().Where(filters...)
	total, err := baseQuery.Clone().Count(ctx)
	if err != nil {
		return nil, nil, err
	}
	tenants, err := baseQuery.Order(order).Limit(int(limit)).Offset(offset).All(ctx)
	if err != nil {
		return nil, nil, err
	}

	res, err := w.convertTenantsDataToBiz(ctx, tenants)
	if err != nil {
		return nil, nil, err
	}
	return res, &Pagination{
		TotalCount:  int32(total),
		PerPage:     limit,
		CurrentPage: pn,
		TotalPages:  pagination.CalcTotalPages(int32(total), limit),
	}, nil
}

func (w *workspaceRepo) Update(ctx context.Context, workspace *Workspace) error {
	uid, err := uuid.Parse(workspace.ID)
	if err != nil {
		return ErrorInvalidID
	}
	_, err = w.difyClient.Tenant.UpdateOneID(uid).
		SetName(workspace.Name).
		SetStatus(workspace.Status).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	return err
}

func (w *workspaceRepo) GetTenantOwnerByTenantID(ctx context.Context, id string) (*account.Account, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	filters := []predicate.TenantAccountJoin{
		tenantaccountjoin.TenantID(uid),
		tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
	}

	j, err := w.difyClient.TenantAccountJoin.Query().Where(filters...).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	accountID := j.AccountID

	acc, err := w.difyClient.DifyAccount.Query().Where(difyaccount.ID(accountID)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &account.Account{
		ID:    acc.ID.String(),
		Email: acc.Email,
		Name:  acc.Name,
	}, nil
}

// BatchGetTenantOwners fetches owners for multiple tenants in batch to avoid N+1 queries
func (w *workspaceRepo) batchGetTenantOwners(ctx context.Context, tenantIDs []uuid.UUID) (map[uuid.UUID]*account.Account, error) {
	if len(tenantIDs) == 0 {
		return make(map[uuid.UUID]*account.Account), nil
	}

	// Batch query all owner joins for the given tenant IDs
	joins, err := w.difyClient.TenantAccountJoin.Query().
		Where(
			tenantaccountjoin.TenantIDIn(tenantIDs...),
			tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
		).All(ctx)
	if err != nil {
		return nil, err
	}

	if len(joins) == 0 {
		return make(map[uuid.UUID]*account.Account), nil
	}

	// Collect account IDs and build tenant->accountID mapping
	accountIDs := make([]uuid.UUID, 0, len(joins))
	tenantToAccountID := make(map[uuid.UUID]uuid.UUID, len(joins))
	for _, j := range joins {
		accountIDs = append(accountIDs, j.AccountID)
		tenantToAccountID[j.TenantID] = j.AccountID
	}

	// Batch query all accounts
	accounts, err := w.difyClient.DifyAccount.Query().
		Where(difyaccount.IDIn(accountIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}

	// Build accountID->Account mapping
	accountMap := make(map[uuid.UUID]*account.Account, len(accounts))
	for _, acc := range accounts {
		accountMap[acc.ID] = &account.Account{
			ID:    acc.ID.String(),
			Email: acc.Email,
			Name:  acc.Name,
		}
	}

	// Build final tenantID->Account mapping
	result := make(map[uuid.UUID]*account.Account, len(tenantIDs))
	for tenantID, accountID := range tenantToAccountID {
		if acc, ok := accountMap[accountID]; ok {
			result[tenantID] = acc
		}
	}

	return result, nil
}

func (w *workspaceRepo) FindByAccountID(ctx context.Context, accoundID string) ([]*account.AccountInWorkspace, error) {
	uid, err := uuid.Parse(accoundID)
	if err != nil {
		return nil, ErrorInvalidID
	}
	records, err := w.difyClient.TenantAccountJoin.
		Query().Where(tenantaccountjoin.AccountID(uid)).All(ctx)
	if err != nil {
		return nil, err
	}

	if len(records) == 0 {
		return []*account.AccountInWorkspace{}, nil
	}

	// Collect unique tenant IDs for chunked batch query
	tenantIDs := make([]uuid.UUID, 0, len(records))
	seenTenants := make(map[uuid.UUID]struct{}, len(records))
	for _, r := range records {
		if _, exists := seenTenants[r.TenantID]; !exists {
			seenTenants[r.TenantID] = struct{}{}
			tenantIDs = append(tenantIDs, r.TenantID)
		}
	}

	tenantNames, err := w.findNormalTenantNamesByIDs(ctx, tenantIDs)
	if err != nil {
		return nil, err
	}

	// Build result using the mapping
	res := make([]*account.AccountInWorkspace, 0, len(records))
	for _, r := range records {
		if name, ok := tenantNames[r.TenantID]; ok {
			res = append(res, &account.AccountInWorkspace{
				TenantID:   r.TenantID.String(),
				TenantName: name,
				Role:       r.Role,
				Current:    r.Current,
			})
		}
	}
	sortAccountWorkspaces(res)
	return res, nil
}

func (w *workspaceRepo) FindByAccountIDs(ctx context.Context, accountIDs []string) (map[string]*AccountWorkspacesSummary, error) {
	if len(accountIDs) == 0 {
		return map[string]*AccountWorkspacesSummary{}, nil
	}

	accountUUIDs := make([]uuid.UUID, 0, len(accountIDs))
	seenAccounts := make(map[uuid.UUID]struct{}, len(accountIDs))
	result := make(map[string]*AccountWorkspacesSummary, len(accountIDs))
	for _, rawID := range accountIDs {
		uid, err := uuid.Parse(strings.TrimSpace(rawID))
		if err != nil {
			return nil, ErrorInvalidID
		}
		if _, exists := seenAccounts[uid]; exists {
			continue
		}
		seenAccounts[uid] = struct{}{}
		accountUUIDs = append(accountUUIDs, uid)
		result[uid.String()] = &AccountWorkspacesSummary{
			Workspaces: []*account.AccountInWorkspace{},
		}
	}

	records, err := w.difyClient.TenantAccountJoin.
		Query().
		Where(tenantaccountjoin.AccountIDIn(accountUUIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return result, nil
	}

	// Compute OwnsAnyWorkspace BEFORE filtering tenant.status == "normal" so it
	// matches IsMemberDeletable / IsOwnerOfAnyWorkspace across all tenant statuses
	// with zero extra SQL queries.
	tenantIDs := make([]uuid.UUID, 0, len(records))
	seenTenants := make(map[uuid.UUID]struct{}, len(records))
	for _, r := range records {
		if summary, ok := result[r.AccountID.String()]; ok && r.Role == account.WorkspaceMemberRoleOwner.String() {
			summary.OwnsAnyWorkspace = true
		}
		if _, exists := seenTenants[r.TenantID]; !exists {
			seenTenants[r.TenantID] = struct{}{}
			tenantIDs = append(tenantIDs, r.TenantID)
		}
	}

	tenantNames, err := w.findNormalTenantNamesByIDs(ctx, tenantIDs)
	if err != nil {
		return nil, err
	}

	for _, r := range records {
		name, ok := tenantNames[r.TenantID]
		if !ok {
			continue
		}
		summary, exists := result[r.AccountID.String()]
		if !exists {
			continue
		}
		summary.Workspaces = append(summary.Workspaces, &account.AccountInWorkspace{
			TenantID:   r.TenantID.String(),
			TenantName: name,
			Role:       r.Role,
			Current:    r.Current,
		})
	}

	for _, summary := range result {
		sortAccountWorkspaces(summary.Workspaces)
	}

	return result, nil
}

// findNormalTenantNamesByIDs loads only (id, name) for normal tenants in safe
// chunks to stay well below database bind-parameter limits and avoid fetching
// large columns such as encrypt_public_key and custom_config.
func (w *workspaceRepo) findNormalTenantNamesByIDs(ctx context.Context, tenantIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	if len(tenantIDs) == 0 {
		return map[uuid.UUID]string{}, nil
	}
	names := make(map[uuid.UUID]string, len(tenantIDs))
	for batch := range slices.Chunk(tenantIDs, tenantLookupBatchSize) {
		var rows []struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		}
		if err := w.difyClient.Tenant.Query().
			Where(tenant.IDIn(batch...), tenant.Status("normal")).
			Select(tenant.FieldID, tenant.FieldName).
			Scan(ctx, &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			names[row.ID] = row.Name
		}
	}
	return names, nil
}

func sortAccountWorkspaces(workspaces []*account.AccountInWorkspace) {
	slices.SortFunc(workspaces, func(a, b *account.AccountInWorkspace) int {
		if cmp := strings.Compare(a.TenantName, b.TenantName); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.TenantID, b.TenantID)
	})
}

func (w *workspaceRepo) Delete(ctx context.Context, id string) error {
	wid, err := uuid.Parse(id)
	if err != nil {
		return err
	}

	tx, err := w.difyClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()

	if _, err := tx.Tenant.Delete().Where(tenant.ID(wid)).Exec(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}

	if _, err := tx.TenantAccountJoin.Delete().Where(tenantaccountjoin.TenantID(wid)).Exec(ctx); err != nil {
		_ = tx.Rollback()
		return err
	}

	return tx.Commit()
}

func (w *workspaceRepo) Join(ctx context.Context, accountID string, aiw account.AccountInWorkspace) error {
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return err
	}
	wid, err := uuid.Parse(aiw.TenantID)
	if err != nil {
		return err
	}

	existing, err := w.difyClient.TenantAccountJoin.Query().Where(tenantaccountjoin.TenantID(wid), tenantaccountjoin.AccountID(aid)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			_, err = w.difyClient.TenantAccountJoin.Create().
				SetAccountID(aid).
				SetTenantID(wid).
				SetRole(aiw.Role).
				SetCurrent(aiw.Current).
				SetCreatedAt(time.Now().UTC()).
				SetUpdatedAt(time.Now().UTC()).
				SetInvitedBy(uuid.Nil).
				Save(ctx)
			return err
		}
		return err
	}
	// If record exists and caller requests current=true, update it
	if aiw.Current && !existing.Current {
		_, err = w.difyClient.TenantAccountJoin.UpdateOneID(existing.ID).
			SetCurrent(true).
			SetUpdatedAt(time.Now().UTC()).
			Save(ctx)
		return err
	}
	return nil
}

func (w *workspaceRepo) UpdateRoleInWorkspace(ctx context.Context, workspaceID string, accountID string, role string) error {
	wid, err := uuid.Parse(workspaceID)
	if err != nil {
		return err
	}
	aid, err := uuid.Parse(accountID)
	if err != nil {
		return err
	}
	// TODO: optimize tx
	tx, err := w.difyClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		} else if err != nil {
			_ = tx.Rollback()
		} else {
			err = tx.Commit()
		}
	}()
	if role == account.WorkspaceMemberRoleOwner.String() {
		_, err = tx.TenantAccountJoin.Delete().
			Where(
				tenantaccountjoin.TenantID(wid),
				tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
			).
			Exec(ctx)
		if err != nil {
			return err
		}
	}
	var t *dify_ent.TenantAccountJoin
	t, err = tx.TenantAccountJoin.Query().Where(tenantaccountjoin.TenantID(wid), tenantaccountjoin.AccountID(aid)).First(ctx)
	if data.IsNotFound(err) {
		_, err = tx.TenantAccountJoin.Create().
			SetAccountID(aid).
			SetTenantID(wid).
			SetRole(role).
			SetCreatedAt(time.Now().UTC()).
			SetUpdatedAt(time.Now().UTC()).
			SetInvitedBy(uuid.Nil).
			Save(ctx)
		return err
	}
	if err != nil {
		return err
	}

	_, err = tx.TenantAccountJoin.UpdateOneID(t.ID).
		SetAccountID(aid).
		SetRole(role).Save(ctx)
	return err
}

// TransferOwnerRoleParams describes one core owner swap.
type TransferOwnerRoleParams struct {
	WorkspaceID string
	// FromOwnerID must currently hold the owner role, else ErrOwnerChanged.
	FromOwnerID string
	NewOwnerID  string
	// FromNewRole is the role given to FromOwnerID after the swap.
	// Empty means WorkspaceMemberRoleNormal.
	FromNewRole string
}

// TransferOwnerRole swaps the core tenant_account_join.role between FromOwnerID
// and NewOwnerID, returning the role NewOwnerID held before the swap so a caller
// can revert it exactly. Atomicity is the caller's responsibility via data.WithTx.
// The ent client lacks SELECT ... FOR UPDATE (sql/lock feature disabled), so the
// demotion is a conditional UPDATE keyed on (tenant_id, account_id, role=owner):
// a concurrent transfer makes it affect zero rows, reported as ErrOwnerChanged.
func (w *workspaceRepo) TransferOwnerRole(ctx context.Context, p TransferOwnerRoleParams) (newOwnerPrevRole string, err error) {
	wid, err := uuid.Parse(p.WorkspaceID)
	if err != nil {
		return "", err
	}
	oldID, err := uuid.Parse(p.FromOwnerID)
	if err != nil {
		return "", err
	}
	newID, err := uuid.Parse(p.NewOwnerID)
	if err != nil {
		return "", err
	}
	fromNewRole := p.FromNewRole
	if fromNewRole == "" {
		fromNewRole = account.WorkspaceMemberRoleNormal.String()
	}

	client := w.client()
	owners, err := client.TenantAccountJoin.Query().
		Where(
			tenantaccountjoin.TenantID(wid),
			tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
		).
		All(ctx)
	if err != nil {
		return "", err
	}
	if len(owners) != 1 || owners[0].AccountID != oldID {
		return "", ErrOwnerChanged
	}

	demoted, err := client.TenantAccountJoin.Update().
		Where(
			tenantaccountjoin.TenantID(wid),
			tenantaccountjoin.AccountID(oldID),
			tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String()),
		).
		SetRole(fromNewRole).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return "", err
	}
	if demoted != 1 {
		return "", ErrOwnerChanged
	}

	target, err := client.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(wid), tenantaccountjoin.AccountID(newID)).
		First(ctx)
	if err != nil {
		return "", err
	}
	newOwnerPrevRole = target.Role
	if _, err = client.TenantAccountJoin.UpdateOneID(target.ID).
		SetRole(account.WorkspaceMemberRoleOwner.String()).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx); err != nil {
		return "", err
	}
	return newOwnerPrevRole, nil
}

func (w *workspaceRepo) CountAll(ctx context.Context) (int, error) {
	return w.difyClient.Tenant.Query().Count(ctx)
}

func selectorToTenantFilter(s *Selector) ([]predicate.Tenant, error) {
	res := []predicate.Tenant{}
	if s == nil {
		return res, nil
	}
	if s.Name != "" {
		res = append(res, tenant.NameContains(s.Name))
	}
	if s.Status != "" {
		res = append(res, tenant.Status(s.Status))
	}
	if s.WorkspaceID != "" {
		uid, err := uuid.Parse(s.WorkspaceID)
		if err != nil {
			return nil, ErrorInvalidID
		}
		res = append(res, tenant.ID(uid))
	}
	return res, nil
}

func (w *workspaceRepo) convertTenantsDataToBiz(ctx context.Context, ts []*dify_ent.Tenant) ([]*Workspace, error) {
	if len(ts) == 0 {
		return []*Workspace{}, nil
	}

	// Collect all tenant IDs for batch query
	tenantIDs := make([]uuid.UUID, len(ts))
	for i, t := range ts {
		tenantIDs[i] = t.ID
	}

	// Batch fetch all owners
	ownerMap, err := w.batchGetTenantOwners(ctx, tenantIDs)
	if err != nil {
		w.logger.Error("failed to batch get tenant owners", "error", err)
		// Continue with nil owners instead of failing
		ownerMap = make(map[uuid.UUID]*account.Account)
	}

	res := make([]*Workspace, len(ts))
	for i, v := range ts {
		res[i] = &Workspace{
			ID:               v.ID.String(),
			Name:             v.Name,
			Status:           v.Status,
			CreatedAt:        v.CreatedAt,
			Owner:            ownerMap[v.ID],
			EncryptPublicKey: v.EncryptPublicKey,
		}
	}
	return res, nil
}

func convertTenantToBiz(t *dify_ent.Tenant, acc *dify_ent.DifyAccount) *Workspace {
	return &Workspace{
		ID:               t.ID.String(),
		Name:             t.Name,
		Status:           t.Status,
		CreatedAt:        t.CreatedAt,
		EncryptPublicKey: t.EncryptPublicKey,
		Owner: &account.Account{
			ID:    acc.ID.String(),
			Email: acc.Email,
			Name:  acc.Name,
		},
	}
}

func (a *workspaceRepo) ListWithoutPagination(ctx context.Context, op Selector) ([]*Workspace, error) {
	query := a.difyClient.Tenant.Query()
	if op.Name != "" {
		query = query.Where(tenant.NameContains(op.Name))
	}
	if op.Status != "" {
		query = query.Where(tenant.StatusEQ(op.Status))
	}
	if len(op.WorkspaceIDs) > 0 {
		query = query.Where(tenant.IDIn(op.WorkspaceIDs...))
	}

	workspaces, err := query.All(ctx)
	if err != nil {
		return nil, err
	}

	res, err := a.convertTenantsDataToBiz(ctx, workspaces)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// get all workspace after createdAt
func (a *workspaceRepo) GetWorkspacesByCreatedAt(ctx context.Context, createdAt time.Time) ([]*Workspace, error) {
	query := a.difyClient.Tenant.Query()
	query = query.Where(tenant.CreatedAtGTE(createdAt))
	workspaces, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	return a.convertTenantsDataToBiz(ctx, workspaces)
}

func (a *workspaceRepo) GetCurrentWorkspace(ctx context.Context, accountID string) (*Workspace, error) {
	accountUUID, err := uuid.Parse(accountID)
	if err != nil {
		return nil, err
	}

	tenantAccountJoin, err := a.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.AccountID(accountUUID)).
		Where(tenantaccountjoin.Current(true)).
		First(ctx)
	if err != nil {
		return nil, err
	}

	tenant, err := a.difyClient.Tenant.Query().
		Where(tenant.ID(tenantAccountJoin.TenantID)).
		First(ctx)
	if err != nil {
		return nil, err
	}

	var owner *account.Account
	ownerRecord, err := a.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tenant.ID)).
		Where(tenantaccountjoin.Role(account.WorkspaceMemberRoleOwner.String())).
		First(ctx)

	if err == nil {
		ownerAccount, err := a.difyClient.DifyAccount.Query().
			Where(difyaccount.ID(ownerRecord.AccountID)).
			First(ctx)
		if err == nil {
			owner = &account.Account{
				ID:    ownerAccount.ID.String(),
				Email: ownerAccount.Email,
				Name:  ownerAccount.Name,
			}
		}
	}

	a.logger.Info("GetCurrentWorkspace", "accountID", accountID, "tenantID", tenant.ID.String())

	return &Workspace{
		ID:               tenant.ID.String(),
		Name:             tenant.Name,
		Status:           tenant.Status,
		CreatedAt:        tenant.CreatedAt,
		EncryptPublicKey: tenant.EncryptPublicKey,
		Owner:            owner,
	}, nil
}

func NewWorkspaceRepo(
	enterpriseClient data.EnterpriseClient, difyClient data.DifyClient, logger *slog.Logger) WorkspaceRepo {
	return &workspaceRepo{
		enterpriseClient: enterpriseClient,
		difyClient:       difyClient,
		logger:           logger,
	}
}

type workspacePermissionRepo struct {
	enterpriseClient *enterprise_ent.Client
	logger           *slog.Logger
}

func (r *workspacePermissionRepo) GetByWorkspaceID(ctx context.Context, workspaceID string) (*WorkspacePermission, error) {
	wid, err := uuid.Parse(workspaceID)
	if err != nil {
		return nil, ErrorInvalidID
	}

	permission, err := r.enterpriseClient.WorkspacePermission.Query().
		Where(workspacepermission.WorkspaceID(wid)).
		First(ctx)

	if data.IsNotFound(err) {
		return nil, ErrorWorkspacePermissionNotFound
	}
	if err != nil {
		return nil, err
	}

	return &WorkspacePermission{
		ID:          permission.ID.String(),
		WorkspaceID: permission.WorkspaceID.String(),
		Permissions: WorkspacePermissionData{
			AllowMemberInvite:  permission.AllowMemberInvite,
			AllowOwnerTransfer: permission.AllowOwnerTransfer,
		},
	}, nil
}

func (r *workspacePermissionRepo) Create(ctx context.Context, permission *WorkspacePermission) (*WorkspacePermission, error) {
	wid, err := uuid.Parse(permission.WorkspaceID)
	if err != nil {
		return nil, ErrorInvalidID
	}

	created, err := r.enterpriseClient.WorkspacePermission.Create().
		SetWorkspaceID(wid).
		SetAllowMemberInvite(permission.Permissions.AllowMemberInvite).
		SetAllowOwnerTransfer(permission.Permissions.AllowOwnerTransfer).
		Save(ctx)

	if err != nil {
		return nil, err
	}

	return &WorkspacePermission{
		ID:          created.ID.String(),
		WorkspaceID: created.WorkspaceID.String(),
		Permissions: WorkspacePermissionData{
			AllowMemberInvite:  created.AllowMemberInvite,
			AllowOwnerTransfer: created.AllowOwnerTransfer,
		},
	}, nil
}

func (r *workspacePermissionRepo) Update(ctx context.Context, permission *WorkspacePermission) (*WorkspacePermission, error) {
	wid, err := uuid.Parse(permission.WorkspaceID)
	if err != nil {
		return nil, ErrorInvalidID
	}

	existing, err := r.enterpriseClient.WorkspacePermission.Query().
		Where(workspacepermission.WorkspaceID(wid)).
		First(ctx)

	if data.IsNotFound(err) {
		return nil, ErrorWorkspacePermissionNotFound
	}
	if err != nil {
		return nil, err
	}

	updated, err := r.enterpriseClient.WorkspacePermission.UpdateOneID(existing.ID).
		SetAllowMemberInvite(permission.Permissions.AllowMemberInvite).
		SetAllowOwnerTransfer(permission.Permissions.AllowOwnerTransfer).
		Save(ctx)

	if err != nil {
		return nil, err
	}

	return &WorkspacePermission{
		ID:          updated.ID.String(),
		WorkspaceID: updated.WorkspaceID.String(),
		Permissions: WorkspacePermissionData{
			AllowMemberInvite:  updated.AllowMemberInvite,
			AllowOwnerTransfer: updated.AllowOwnerTransfer,
		},
	}, nil
}

func (r *workspacePermissionRepo) Delete(ctx context.Context, workspaceID string) error {
	wid, err := uuid.Parse(workspaceID)
	if err != nil {
		return ErrorInvalidID
	}

	_, err = r.enterpriseClient.WorkspacePermission.Delete().
		Where(workspacepermission.WorkspaceID(wid)).
		Exec(ctx)

	return err
}

func NewWorkspacePermissionRepo(enterpriseClient data.EnterpriseClient, logger *slog.Logger) WorkspacePermissionRepo {
	return &workspacePermissionRepo{
		enterpriseClient: enterpriseClient,
		logger:           logger,
	}
}

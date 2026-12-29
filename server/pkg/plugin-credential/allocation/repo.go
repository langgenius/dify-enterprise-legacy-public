package allocation

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential_tenant_joins"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/pkg/errors"
)

// Repo provides data access for credential-tenant join operations.
type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, id string) (*TenantJoin, error)
	GetByCredentialId(ctx context.Context, credentialId string) ([]*TenantJoin, error)
	Create(ctx context.Context, join *TenantJoin) (*TenantJoin, error)
	Update(ctx context.Context, join *TenantJoin) error
	Delete(ctx context.Context, id string) error
	ListAll(ctx context.Context, selector *Selector) ([]*TenantJoin, error)
	ListPaginated(ctx context.Context, op ListOption) ([]*TenantJoin, error)
	ListWithoutPagination(ctx context.Context, selector Selector) ([]*TenantJoin, error)
	ListAllByCredentialTypeAndTenantId(ctx context.Context, credentialType v1.CredentialType, tenantId string) ([]*TenantJoin, error)
	ListByIDs(ctx context.Context, ids []string) ([]*TenantJoin, error)
	ListByCredentialIDsAndTenantIDs(ctx context.Context, credentialIDs []string, tenantIDs []string) ([]*TenantJoin, error)
	BatchCreate(ctx context.Context, joins []*TenantJoin) ([]*TenantJoin, error)
	BatchDelete(ctx context.Context, ids []string) error
	BatchUpdateDifyCredentialIds(ctx context.Context, idMap map[string]string) error
	UpdateDifyCredentialId(ctx context.Context, id string, difyCredentialId string) error
	CheckExists(ctx context.Context, join *TenantJoin) (bool, error)
	CountAll(ctx context.Context) (int, error)
	DeleteWithTx(ctx context.Context, tx *ent.Tx, id string) error
}

type repo struct {
	enterpriseClient *ent.Client
	tx               *ent.Tx
	logger           *slog.Logger
}

// NewRepo creates a new allocation repository.
func NewRepo(enterpriseClient data.EnterpriseClient, logger *slog.Logger) Repo {
	return &repo{
		enterpriseClient: enterpriseClient,
		logger:           logger,
	}
}

// client returns the appropriate client for the current context (transaction or regular)
func (r *repo) client() *ent.Client {
	if r.tx != nil {
		return r.tx.Client()
	}
	return r.enterpriseClient
}

// Begin starts a new transaction and returns a new repo instance
func (r *repo) Begin(ctx context.Context) (data.TransactionalRepository[Repo], error) {
	tx, err := r.enterpriseClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &repo{
		enterpriseClient: r.enterpriseClient,
		tx:               tx,
		logger:           r.logger,
	}, nil
}

// GetTx returns the current transaction
func (r *repo) GetTx() data.Transaction {
	return r.tx
}

// Unwrap returns the typed repository
func (r *repo) Unwrap() Repo {
	return r
}

func (r *repo) Get(ctx context.Context, id string) (*TenantJoin, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrInvalidID
	}
	join, err := r.client().Credential_Tenant_Joins.Query().Where(credential_tenant_joins.ID(uid)).First(ctx)
	if err != nil {
		return nil, err
	}
	return convertEntToTenantJoin(join), nil
}

func (r *repo) GetByCredentialId(ctx context.Context, credentialId string) ([]*TenantJoin, error) {
	uid, err := uuid.Parse(credentialId)
	if err != nil {
		return nil, ErrInvalidID
	}
	joins, err := r.client().Credential_Tenant_Joins.Query().Where(credential_tenant_joins.CredentialID(uid)).All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func (r *repo) Create(ctx context.Context, join *TenantJoin) (*TenantJoin, error) {
	entJoin, err := r.client().Credential_Tenant_Joins.Create().
		SetDisplayName(join.DisplayName).
		SetAllocatedTenant(join.AllocatedTenant).
		SetCredentialID(uuid.MustParse(join.CredentialID)).
		Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create credential tenant join")
	}
	return convertEntToTenantJoin(entJoin), nil
}

func (r *repo) Update(ctx context.Context, join *TenantJoin) error {
	uid, err := uuid.Parse(join.ID)
	if err != nil {
		return ErrInvalidID
	}
	_, err = r.client().Credential_Tenant_Joins.UpdateOneID(uid).
		SetDisplayName(join.DisplayName).
		SetAllocatedTenant(join.AllocatedTenant).
		SetCredentialID(uuid.MustParse(join.CredentialID)).
		Save(ctx)
	if ent.IsNotFound(err) {
		return ErrTenantJoinNotFound
	}
	if err != nil {
		return errors.Wrap(err, "failed to update credential tenant join")
	}
	return nil
}

func (r *repo) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrInvalidID
	}
	err = r.client().Credential_Tenant_Joins.DeleteOneID(uid).Exec(ctx)
	if ent.IsNotFound(err) {
		return ErrTenantJoinNotFound
	}
	if err != nil {
		return errors.Wrap(err, "failed to delete credential tenant join")
	}
	return nil
}

func (r *repo) DeleteWithTx(ctx context.Context, tx *ent.Tx, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrInvalidID
	}
	err = tx.Credential_Tenant_Joins.DeleteOneID(uid).Exec(ctx)
	if ent.IsNotFound(err) {
		return ErrTenantJoinNotFound
	}
	if err != nil {
		return errors.Wrap(err, "failed to delete credential tenant join")
	}
	return nil
}

func (r *repo) ListAll(ctx context.Context, selector *Selector) ([]*TenantJoin, error) {
	filters, err := r.selectorToFilter(selector)
	if err != nil {
		return nil, errors.Wrap(err, "invalid selector")
	}
	joins, err := r.client().Credential_Tenant_Joins.Query().
		Where(filters...).
		Order(ent.Asc(credential_tenant_joins.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func (r *repo) ListPaginated(ctx context.Context, op ListOption) ([]*TenantJoin, error) {
	limit := op.ResultPerPage
	pn := op.PageNumber
	offset := pagination.CalcOffset(pn, limit)

	order := ent.Asc(credential_tenant_joins.FieldCreatedAt)
	if op.Reverse {
		order = ent.Desc(credential_tenant_joins.FieldCreatedAt)
	}

	selector, err := selectorFromOption(op.Selector)
	if err != nil {
		return nil, err
	}
	filters, err := r.selectorToFilter(selector)
	if err != nil {
		return nil, errors.Wrap(err, "invalid selector")
	}

	joins, err := r.client().Credential_Tenant_Joins.Query().
		Where(filters...).
		Order(order).
		Limit(int(limit)).
		Offset(offset).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func selectorFromOption(s *Selector) (*Selector, error) {
	if s == nil {
		return nil, nil
	}
	return s, nil
}

func (r *repo) ListWithoutPagination(ctx context.Context, selector Selector) ([]*TenantJoin, error) {
	filters, err := r.selectorToFilter(&selector)
	if err != nil {
		return nil, errors.Wrap(err, "invalid selector")
	}

	joins, err := r.client().Credential_Tenant_Joins.Query().
		Where(filters...).
		Order(ent.Asc(credential_tenant_joins.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func (r *repo) ListAllByCredentialTypeAndTenantId(ctx context.Context, credentialType v1.CredentialType, tenantId string) ([]*TenantJoin, error) {
	joins, err := r.client().Credential_Tenant_Joins.Query().
		Where(
			credential_tenant_joins.AllocatedTenant(tenantId),
			credential_tenant_joins.HasCredentialWith(credential.TypeEQ(convertCredentialTypeToEnt(credentialType))),
		).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func (r *repo) ListByIDs(ctx context.Context, ids []string) ([]*TenantJoin, error) {
	if len(ids) == 0 {
		return []*TenantJoin{}, nil
	}

	uids := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		uid, err := uuid.Parse(id)
		if err != nil {
			return nil, errors.Wrap(err, "invalid credential tenant join id")
		}
		uids = append(uids, uid)
	}

	joins, err := r.client().Credential_Tenant_Joins.Query().
		Where(credential_tenant_joins.IDIn(uids...)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func (r *repo) ListByCredentialIDsAndTenantIDs(ctx context.Context, credentialIDs []string, tenantIDs []string) ([]*TenantJoin, error) {
	if len(credentialIDs) == 0 || len(tenantIDs) == 0 {
		return []*TenantJoin{}, nil
	}

	uids := make([]uuid.UUID, 0, len(credentialIDs))
	for _, id := range credentialIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			return nil, errors.Wrap(err, "invalid credential id")
		}
		uids = append(uids, uid)
	}

	joins, err := r.client().Credential_Tenant_Joins.Query().
		Where(
			credential_tenant_joins.CredentialIDIn(uids...),
			credential_tenant_joins.AllocatedTenantIn(tenantIDs...),
		).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credential tenant joins")
	}
	return convertEntToTenantJoins(joins), nil
}

func (r *repo) BatchCreate(ctx context.Context, joins []*TenantJoin) ([]*TenantJoin, error) {
	if len(joins) == 0 {
		return []*TenantJoin{}, nil
	}
	builders := make([]*ent.CredentialTenantJoinsCreate, 0, len(joins))
	for _, v := range joins {
		builders = append(builders, r.client().Credential_Tenant_Joins.Create().
			SetDisplayName(v.DisplayName).
			SetAllocatedTenant(v.AllocatedTenant).
			SetCredentialID(uuid.MustParse(v.CredentialID)))
	}
	entJoins, err := r.client().Credential_Tenant_Joins.CreateBulk(builders...).Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to batch create credential tenant joins")
	}
	return convertEntToTenantJoins(entJoins), nil
}

func (r *repo) BatchDelete(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}

	uids := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		uid, err := uuid.Parse(id)
		if err != nil {
			return errors.Wrap(err, "invalid credential tenant join id")
		}
		uids = append(uids, uid)
	}

	_, err := r.client().Credential_Tenant_Joins.Delete().Where(credential_tenant_joins.IDIn(uids...)).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to batch delete credential tenant joins")
	}
	return nil
}

func (r *repo) BatchUpdateDifyCredentialIds(ctx context.Context, idMap map[string]string) error {
	if len(idMap) == 0 {
		return nil
	}

	for id, difyCredentialId := range idMap {
		if difyCredentialId == "" {
			return errors.Errorf("empty dify credential id for join %s", id)
		}
		uid, err := uuid.Parse(id)
		if err != nil {
			return errors.Wrap(err, "invalid credential tenant join id")
		}
		_, err = r.client().Credential_Tenant_Joins.UpdateOneID(uid).SetDifyCredentialID(difyCredentialId).Save(ctx)
		if err != nil {
			return errors.Wrap(err, "failed to update dify credential id")
		}
	}
	return nil
}

func (r *repo) UpdateDifyCredentialId(ctx context.Context, id string, difyCredentialId string) error {
	_, err := r.client().Credential_Tenant_Joins.UpdateOneID(uuid.MustParse(id)).SetDifyCredentialID(difyCredentialId).Save(ctx)
	if ent.IsNotFound(err) {
		return ErrTenantJoinNotFound
	}
	return err
}

func (r *repo) CheckExists(ctx context.Context, join *TenantJoin) (bool, error) {
	count, err := r.client().Credential_Tenant_Joins.Query().
		Where(
			credential_tenant_joins.CredentialID(uuid.MustParse(join.CredentialID)),
			credential_tenant_joins.AllocatedTenant(join.AllocatedTenant),
		).Count(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *repo) CountAll(ctx context.Context) (int, error) {
	return r.client().Credential_Tenant_Joins.Query().Count(ctx)
}

func (r *repo) selectorToFilter(s *Selector) ([]predicate.Credential_Tenant_Joins, error) {
	res := []predicate.Credential_Tenant_Joins{}
	if s == nil {
		return res, nil
	}
	if s.CredentialID != "" {
		res = append(res, credential_tenant_joins.CredentialID(uuid.MustParse(s.CredentialID)))
	}
	// Support both AllocatedTenant and TenantID (TenantID is alias for consumer convenience)
	tenant := s.AllocatedTenant
	if tenant == "" {
		tenant = s.TenantID
	}
	if tenant != "" {
		res = append(res, credential_tenant_joins.AllocatedTenant(tenant))
	}
	if s.DifyCredentialId != "" {
		res = append(res, credential_tenant_joins.DifyCredentialID(s.DifyCredentialId))
	}
	return res, nil
}

func convertEntToTenantJoin(join *ent.Credential_Tenant_Joins) *TenantJoin {
	return &TenantJoin{
		ID:               join.ID.String(),
		DisplayName:      join.DisplayName,
		AllocatedTenant:  join.AllocatedTenant,
		CredentialID:     join.CredentialID.String(),
		DifyCredentialId: join.DifyCredentialID,
		CreatedAt:        join.CreatedAt,
		UpdatedAt:        join.UpdatedAt,
	}
}

func convertEntToTenantJoins(joins []*ent.Credential_Tenant_Joins) []*TenantJoin {
	result := make([]*TenantJoin, 0, len(joins))
	for _, j := range joins {
		result = append(result, convertEntToTenantJoin(j))
	}
	return result
}

func convertCredentialTypeToEnt(credentialType v1.CredentialType) credential.Type {
	switch credentialType {
	case v1.CredentialType_CREDENTIAL_TYPE_MODEL:
		return credential.TypeModel
	case v1.CredentialType_CREDENTIAL_TYPE_PLUGIN:
		return credential.TypePlugin
	default:
		return credential.Type(credentialType)
	}
}

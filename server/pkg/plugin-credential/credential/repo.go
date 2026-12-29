package credential

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/utils"
	"github.com/pkg/errors"
)

type Repo interface {
	data.TransactionalRepository[Repo]
	Get(ctx context.Context, id string) (*Credential, error)
	Create(ctx context.Context, credential *Credential) (*Credential, error)
	Update(ctx context.Context, credential *Credential) error
	Delete(ctx context.Context, id string) error
	ListAllWithoutPagination(ctx context.Context, selector Selector) ([]*Credential, error)
	ListAllWithGroupByPlugin(ctx context.Context, op ListOption) (*ListAllWithGroupByPluginResult, error)
	CountAll(ctx context.Context) (int, error)
	CheckCredentialNameExists(ctx context.Context, credential *Credential) (bool, error)
	GetIsAllTenantCredentials(ctx context.Context) ([]*Credential, error)
	IsProviderCustomerModelExists(ctx context.Context, provider string, modelName string) (bool, error)
	// Legacy transaction methods - for cross-repo transactions in biz layer
	// Prefer using data.WithTx for single-repo transactions
	WithTx(ctx context.Context, fn func(tx *ent.Tx) error) error
	CreateWithTx(ctx context.Context, tx *ent.Tx, credential *Credential) (*Credential, error)
	UpdateWithTx(ctx context.Context, tx *ent.Tx, credential *Credential) error
	DeleteWithTx(ctx context.Context, tx *ent.Tx, id string) error
}

type repo struct {
	enterpriseClient *ent.Client
	tx               *ent.Tx
	logger           *slog.Logger
}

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

func (r *repo) Get(ctx context.Context, id string) (*Credential, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrInvalidID
	}
	cred, err := r.client().Credential.Query().Where(credential.ID(uid)).First(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrCredentialNotFound
	}
	if err != nil {
		return nil, err
	}
	return convertEntCredentialToBiz(cred), nil
}

func (r *repo) Create(ctx context.Context, cred *Credential) (*Credential, error) {
	builder := r.client().Credential.Create().
		SetDisplayName(cred.DisplayName).
		SetPluginName(cred.PluginName).
		SetPluginVersion(cred.PluginVersion).
		SetPluginID(cred.PluginID).
		SetPluginArgs(cred.PluginArgs).
		SetGeneralModel(convertGeneralModelToEnt(cred.GeneralModel)).
		SetCustomModelArgs(cred.CustomModelArgs).
		SetEncryptedToken(cred.EncryptedToken).
		SetType(convertCredentialTypeToEnt(cred.Type)).
		SetPluginIcon(cred.PluginIcon).
		SetPluginIconDark(cred.PluginIconDark).
		SetIsAllTenant(cred.IsAllTenant)
	if cred.ProvisioningHash != "" {
		id, err := uuid.Parse(cred.ID)
		if err != nil {
			return nil, ErrInvalidID
		}
		builder.SetID(id).SetProvisioningHash(cred.ProvisioningHash)
	}
	newCred, err := builder.Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create credential")
	}
	if cred.ProvisioningHash != "" {
		// Ent returns the in-memory timestamp on insert. Jobs must expose the
		// database's exact revision for the next conditional rotation.
		return r.Get(ctx, newCred.ID.String())
	}
	return convertEntCredentialToBiz(newCred), nil
}

func (r *repo) Update(ctx context.Context, cred *Credential) error {
	uid, err := uuid.Parse(cred.ID)
	if err != nil {
		return ErrInvalidID
	}
	builder := r.client().Credential.UpdateOneID(uid).
		SetDisplayName(cred.DisplayName).
		SetPluginName(cred.PluginName).
		SetPluginVersion(cred.PluginVersion).
		SetPluginID(cred.PluginID).
		SetPluginArgs(cred.PluginArgs).
		SetGeneralModel(convertGeneralModelToEnt(cred.GeneralModel)).
		SetCustomModelArgs(cred.CustomModelArgs).
		SetEncryptedToken(cred.EncryptedToken).
		SetType(convertCredentialTypeToEnt(cred.Type)).
		SetPluginIcon(cred.PluginIcon).
		SetPluginIconDark(cred.PluginIconDark).
		SetIsAllTenant(cred.IsAllTenant)
	if cred.ExpectedRevision != nil {
		builder.Where(credential.UpdatedAtEQ(*cred.ExpectedRevision)).
			SetLastRotationOperation(cred.LastRotationOperation).
			SetLastRotationHash(cred.LastRotationHash)
	} else {
		builder.ClearLastRotationOperation().ClearLastRotationHash()
	}
	_, err = builder.Save(ctx)
	if ent.IsNotFound(err) {
		if cred.ExpectedRevision != nil {
			return ErrRevisionConflict
		}
		return ErrCredentialNotFound
	}
	if err != nil {
		return errors.Wrap(err, "failed to update credential")
	}
	return nil
}

func (r *repo) Delete(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrInvalidID
	}
	err = r.client().Credential.DeleteOneID(uid).Exec(ctx)
	if ent.IsNotFound(err) {
		return ErrCredentialNotFound
	}
	if err != nil {
		return errors.Wrapf(err, "failed to delete credential with ID: %s", id)
	}
	return nil
}

// WithTx executes a function within a transaction.
// For cross-repo transactions, use this method. For single-repo transactions, prefer data.WithTx.
func (r *repo) WithTx(ctx context.Context, fn func(tx *ent.Tx) error) error {
	tx, err := r.enterpriseClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if v := recover(); v != nil {
			tx.Rollback()
			panic(v)
		}
	}()
	if err := fn(tx); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			err = errors.Wrapf(err, "rolling back transaction: %v", rerr)
		}
		return err
	}
	return tx.Commit()
}

// CreateWithTx creates a credential within an existing transaction.
func (r *repo) CreateWithTx(ctx context.Context, tx *ent.Tx, cred *Credential) (*Credential, error) {
	newCred, err := tx.Credential.Create().
		SetDisplayName(cred.DisplayName).
		SetPluginName(cred.PluginName).
		SetPluginVersion(cred.PluginVersion).
		SetPluginID(cred.PluginID).
		SetPluginArgs(cred.PluginArgs).
		SetGeneralModel(convertGeneralModelToEnt(cred.GeneralModel)).
		SetCustomModelArgs(cred.CustomModelArgs).
		SetEncryptedToken(cred.EncryptedToken).
		SetType(convertCredentialTypeToEnt(cred.Type)).
		SetPluginIcon(cred.PluginIcon).
		SetPluginIconDark(cred.PluginIconDark).
		SetIsAllTenant(cred.IsAllTenant).
		Save(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create credential with transaction")
	}
	return convertEntCredentialToBiz(newCred), nil
}

// UpdateWithTx updates a credential within an existing transaction.
func (r *repo) UpdateWithTx(ctx context.Context, tx *ent.Tx, cred *Credential) error {
	uid, err := uuid.Parse(cred.ID)
	if err != nil {
		return ErrInvalidID
	}
	_, err = tx.Credential.UpdateOneID(uid).
		SetDisplayName(cred.DisplayName).
		SetPluginName(cred.PluginName).
		SetPluginVersion(cred.PluginVersion).
		SetPluginID(cred.PluginID).
		SetPluginArgs(cred.PluginArgs).
		SetGeneralModel(convertGeneralModelToEnt(cred.GeneralModel)).
		SetCustomModelArgs(cred.CustomModelArgs).
		SetEncryptedToken(cred.EncryptedToken).
		SetPluginIcon(cred.PluginIcon).
		SetPluginIconDark(cred.PluginIconDark).
		SetIsAllTenant(cred.IsAllTenant).
		ClearLastRotationOperation().ClearLastRotationHash().
		Save(ctx)
	if ent.IsNotFound(err) {
		return ErrCredentialNotFound
	}
	if err != nil {
		return errors.Wrap(err, "failed to update credential with transaction")
	}
	return nil
}

// DeleteWithTx deletes a credential within an existing transaction.
func (r *repo) DeleteWithTx(ctx context.Context, tx *ent.Tx, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrInvalidID
	}
	err = tx.Credential.DeleteOneID(uid).Exec(ctx)
	if ent.IsNotFound(err) {
		return ErrCredentialNotFound
	}
	if err != nil {
		return errors.Wrapf(err, "failed to delete credential with ID: %s", id)
	}
	return nil
}

func (r *repo) ListAllWithoutPagination(ctx context.Context, selector Selector) ([]*Credential, error) {
	filters, err := r.selectorToCredentialFilter(&selector)
	if err != nil {
		return nil, errors.Wrap(err, "invalid selector")
	}

	credentials, err := r.client().Credential.Query().
		Where(filters...).
		Order(ent.Asc(credential.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query credentials")
	}

	res := make([]*Credential, 0, len(credentials))
	for _, v := range credentials {
		res = append(res, convertEntCredentialToBiz(v))
	}
	return res, nil
}

func (r *repo) ListAllWithGroupByPlugin(ctx context.Context, op ListOption) (*ListAllWithGroupByPluginResult, error) {
	limit := op.ResultPerPage
	pn := op.PageNumber
	offset := pagination.CalcOffset(pn, limit)

	selector, err := selectorFromOption(op.Selector)
	if err != nil {
		return nil, err
	}
	filters, err := r.selectorToCredentialFilter(selector)
	if err != nil {
		return nil, err
	}

	order := ent.Asc(credential.FieldPluginName)
	if op.Reverse {
		order = ent.Desc(credential.FieldPluginName)
	}

	type PluginGroup struct {
		PluginID       string `json:"plugin_id"`
		PluginName     string `json:"plugin_name"`
		PluginIcon     string `json:"plugin_icon"`
		PluginIconDark string `json:"plugin_icon_dark"`
	}

	pluginGroupsForCount := []PluginGroup{}
	countQuery := r.client().Credential.Query().
		Where(filters...).
		Select(credential.FieldPluginID, credential.FieldPluginName).
		GroupBy(credential.FieldPluginID, credential.FieldPluginName)

	err = countQuery.Scan(ctx, &pluginGroupsForCount)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list plugin groups")
	}

	total := len(pluginGroupsForCount)

	pluginGroups := []PluginGroup{}
	err = r.client().Credential.Query().
		Where(filters...).
		Select(credential.FieldPluginID, credential.FieldPluginName).
		Order(order).
		Limit(int(limit)).
		Offset(offset).
		GroupBy(credential.FieldPluginID, credential.FieldPluginName).
		Scan(ctx, &pluginGroups)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list credentials")
	}

	var orderOptions []credential.OrderOption
	if selector != nil && selector.Type == v1.CredentialType_CREDENTIAL_TYPE_MODEL {
		orderOptions = []credential.OrderOption{
			ent.Desc(credential.FieldGeneralModel),
			ent.Desc(credential.FieldCreatedAt),
		}
	} else {
		orderOptions = []credential.OrderOption{
			ent.Desc(credential.FieldCreatedAt),
		}
	}

	items := make([]*ListCredentialGroupByPluginItem, 0, len(pluginGroups))
	for _, pluginGroup := range pluginGroups {
		credentials, err := r.client().Credential.Query().
			Where(credential.PluginID(pluginGroup.PluginID), credential.PluginName(pluginGroup.PluginName)).
			Where(filters...).
			Order(orderOptions...).
			WithCredentialTenantJoins().
			All(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "failed to list credentials")
		}

		credentialsBiz := make([]*Credential, 0, len(credentials))
		var latestCredential *ent.Credential
		latestVersion := ""

		for _, cred := range credentials {
			credentialsBiz = append(credentialsBiz, convertEntCredentialToBiz(cred))
			if latestCredential == nil || utils.CompareVersions(cred.PluginVersion, latestVersion) > 0 {
				latestCredential = cred
				latestVersion = cred.PluginVersion
			}
		}

		pluginIcon := ""
		pluginIconDark := ""
		if latestCredential != nil {
			pluginIcon = latestCredential.PluginIcon
			pluginIconDark = latestCredential.PluginIconDark
		}

		items = append(items, &ListCredentialGroupByPluginItem{
			PluginID:       pluginGroup.PluginID,
			PluginName:     pluginGroup.PluginName,
			PluginIcon:     pluginIcon,
			PluginIconDark: pluginIconDark,
			Credentials:    credentialsBiz,
		})
	}

	return &ListAllWithGroupByPluginResult{
		Items: items,
		Pagination: &Pagination{
			TotalCount:  int32(total),
			PerPage:     limit,
			CurrentPage: pn,
			TotalPages:  pagination.CalcTotalPages(int32(total), limit),
		},
	}, nil
}

func selectorFromOption(s *Selector) (*Selector, error) {
	if s == nil {
		return nil, nil
	}
	return s, nil
}

func (r *repo) CountAll(ctx context.Context) (int, error) {
	return r.client().Credential.Query().Count(ctx)
}

func (r *repo) CheckCredentialNameExists(ctx context.Context, c *Credential) (bool, error) {
	count, err := r.client().Credential.Query().Where(credential.DisplayName(c.DisplayName)).Count(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *repo) GetIsAllTenantCredentials(ctx context.Context) ([]*Credential, error) {
	credentials, err := r.client().Credential.Query().Where(credential.IsAllTenant(true)).All(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]*Credential, 0, len(credentials))
	for _, v := range credentials {
		res = append(res, convertEntCredentialToBiz(v))
	}
	return res, nil
}

func (r *repo) IsProviderCustomerModelExists(ctx context.Context, provider string, modelName string) (bool, error) {
	count, err := r.client().Credential.Query().
		Where(
			credential.PluginID(provider),
			credential.And(
				credential.CustomModelArgsNotNil(),
			),
		).Count(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *repo) selectorToCredentialFilter(s *Selector) ([]predicate.Credential, error) {
	res := []predicate.Credential{}
	if s == nil {
		return res, nil
	}
	if s.Name != "" {
		res = append(res, credential.Or(credential.PluginNameContains(s.Name), credential.DisplayNameContains(s.Name)))
	}
	if len(s.PluginIDs) > 0 {
		res = append(res, credential.PluginIDIn(s.PluginIDs...))
	}
	if len(s.NotPluginIDs) > 0 {
		res = append(res, credential.PluginIDNotIn(s.NotPluginIDs...))
	}
	if len(s.CredentialIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(s.CredentialIDs))
		for _, id := range s.CredentialIDs {
			ids = append(ids, uuid.MustParse(id))
		}
		res = append(res, credential.IDIn(ids...))
	}
	if len(s.PluginNames) > 0 {
		res = append(res, credential.PluginNameIn(s.PluginNames...))
	}
	if len(s.PluginVersions) > 0 {
		res = append(res, credential.PluginVersionIn(s.PluginVersions...))
	}
	if s.Type != v1.CredentialType_CREDENTIAL_TYPE_ALL {
		res = append(res, credential.TypeEQ(convertCredentialTypeToEnt(s.Type)))
	}
	if s.CustomModels {
		res = append(res, credential.CustomModelArgsNotNil())
	}
	return res, nil
}

func convertEntCredentialToBiz(c *ent.Credential) *Credential {
	res := &Credential{
		ID:                    c.ID.String(),
		DisplayName:           c.DisplayName,
		PluginName:            c.PluginName,
		PluginVersion:         c.PluginVersion,
		PluginID:              c.PluginID,
		PluginArgs:            c.PluginArgs,
		GeneralModel:          convertGeneralModelFromEnt(c.GeneralModel),
		CustomModelArgs:       c.CustomModelArgs,
		EncryptedToken:        c.EncryptedToken,
		CreatedAt:             c.CreatedAt,
		UpdatedAt:             c.UpdatedAt,
		Type:                  convertCredentialTypeFromEnt(c.Type),
		CredentialTenantJoins: []*TenantJoin{},
		PluginIcon:            c.PluginIcon,
		PluginIconDark:        c.PluginIconDark,
		IsAllTenant:           c.IsAllTenant,
		ProvisioningHash:      c.ProvisioningHash,
		LastRotationOperation: c.LastRotationOperation,
		LastRotationHash:      c.LastRotationHash,
	}

	for _, join := range c.Edges.CredentialTenantJoins {
		res.CredentialTenantJoins = append(res.CredentialTenantJoins, &TenantJoin{
			ID:              join.ID.String(),
			AllocatedTenant: join.AllocatedTenant,
			DisplayName:     join.DisplayName,
		})
	}

	res.GetCustomModelArgs()
	return res
}

func convertGeneralModelToEnt(generalModel v1.GeneralModel) credential.GeneralModel {
	switch generalModel {
	case v1.GeneralModel_GENERAL_MODEL_GENERAL:
		return credential.GeneralModelGeneral
	case v1.GeneralModel_GENERAL_MODEL_CUSTOMER:
		return credential.GeneralModelCustomer
	default:
		return credential.GeneralModelUnspecified
	}
}

func convertGeneralModelFromEnt(generalModel credential.GeneralModel) v1.GeneralModel {
	switch generalModel {
	case credential.GeneralModelGeneral:
		return v1.GeneralModel_GENERAL_MODEL_GENERAL
	case credential.GeneralModelCustomer:
		return v1.GeneralModel_GENERAL_MODEL_CUSTOMER
	default:
		return v1.GeneralModel_GENERAL_MODEL_UNSPECIFIED
	}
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

func convertCredentialTypeFromEnt(credentialType credential.Type) v1.CredentialType {
	switch credentialType {
	case credential.TypeModel:
		return v1.CredentialType_CREDENTIAL_TYPE_MODEL
	case credential.TypePlugin:
		return v1.CredentialType_CREDENTIAL_TYPE_PLUGIN
	default:
		return v1.CredentialType(-1)
	}
}

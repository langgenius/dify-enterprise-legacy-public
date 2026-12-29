package data

import (
	"context"
	"database/sql"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	difydata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difybuiltintoolprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyprovidercredential"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/provider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providermodel"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providermodelcredential"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential_tenant_joins"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjob"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjobitem"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/systemsettings"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
)

var credentialJobAdmissionLockID = uuid.MustParse("d3a94d1f-455d-5dcf-9c29-38f27ac63820")

type modelCredentialJobStore struct {
	client *ent.Client
	dify   *difyent.Client
}

func NewModelCredentialJobStore(client difydata.EnterpriseClient, dify difydata.DifyClient) biz.ModelCredentialJobStore {
	return &modelCredentialJobStore{client: client, dify: dify}
}

func (s *modelCredentialJobStore) CheckAdmission(ctx context.Context, key string, items int) (*biz.ModelCredentialJob, error) {
	return checkCredentialJobAdmission(ctx, s.client, key, items)
}

func checkCredentialJobAdmission(ctx context.Context, client *ent.Client, key string, items int) (*biz.ModelCredentialJob, error) {
	inFlight, err := client.ModelCredentialJobItem.Query().
		Where(modelcredentialjobitem.StatusIn("queued", "running")).Count(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := client.ModelCredentialJob.Query().
		Where(modelcredentialjob.IdempotencyKeyEQ(key)).Only(ctx)
	if err == nil {
		job := toModelCredentialJob(existing)
		return &job, nil
	}
	if !ent.IsNotFound(err) {
		return nil, err
	}
	if items > biz.MaxModelCredentialJobItemsInFlight-inFlight {
		return nil, biz.ErrCredentialJobQueueFull
	}
	return nil, nil
}

func (s *modelCredentialJobStore) Submit(ctx context.Context, job biz.ModelCredentialJob, items []biz.ModelCredentialJobItem) (biz.ModelCredentialJob, error) {
	tx, err := s.client.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return biz.ModelCredentialJob{}, err
	}
	defer tx.Rollback()

	// A write on this reserved system row serializes admissions across replicas.
	// Check capacity after acquiring the row lock and keep it through the bulk insert.
	err = tx.SystemSettings.Create().
		SetID(credentialJobAdmissionLockID).
		SetKey("internal.model_credential_job_admission").
		SetValue(job.ID.String()).
		SetLastUpdatedBy(uuid.Nil).
		OnConflictColumns(systemsettings.FieldID).
		Update(func(update *ent.SystemSettingsUpsert) { update.SetValue(job.ID.String()) }).
		Exec(ctx)
	if err != nil {
		return biz.ModelCredentialJob{}, err
	}
	existing, err := checkCredentialJobAdmission(ctx, tx.Client(), job.IdempotencyKey, len(items))
	if err != nil {
		return biz.ModelCredentialJob{}, err
	}
	if existing != nil {
		return *existing, nil
	}

	row, err := tx.ModelCredentialJob.Create().
		SetID(job.ID).
		SetIdempotencyKey(job.IdempotencyKey).
		SetRequestHash(job.RequestHash).
		SetOperation(job.Operation).
		SetPluginID(job.PluginID).
		SetPluginVersion(job.PluginVersion).
		SetTotal(len(items)).
		Save(ctx)
	if ent.IsConstraintError(err) {
		_ = tx.Rollback()
		existing, findErr := s.client.ModelCredentialJob.Query().
			Where(modelcredentialjob.IdempotencyKeyEQ(job.IdempotencyKey)).Only(ctx)
		if findErr != nil {
			return biz.ModelCredentialJob{}, findErr
		}
		return toModelCredentialJob(existing), nil
	}
	if err != nil {
		return biz.ModelCredentialJob{}, err
	}
	builders := make([]*ent.ModelCredentialJobItemCreate, 0, len(items))
	for _, item := range items {
		builders = append(builders, tx.ModelCredentialJobItem.Create().
			SetID(item.ID).
			SetJobID(job.ID).
			SetOperationID(item.OperationID).
			SetWorkspaceID(item.WorkspaceID).
			SetOrdinal(item.Ordinal).
			SetItemRef(item.ItemRef).
			SetPayloadHash(item.PayloadHash).
			SetEncryptedInput(item.EncryptedInput))
	}
	if _, err := tx.ModelCredentialJobItem.CreateBulk(builders...).Save(ctx); err != nil {
		return biz.ModelCredentialJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return biz.ModelCredentialJob{}, err
	}
	return toModelCredentialJob(row), nil
}

func (s *modelCredentialJobStore) Job(ctx context.Context, id uuid.UUID) (biz.ModelCredentialJob, error) {
	row, err := s.client.ModelCredentialJob.Get(ctx, id)
	if err != nil {
		return biz.ModelCredentialJob{}, err
	}
	return toModelCredentialJob(row), nil
}

func (s *modelCredentialJobStore) Counts(ctx context.Context, id uuid.UUID) (map[string]int, error) {
	var rows []struct {
		Status string
		Count  int
	}
	err := s.client.ModelCredentialJobItem.Query().
		Where(modelcredentialjobitem.JobIDEQ(id)).
		GroupBy(modelcredentialjobitem.FieldStatus).Aggregate(ent.Count()).Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.Status] = row.Count
	}
	return counts, nil
}

func (s *modelCredentialJobStore) Items(ctx context.Context, id uuid.UUID, status string, cursor, limit int) ([]biz.ModelCredentialJobItem, error) {
	query := s.client.ModelCredentialJobItem.Query().Where(
		modelcredentialjobitem.JobIDEQ(id), modelcredentialjobitem.OrdinalGT(cursor),
	)
	if status != "" {
		query.Where(modelcredentialjobitem.StatusEQ(status))
	}
	rows, err := query.Order(ent.Asc(modelcredentialjobitem.FieldOrdinal)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]biz.ModelCredentialJobItem, 0, len(rows))
	for _, row := range rows {
		item := toModelCredentialJobItem(row)
		item.EncryptedInput = ""
		items = append(items, item)
	}
	return items, nil
}

func eligibleCredentialJobItem(now time.Time) predicate.ModelCredentialJobItem {
	return modelcredentialjobitem.Or(
		modelcredentialjobitem.And(modelcredentialjobitem.StatusEQ("queued"), modelcredentialjobitem.NextRunLTE(now)),
		modelcredentialjobitem.And(modelcredentialjobitem.StatusEQ("running"), modelcredentialjobitem.LeaseUntilLTE(now)),
	)
}

func (s *modelCredentialJobStore) Claim(ctx context.Context, now time.Time, lease time.Duration) (*biz.ModelCredentialJobItem, error) {
	eligible := eligibleCredentialJobItem(now)
	for {
		row, err := s.client.ModelCredentialJobItem.Query().Where(eligible).
			Order(ent.Asc(modelcredentialjobitem.FieldNextRun, modelcredentialjobitem.FieldID)).First(ctx)
		if ent.IsNotFound(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}

		update := s.client.ModelCredentialJobItem.Update().Where(
			modelcredentialjobitem.IDEQ(row.ID), modelcredentialjobitem.AttemptsEQ(row.Attempts),
		)
		if row.Status == "running" {
			// Count the abandoned execution only while its exact lease still owns the item.
			update.Where(modelcredentialjobitem.StatusEQ("running"),
				modelcredentialjobitem.LeaseTokenEQ(row.LeaseToken), modelcredentialjobitem.LeaseUntilLTE(now))
			if row.Attempts < biz.MaxModelCredentialJobAttempts {
				row.Attempts++
				update.AddAttempts(1)
			}
			if row.Attempts >= biz.MaxModelCredentialJobAttempts {
				failed, err := update.SetStatus("failed").SetErrorCode("LEASE_EXHAUSTED").SetRetryable(false).
					ClearEncryptedInput().ClearLeaseToken().ClearLeaseUntil().Save(ctx)
				if err != nil || failed == 0 {
					return nil, err
				}
				continue
			}
		} else {
			update.Where(modelcredentialjobitem.StatusEQ("queued"), modelcredentialjobitem.NextRunLTE(now))
		}

		token := uuid.NewString()
		claimed, err := update.SetStatus("running").SetLeaseToken(token).SetLeaseUntil(now.Add(lease)).Save(ctx)
		if err != nil || claimed == 0 {
			return nil, err
		}
		row.Status = "running"
		row.LeaseToken = token
		item := toModelCredentialJobItem(row)
		return &item, nil
	}
}

func (s *modelCredentialJobStore) Finish(ctx context.Context, item biz.ModelCredentialJobItem) error {
	update := s.client.ModelCredentialJobItem.Update().Where(
		modelcredentialjobitem.IDEQ(item.ID),
		modelcredentialjobitem.StatusEQ("running"),
		modelcredentialjobitem.LeaseTokenEQ(item.LeaseToken),
	).SetStatus(item.Status).SetStage(item.Stage).SetCredentialID(item.CredentialID).
		SetRevision(item.Revision).SetErrorCode(item.ErrorCode).SetRetryable(item.Retryable).
		SetAttempts(item.Attempts).SetNextRun(item.NextRun).ClearLeaseToken().ClearLeaseUntil()
	if item.Status != "queued" {
		update.ClearEncryptedInput()
	}
	_, err := update.Save(ctx)
	return err
}

func (s *modelCredentialJobStore) Allocations(ctx context.Context, workspaceID uuid.UUID, pluginID string, cursor uuid.UUID, limit int) ([]biz.ModelCredentialAllocation, error) {
	filters := []predicate.Credential{credential.TypeEQ(credential.TypeModel)}
	if pluginID != "" {
		filters = append(filters, credential.PluginIDEQ(pluginID))
	}
	query := s.client.Credential_Tenant_Joins.Query().Where(
		credential_tenant_joins.AllocatedTenantEQ(workspaceID.String()),
		credential_tenant_joins.HasCredentialWith(filters...),
	)
	if cursor != uuid.Nil {
		query.Where(credential_tenant_joins.IDGT(cursor))
	}
	rows, err := query.Order(ent.Asc(credential_tenant_joins.FieldID)).Limit(limit).WithCredential(func(query *ent.CredentialQuery) {
		query.Select(credentialSummaryColumns()...)
	}).All(ctx)
	if err != nil {
		return nil, err
	}

	providerIDs := make([]uuid.UUID, 0, len(rows))
	modelIDs := make([]string, 0, len(rows))
	credentialIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		credentialIDs = append(credentialIDs, row.CredentialID)
		id, err := uuid.Parse(row.DifyCredentialID)
		if err == nil && row.Edges.Credential.GeneralModel == credential.GeneralModelCustomer {
			modelIDs = append(modelIDs, id.String())
		} else if err == nil {
			providerIDs = append(providerIDs, id)
		}
	}
	workspaceCounts, err := s.workspaceCounts(ctx, credentialIDs)
	if err != nil {
		return nil, err
	}
	active, err := s.activeCredentials(ctx, workspaceID, providerIDs, modelIDs)
	if err != nil {
		return nil, err
	}
	out := make([]biz.ModelCredentialAllocation, 0, len(rows))
	for _, row := range rows {
		cred := row.Edges.Credential
		activeID, _ := uuid.Parse(row.DifyCredentialID)
		out = append(out, biz.ModelCredentialAllocation{
			EnterpriseCredentialSummary: credentialSummary(cred, workspaceCounts[cred.ID]),
			ID:                          row.ID, WorkspaceID: workspaceID, Synchronized: activeID != uuid.Nil, Active: active[activeID],
		})
	}
	return out, nil
}

// Count bindings across the enterprise for only the credentials on this page.
// A credential may have duplicate legacy joins for the same workspace.
func (s *modelCredentialJobStore) workspaceCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []struct {
		CredentialID uuid.UUID `json:"credential_id"`
		Count        int       `json:"workspace_count"`
	}
	err := s.client.Credential_Tenant_Joins.Query().
		Where(credential_tenant_joins.CredentialIDIn(ids...)).
		GroupBy(credential_tenant_joins.FieldCredentialID).
		Aggregate(func(sel *entsql.Selector) string {
			return entsql.As(entsql.Count(entsql.Distinct(sel.C(credential_tenant_joins.FieldAllocatedTenant))), "workspace_count")
		}).Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	counts := make(map[uuid.UUID]int, len(rows))
	for _, row := range rows {
		counts[row.CredentialID] = row.Count
	}
	return counts, nil
}

func (s *modelCredentialJobStore) activeCredentials(ctx context.Context, workspaceID uuid.UUID, providerIDs []uuid.UUID, modelIDs []string) (map[uuid.UUID]bool, error) {
	active := make(map[uuid.UUID]bool)
	if len(providerIDs) != 0 {
		providers, err := s.dify.Provider.Query().Where(
			provider.TenantIDEQ(workspaceID.String()), provider.ProviderTypeEQ("custom"), provider.IsValidEQ(true),
			provider.CredentialIDIn(providerIDs...),
		).Select(provider.FieldCredentialID).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, provider := range providers {
			if provider.CredentialID != nil {
				active[*provider.CredentialID] = true
			}
		}
	}
	if len(modelIDs) != 0 {
		models, err := s.dify.ProviderModel.Query().Where(
			providermodel.TenantIDEQ(workspaceID.String()), providermodel.CredentialIDIn(modelIDs...), providermodel.IsValidEQ(true),
		).Select(providermodel.FieldCredentialID).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, model := range models {
			if id, err := uuid.Parse(model.CredentialID); err == nil {
				active[id] = true
			}
		}
	}
	return active, nil
}

func toModelCredentialJob(row *ent.ModelCredentialJob) biz.ModelCredentialJob {
	return biz.ModelCredentialJob{
		ID: row.ID, IdempotencyKey: row.IdempotencyKey, RequestHash: row.RequestHash,
		Operation: row.Operation, PluginID: row.PluginID, PluginVersion: row.PluginVersion, Total: row.Total,
	}
}

func toModelCredentialJobItem(row *ent.ModelCredentialJobItem) biz.ModelCredentialJobItem {
	return biz.ModelCredentialJobItem{
		ID: row.ID, JobID: row.JobID, OperationID: row.OperationID, WorkspaceID: row.WorkspaceID,
		Ordinal: row.Ordinal, ItemRef: row.ItemRef, PayloadHash: row.PayloadHash, EncryptedInput: row.EncryptedInput,
		Status: row.Status, Stage: row.Stage, CredentialID: row.CredentialID, Revision: row.Revision,
		ErrorCode: row.ErrorCode, Retryable: row.Retryable, Attempts: row.Attempts, NextRun: row.NextRun, LeaseToken: row.LeaseToken,
	}
}

func (s *modelCredentialJobStore) ProjectionExists(ctx context.Context, workspaceID, credentialID string, customModel bool) (bool, error) {
	id, err := uuid.Parse(credentialID)
	if err != nil {
		return false, err
	}
	if customModel {
		return s.dify.ProviderModelCredential.Query().Where(
			providermodelcredential.IDEQ(id), providermodelcredential.TenantIDEQ(workspaceID),
		).Exist(ctx)
	}
	return s.dify.DifyProviderCredential.Query().Where(
		difyprovidercredential.IDEQ(id), difyprovidercredential.TenantIDEQ(workspaceID),
	).Exist(ctx)
}

func (s *modelCredentialJobStore) ToolProjectionExists(ctx context.Context, workspaceID, credentialID, provider string) (bool, error) {
	id, err := uuid.Parse(credentialID)
	if err != nil {
		return false, err
	}
	return s.dify.DifyBuiltinToolProvider.Query().Where(
		difybuiltintoolprovider.IDEQ(id), difybuiltintoolprovider.TenantIDEQ(workspaceID),
		difybuiltintoolprovider.ProviderEQ(provider), difybuiltintoolprovider.CredentialTypeEQ("api-key"),
	).Exist(ctx)
}

package data

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	difydata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entcredential "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/credential"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/hook"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjobitem"
	credential "github.com/langgenius/dify-enterprise/pkg/plugin-credential/credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/require"
)

func newCredentialJobTestDB(t *testing.T) *ent.Client {
	t.Helper()
	client, err := difydata.NewEnterpriseClientWithMigrateForTest(testdb.New(t))
	require.NoError(t, err)
	db := (*ent.Client)(client)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return db
}

func TestModelCredentialJobStore_AllocationsCountDistinctWorkspaces(t *testing.T) {
	ctx := t.Context()
	db := newCredentialJobTestDB(t)
	store := NewModelCredentialJobStore(db, nil)
	target, other := uuid.New(), uuid.New()
	add := func(name string, all bool, tenants ...uuid.UUID) uuid.UUID {
		t.Helper()
		cred := db.Credential.Create().SetDisplayName(name).SetPluginName("model").
			SetPluginID("school/model").SetPluginVersion("1.2.3").SetType(entcredential.TypeModel).
			SetEncryptedToken("encrypted").SetIsAllTenant(all).SaveX(ctx)
		for _, tenant := range tenants {
			db.Credential_Tenant_Joins.Create().SetCredentialID(cred.ID).SetAllocatedTenant(tenant.String()).
				SetDisplayName(name).SaveX(ctx)
		}
		return cred.ID
	}
	independent := add("independent", false, target)
	global := add("global", true, target)
	shared := add("shared", false, target, other, other)
	add("unrelated", false, other)

	allocations, err := store.Allocations(ctx, target, "school/model", uuid.Nil, 10)
	require.NoError(t, err)
	require.Len(t, allocations, 3)
	for _, allocation := range allocations {
		require.Equal(t, target, allocation.WorkspaceID)
		require.Equal(t, allocation.CredentialID != independent, allocation.IsShared)
		require.Equal(t, allocation.CredentialID == global, allocation.IsAllTenant)
		if allocation.CredentialID == shared {
			require.Equal(t, 2, allocation.WorkspaceCount)
		} else {
			require.Equal(t, 1, allocation.WorkspaceCount)
		}
	}
	empty, err := store.Allocations(ctx, uuid.New(), "", uuid.Nil, 10)
	require.NoError(t, err)
	require.Empty(t, empty)
}

func TestModelCredentialJobStore_ToolProjectionRequiresScopedAPIKey(t *testing.T) {
	ctx := t.Context()
	db := testdb.NewDifyCredentialClient(t)
	tenant, provider := uuid.NewString(), "school/search/search"
	create := func(kind string) string {
		t.Helper()
		record, err := db.DifyBuiltinToolProvider.Create().
			SetName(kind).SetTenantID(tenant).SetProvider(provider).SetUserID(uuid.NewString()).
			SetCredentialType(kind).SetEncryptedCredentials("{}").SetIsDefault(false).SetExpiresAt(0).Save(ctx)
		require.NoError(t, err)
		return record.ID.String()
	}
	key, oauth := create("api-key"), create("oauth2")
	store := NewModelCredentialJobStore(nil, db)
	for _, tc := range []struct {
		tenant, id, provider string
		exists               bool
	}{
		{tenant, key, provider, true},
		{uuid.NewString(), key, provider, false},
		{tenant, key, "other/search/search", false},
		{tenant, uuid.NewString(), provider, false},
		{tenant, oauth, provider, false},
	} {
		found, err := store.ToolProjectionExists(ctx, tc.tenant, tc.id, tc.provider)
		require.NoError(t, err)
		require.Equal(t, tc.exists, found, "%+v", tc)
	}
	_, err := store.ToolProjectionExists(ctx, tenant, "invalid-id", provider)
	require.Error(t, err)
}

func TestModelCredentialJobStore_LeaseRecoveryAndIdempotentSubmission(t *testing.T) {
	ctx := t.Context()
	db := newCredentialJobTestDB(t)
	store := NewModelCredentialJobStore(db, nil)
	job := biz.ModelCredentialJob{
		ID: uuid.New(), IdempotencyKey: "student-import", Operation: "create_and_assign",
		PluginID: "school/test-model", PluginVersion: "1.2.3", RequestHash: "fingerprint",
	}
	item := biz.ModelCredentialJobItem{
		ID: uuid.New(), JobID: job.ID, OperationID: uuid.New(), WorkspaceID: uuid.New(),
		Ordinal: 1, ItemRef: "student", PayloadHash: "item-fingerprint", EncryptedInput: "encrypted",
	}

	saved, err := store.Submit(ctx, job, []biz.ModelCredentialJobItem{item})
	require.NoError(t, err)
	require.Equal(t, job.ID, saved.ID)
	duplicate := job
	duplicate.ID = uuid.New()
	saved, err = store.Submit(ctx, duplicate, []biz.ModelCredentialJobItem{item})
	require.NoError(t, err)
	require.Equal(t, job.ID, saved.ID)

	now := time.Now().UTC().Add(time.Second)
	first, err := store.Claim(ctx, now, time.Minute)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Zero(t, first.Attempts)
	require.Equal(t, item.EncryptedInput, first.EncryptedInput)
	unavailable, err := store.Claim(ctx, now, time.Minute)
	require.NoError(t, err)
	require.Nil(t, unavailable)

	next, err := store.Claim(ctx, now.Add(2*time.Minute), time.Minute)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, 1, next.Attempts)
	require.NotEqual(t, first.LeaseToken, next.LeaseToken)
	first.Status = "failed"
	require.NoError(t, store.Finish(ctx, *first))
	next.Status, next.Stage = "succeeded", "assign"
	require.NoError(t, store.Finish(ctx, *next))

	counts, err := store.Counts(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, map[string]int{"succeeded": 1}, counts)
	items, err := store.Items(ctx, job.ID, "succeeded", 0, 10)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Empty(t, items[0].EncryptedInput)
	require.Empty(t, items[0].ErrorCode)
	row, err := db.ModelCredentialJobItem.Query().Where(modelcredentialjobitem.IDEQ(item.ID)).Only(ctx)
	require.NoError(t, err)
	require.Empty(t, row.EncryptedInput)
}

func TestModelCredentialJobStore_AbandonedLeasesExhaustRetryBudget(t *testing.T) {
	ctx := t.Context()
	db := newCredentialJobTestDB(t)
	store := NewModelCredentialJobStore(db, nil)
	job, items := credentialJobBatch("lease-exhaustion", 1)
	_, err := store.Submit(ctx, job, items)
	require.NoError(t, err)

	queued, err := db.ModelCredentialJobItem.Get(ctx, items[0].ID)
	require.NoError(t, err)
	now := queued.NextRun
	const lease = time.Minute
	var last *biz.ModelCredentialJobItem
	for attempts := range biz.MaxModelCredentialJobAttempts {
		last, err = store.Claim(ctx, now, lease)
		require.NoError(t, err)
		require.NotNil(t, last)
		require.Equal(t, attempts, last.Attempts)
		require.Equal(t, items[0].EncryptedInput, last.EncryptedInput)
		claimed, err := db.ModelCredentialJobItem.Get(ctx, last.ID)
		require.NoError(t, err)
		// Check the inclusive expiry boundary using the stored timestamp precision.
		now = claimed.LeaseUntil
	}

	_, err = store.CheckAdmission(ctx, "new-batch", biz.MaxModelCredentialJobItemsInFlight)
	require.ErrorIs(t, err, biz.ErrCredentialJobQueueFull)
	claim, err := store.Claim(ctx, now, lease)
	require.NoError(t, err)
	require.Nil(t, claim)

	last.Status = "succeeded"
	require.NoError(t, store.Finish(ctx, *last))
	row, err := db.ModelCredentialJobItem.Get(ctx, items[0].ID)
	require.NoError(t, err)
	require.Equal(t, "failed", row.Status)
	require.Equal(t, "LEASE_EXHAUSTED", row.ErrorCode)
	require.Equal(t, biz.MaxModelCredentialJobAttempts, row.Attempts)
	require.False(t, row.Retryable)
	require.Empty(t, row.EncryptedInput)
	require.Empty(t, row.LeaseToken)
	require.True(t, row.LeaseUntil.IsZero())
	existing, err := store.CheckAdmission(ctx, "new-batch", biz.MaxModelCredentialJobItemsInFlight)
	require.NoError(t, err)
	require.Nil(t, existing)
}

func credentialJobBatch(key string, count int) (biz.ModelCredentialJob, []biz.ModelCredentialJobItem) {
	job := biz.ModelCredentialJob{
		ID: uuid.New(), IdempotencyKey: key, Operation: "rotate", RequestHash: key,
		PluginID: "school/model", PluginVersion: "1.2.3", Total: count,
	}
	items := make([]biz.ModelCredentialJobItem, count)
	for i := range items {
		items[i] = biz.ModelCredentialJobItem{
			ID: uuid.New(), JobID: job.ID, OperationID: uuid.New(), WorkspaceID: uuid.New(),
			Ordinal: i + 1, ItemRef: fmt.Sprintf("student-%d", i), EncryptedInput: "encrypted",
		}
	}
	return job, items
}

func TestCredentialJobQueueLimitIncludesRunningItemsAndAllowsReplay(t *testing.T) {
	ctx := t.Context()
	db := newCredentialJobTestDB(t)
	store := NewModelCredentialJobStore(db, nil)
	first, firstItems := credentialJobBatch("first", 500)
	_, err := store.Submit(ctx, first, firstItems)
	require.NoError(t, err)
	running, err := store.Claim(ctx, time.Now().Add(time.Second), time.Minute)
	require.NoError(t, err)
	require.NotNil(t, running)
	second, secondItems := credentialJobBatch("second", 500)
	_, err = store.Submit(ctx, second, secondItems)
	require.NoError(t, err)

	replayed, err := store.CheckAdmission(ctx, first.IdempotencyKey, len(firstItems))
	require.NoError(t, err)
	require.Equal(t, first.ID, replayed.ID)
	duplicate, duplicateItems := credentialJobBatch(first.IdempotencyKey, 500)
	replay, err := store.Submit(ctx, duplicate, duplicateItems)
	require.NoError(t, err)
	require.Equal(t, first.ID, replay.ID)

	third, thirdItems := credentialJobBatch("third", 1)
	_, err = store.CheckAdmission(ctx, third.IdempotencyKey, len(thirdItems))
	require.ErrorIs(t, err, biz.ErrCredentialJobQueueFull)
	_, err = store.Submit(ctx, third, thirdItems)
	require.ErrorIs(t, err, biz.ErrCredentialJobQueueFull)
	require.Equal(t, 2, db.ModelCredentialJob.Query().CountX(ctx))
	require.Equal(t, 1_000, db.ModelCredentialJobItem.Query().CountX(ctx))

	running.Status = "failed"
	require.NoError(t, store.Finish(ctx, *running))
	_, err = store.Submit(ctx, third, thirdItems)
	require.NoError(t, err)
	inFlight := db.ModelCredentialJobItem.Query().Where(modelcredentialjobitem.StatusIn("queued", "running"))
	require.Equal(t, 1_000, inFlight.CountX(ctx))
}

func TestModelCredentialRotationUsesRevisionAndPreservesIdentity(t *testing.T) {
	ctx := t.Context()
	db := newCredentialJobTestDB(t)
	normalizedRevision := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// SQLite accepts duplicate SET targets, while PostgreSQL rejects them.
	db.Credential.Use(func(next ent.Mutator) ent.Mutator {
		return hook.CredentialFunc(func(ctx context.Context, m *ent.CredentialMutation) (ent.Value, error) {
			_, setOperation := m.LastRotationOperation()
			_, setHash := m.LastRotationHash()
			require.False(t, setOperation && m.LastRotationOperationCleared())
			require.False(t, setHash && m.LastRotationHashCleared())
			result, err := next.Mutate(ctx, m)
			if err != nil || m.Op() != ent.OpCreate {
				return result, err
			}
			// Simulate an insert whose stored timestamp differs from the returned row.
			created := result.(*ent.Credential)
			return result, db.Credential.UpdateOneID(created.ID).SetUpdatedAt(normalizedRevision).Exec(ctx)
		})
	})
	repo := credential.NewRepo(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	initial, err := repo.Create(ctx, &credential.Credential{
		ID: uuid.NewString(), ProvisioningHash: "initial", DisplayName: "Student credential",
		Type: v1.CredentialType_CREDENTIAL_TYPE_MODEL, GeneralModel: v1.GeneralModel_GENERAL_MODEL_GENERAL,
		PluginID: "school/model", PluginVersion: "1.2.3", EncryptedToken: "encrypted",
		PluginArgs: map[string]any{"api_key": "encrypted-previous"},
	})
	require.NoError(t, err)
	persisted, err := repo.Get(ctx, initial.ID)
	require.NoError(t, err)
	require.True(t, persisted.UpdatedAt.Equal(normalizedRevision))
	require.True(t, initial.UpdatedAt.Equal(persisted.UpdatedAt), "the returned revision must match the stored timestamp")

	rotation := *initial
	rotation.ExpectedRevision = &initial.UpdatedAt
	rotation.LastRotationOperation = uuid.NewString()
	rotation.LastRotationHash = "rotation-fingerprint"
	rotation.PluginArgs = map[string]any{"api_key": "encrypted-replacement"}
	require.NoError(t, repo.Update(ctx, &rotation))
	result, err := repo.Get(ctx, initial.ID)
	require.NoError(t, err)
	require.Equal(t, initial.ID, result.ID)
	require.Equal(t, "initial", result.ProvisioningHash)
	require.Equal(t, "rotation-fingerprint", result.LastRotationHash)
	require.Equal(t, rotation.LastRotationOperation, result.LastRotationOperation)
	require.Equal(t, "encrypted-replacement", result.PluginArgs["api_key"])

	rotation.PluginArgs = map[string]any{"api_key": "stale-write"}
	require.ErrorIs(t, repo.Update(ctx, &rotation), credential.ErrRevisionConflict)
	result, err = repo.Get(ctx, initial.ID)
	require.NoError(t, err)
	require.Equal(t, "encrypted-replacement", result.PluginArgs["api_key"])

	// An ordinary update must invalidate markers left by a previous rotation.
	require.NoError(t, repo.Update(ctx, result))
	updated, err := repo.Get(ctx, initial.ID)
	require.NoError(t, err)
	require.Empty(t, updated.LastRotationOperation)
	require.Empty(t, updated.LastRotationHash)
}

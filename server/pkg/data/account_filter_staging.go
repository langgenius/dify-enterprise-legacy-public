package data

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/enterpriseaccountfilterstaging"
)

const (
	DefaultAccountFilterScope        = "account_filter_default"
	UnknownAccountFilterScope        = "unknown"
	AccountFilterScopeGroupName      = "account_filter_group_name"
	AccountFilterScopeWhitelistCount = "account_filter_whitelist_count"
	AccountFilterScopeWhitelistList  = "account_filter_whitelist_list"
	AccountFilterScopeGroupMembers   = "account_filter_group_members"
	AccountFilterScopeRootMembers    = "account_filter_root_members"
	DefaultAccountFilterStagingTTL   = 10 * time.Minute
	DefaultStagingThreshold          = 500
	DefaultStagingMaxCandidates      = 50000
	DefaultStagingCleanupBatchSize   = 1000
	DefaultStagingCleanupMaxBatches  = 50
)

const accountFilterStagingBatchSize = 1000

var ErrAccountFilterCandidatesTooLarge = errors.New("account filter candidates exceed max limit")
var ErrAccountFilterStagingWriteFailed = errors.New("account filter staging write failed")

// AccountFilterStagingError carries structured metadata for staging failures.
type AccountFilterStagingError struct {
	Op            string
	CandidateSize int
	Threshold     int
	MaxCandidates int
	ScopeType     string
	RequestID     string
	Err           error
}

type AccountFilterStagingFailureContext struct {
	RequestID     string
	Threshold     int
	MaxCandidates int
}

func ExtractAccountFilterStagingFailureContext(
	err error,
	defaultThreshold int,
	defaultMaxCandidates int,
) AccountFilterStagingFailureContext {
	ctx := AccountFilterStagingFailureContext{
		Threshold:     defaultThreshold,
		MaxCandidates: defaultMaxCandidates,
	}
	if stagingErr := (*AccountFilterStagingError)(nil); errors.As(err, &stagingErr) {
		if stagingErr.RequestID != "" {
			ctx.RequestID = stagingErr.RequestID
		}
		if stagingErr.Threshold > 0 {
			ctx.Threshold = stagingErr.Threshold
		}
		if stagingErr.MaxCandidates > 0 {
			ctx.MaxCandidates = stagingErr.MaxCandidates
		}
	}
	return ctx
}

func (e *AccountFilterStagingError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf(
		"account filter staging op=%s failed: candidate_size=%d threshold=%d max_candidates=%d scope_type=%s request_id=%s: %v",
		e.Op,
		e.CandidateSize,
		e.Threshold,
		e.MaxCandidates,
		e.ScopeType,
		e.RequestID,
		e.Err,
	)
}

func (e *AccountFilterStagingError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func ShouldUseAccountFilterStaging(driver common.DBDriver, candidateSize int, threshold int, maxCandidates int) (bool, error) {
	if candidateSize <= 0 {
		return false, nil
	}

	if threshold <= 0 {
		threshold = DefaultStagingThreshold
	}
	if maxCandidates <= 0 {
		maxCandidates = DefaultStagingMaxCandidates
	}
	if candidateSize > maxCandidates {
		return false, &AccountFilterStagingError{
			Op:            "should_use",
			CandidateSize: candidateSize,
			Threshold:     threshold,
			MaxCandidates: maxCandidates,
			Err:           ErrAccountFilterCandidatesTooLarge,
		}
	}

	if driver == common.EnginePostgres {
		return false, nil
	}
	return candidateSize > threshold, nil
}

func CreateAccountFilterStaging(ctx context.Context,
	client *dify_ent.Client,
	accountIDs []uuid.UUID,
	scopeType string,
	ttl time.Duration,
) (string, error) {
	requestID := uuid.NewString()
	if len(accountIDs) == 0 {
		return requestID, nil
	}

	if ttl <= 0 {
		ttl = DefaultAccountFilterStagingTTL
	}
	if scopeType == "" {
		scopeType = DefaultAccountFilterScope
	}

	uniqueIDs := dedupeUUIDs(accountIDs)
	expiredAt := time.Now().UTC().Add(ttl)

	for start := 0; start < len(uniqueIDs); start += accountFilterStagingBatchSize {
		end := min(start+accountFilterStagingBatchSize, len(uniqueIDs))

		builders := make([]*dify_ent.EnterpriseAccountFilterStagingCreate, 0, end-start)
		for _, accountID := range uniqueIDs[start:end] {
			create := client.EnterpriseAccountFilterStaging.Create().
				SetRequestID(requestID).
				SetAccountID(accountID).
				SetScopeType(scopeType).
				SetExpiredAt(expiredAt)
			builders = append(builders, create)
		}

		if _, err := client.EnterpriseAccountFilterStaging.CreateBulk(builders...).Save(ctx); err != nil {
			return "", &AccountFilterStagingError{
				Op:            "create_staging",
				CandidateSize: len(uniqueIDs),
				ScopeType:     scopeType,
				RequestID:     requestID,
				Err:           fmt.Errorf("%w: %w", ErrAccountFilterStagingWriteFailed, err),
			}
		}
	}

	return requestID, nil
}

func CleanupAccountFilterStaging(ctx context.Context, client *dify_ent.Client, requestID string) error {
	if requestID == "" {
		return nil
	}
	_, err := client.EnterpriseAccountFilterStaging.Delete().
		Where(enterpriseaccountfilterstaging.RequestID(requestID)).
		Exec(ctx)
	return err
}

func BuildAccountFilterStagingCleanup(
	ctx context.Context,
	logger *slog.Logger,
	client *dify_ent.Client,
	requestID string,
	scopeType string,
) func() {
	if requestID == "" {
		return func() {}
	}
	return func() {
		if err := CleanupAccountFilterStaging(ctx, client, requestID); err != nil {
			logger.ErrorContext(
				ctx,
				"failed to cleanup account filter staging",
				"scope_type", scopeType,
				"request_id", requestID,
				"error", err,
			)
		}
	}
}

func BuildAccountFilterInPredicate(
	ctx context.Context,
	driver common.DBDriver,
	logger *slog.Logger,
	client *dify_ent.Client,
	field string,
	accountIDs []uuid.UUID,
	scopeType string,
	threshold int,
	maxCandidates int,
) (func(*sql.Selector), func(), error) {
	filterPredicate := UUIDFieldInArray(field, accountIDs)
	cleanup := func() {}
	useStaging, strategyErr := ShouldUseAccountFilterStaging(driver, len(accountIDs), threshold, maxCandidates)
	if strategyErr != nil {
		return nil, nil, strategyErr
	}
	if !useStaging {
		return filterPredicate, cleanup, nil
	}
	requestID, createErr := CreateAccountFilterStaging(
		ctx,
		client,
		accountIDs,
		scopeType,
		DefaultAccountFilterStagingTTL,
	)
	if createErr != nil {
		return nil, nil, createErr
	}
	filterPredicate = AccountFieldInStagingWithScope(field, requestID, scopeType)
	cleanup = BuildAccountFilterStagingCleanup(ctx, logger, client, requestID, scopeType)
	return filterPredicate, cleanup, nil
}

func BuildAccountFilterNotInPredicate(
	ctx context.Context,
	driver common.DBDriver,
	logger *slog.Logger,
	client *dify_ent.Client,
	field string,
	accountIDs []uuid.UUID,
	scopeType string,
	threshold int,
	maxCandidates int,
) (func(*sql.Selector), func(), error) {
	filterPredicate := UUIDFieldNotInArray(field, accountIDs)
	cleanup := func() {}
	useStaging, strategyErr := ShouldUseAccountFilterStaging(driver, len(accountIDs), threshold, maxCandidates)
	if strategyErr != nil {
		return nil, nil, strategyErr
	}
	if !useStaging {
		return filterPredicate, cleanup, nil
	}
	requestID, createErr := CreateAccountFilterStaging(
		ctx,
		client,
		accountIDs,
		scopeType,
		DefaultAccountFilterStagingTTL,
	)
	if createErr != nil {
		return nil, nil, createErr
	}
	filterPredicate = AccountFieldNotInStaging(field, requestID)
	cleanup = BuildAccountFilterStagingCleanup(ctx, logger, client, requestID, scopeType)
	return filterPredicate, cleanup, nil
}

func CleanupExpiredAccountFilterStaging(ctx context.Context,
	client *dify_ent.Client,
	now time.Time,
	batchSize int,
	maxBatches int,
) (int, error) {
	if batchSize <= 0 {
		batchSize = DefaultStagingCleanupBatchSize
	}
	if maxBatches <= 0 {
		maxBatches = DefaultStagingCleanupMaxBatches
	}

	totalDeleted := 0
	for i := 0; i < maxBatches; i++ {
		ids, err := client.EnterpriseAccountFilterStaging.Query().
			Where(enterpriseaccountfilterstaging.ExpiredAtLT(now)).
			Limit(batchSize).
			IDs(ctx)
		if err != nil {
			return totalDeleted, err
		}
		if len(ids) == 0 {
			break
		}

		deleted, err := client.EnterpriseAccountFilterStaging.Delete().
			Where(enterpriseaccountfilterstaging.IDIn(ids...)).
			Exec(ctx)
		if err != nil {
			return totalDeleted, err
		}
		totalDeleted += deleted
		if len(ids) < batchSize {
			break
		}
	}
	return totalDeleted, nil
}

func AccountFieldInStagingWithScope(field string, requestID string, scopeType string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if requestID == "" {
			if scopeType == "" {
				scopeType = UnknownAccountFilterScope
			}
			slog.Warn(
				"account filter staging request_id is empty, fallback to FALSE predicate",
				"scope_type", scopeType,
				"request_id", requestID,
				"field", field,
				"fallback_behavior", "where_false",
			)
			s.Where(sql.P(func(b *sql.Builder) { b.WriteString("FALSE") }))
			return
		}

		t := sql.Table(enterpriseaccountfilterstaging.Table)
		subquery := sql.Select(t.C(enterpriseaccountfilterstaging.FieldID)).
			From(t).
			Where(sql.And(
				sql.EQ(t.C(enterpriseaccountfilterstaging.FieldRequestID), requestID),
				sql.ColumnsEQ(t.C(enterpriseaccountfilterstaging.FieldAccountID), s.C(field)),
			))
		s.Where(sql.Exists(subquery))
	}
}

func AccountFieldNotInStaging(field string, requestID string) func(*sql.Selector) {
	return func(s *sql.Selector) {
		if requestID == "" {
			return
		}

		t := sql.Table(enterpriseaccountfilterstaging.Table)
		subquery := sql.Select(t.C(enterpriseaccountfilterstaging.FieldID)).
			From(t).
			Where(sql.And(
				sql.EQ(t.C(enterpriseaccountfilterstaging.FieldRequestID), requestID),
				sql.ColumnsEQ(t.C(enterpriseaccountfilterstaging.FieldAccountID), s.C(field)),
			))
		s.Where(sql.NotExists(subquery))
	}
}

func dedupeUUIDs(values []uuid.UUID) []uuid.UUID {
	set := make(map[uuid.UUID]struct{}, len(values))
	result := make([]uuid.UUID, 0, len(values))
	for _, value := range values {
		if _, exists := set[value]; exists {
			continue
		}
		set[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

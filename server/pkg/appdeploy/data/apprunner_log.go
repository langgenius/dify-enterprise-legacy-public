package data

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apprunnerlog"
	entoperation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/predicate"
)

type appRunnerLogRepo struct {
	enterpriseClient *ent.Client
}

func NewAppRunnerLogRepo(enterpriseClient basedata.EnterpriseClient) biz.AppRunnerLogRepo {
	return &appRunnerLogRepo{enterpriseClient: (*ent.Client)(enterpriseClient)}
}

func (r *appRunnerLogRepo) ListKeyset(
	ctx context.Context,
	query biz.AppRunnerLogPageQuery,
) ([]*biz.AppRunnerLogEntry, error) {
	if query.Limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	q := r.baseQuery(query.Selector)
	if query.Direction == biz.AppRunnerLogOldestFirst {
		if cursor := query.Cursor; cursor != nil {
			q.Where(appRunnerLogAfter(*cursor))
		}
		q.Order(ent.Asc(apprunnerlog.FieldTimestamp), ent.Asc(apprunnerlog.FieldID))
	} else {
		if cursor := query.Cursor; cursor != nil {
			q.Where(appRunnerLogBefore(*cursor))
		}
		q.Order(ent.Desc(apprunnerlog.FieldTimestamp), ent.Desc(apprunnerlog.FieldID))
	}
	rows, err := q.Limit(query.Limit).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("app runner log list keyset: %w", err)
	}
	return toAppRunnerLogEntries(rows)
}

func (r *appRunnerLogRepo) Count(ctx context.Context, sel biz.AppRunnerLogSelector) (int64, error) {
	total, err := r.baseQuery(sel).Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("app runner log count: %w", err)
	}
	return int64(total), nil
}

func (r *appRunnerLogRepo) CountByEnvironment(
	ctx context.Context,
	sel biz.AppRunnerLogSelector,
) (map[string]int64, error) {
	var buckets []struct {
		EnvironmentID string `json:"environment_id"`
		Count         int    `json:"count"`
	}
	err := r.baseQuery(sel).
		GroupBy(apprunnerlog.FieldEnvironmentID).
		Aggregate(ent.Count()).
		Scan(ctx, &buckets)
	if err != nil {
		return nil, fmt.Errorf("app runner log count by environment: %w", err)
	}
	out := make(map[string]int64, len(buckets))
	for _, bucket := range buckets {
		out[bucket.EnvironmentID] = int64(bucket.Count)
	}
	return out, nil
}

func (r *appRunnerLogRepo) CountByDeployment(
	ctx context.Context,
	sel biz.AppRunnerLogSelector,
) (map[string]int64, error) {
	var buckets []struct {
		DeploymentID string `json:"deployment_id"`
		Count        int    `json:"count"`
	}
	err := r.baseQuery(sel).
		GroupBy(apprunnerlog.FieldDeploymentID).
		Aggregate(ent.Count()).
		Scan(ctx, &buckets)
	if err != nil {
		return nil, fmt.Errorf("app runner log count by deployment: %w", err)
	}
	out := make(map[string]int64, len(buckets))
	for _, bucket := range buckets {
		out[bucket.DeploymentID] = int64(bucket.Count)
	}
	return out, nil
}

func (r *appRunnerLogRepo) CountByAppEnvironment(
	ctx context.Context,
	sel biz.AppRunnerLogSelector,
) (map[uuid.UUID]map[string]int64, error) {
	var buckets []struct {
		AppID         uuid.UUID `json:"app_id"`
		EnvironmentID string    `json:"environment_id"`
		Count         int       `json:"count"`
	}
	err := r.baseQuery(sel).
		GroupBy(apprunnerlog.FieldAppID, apprunnerlog.FieldEnvironmentID).
		Aggregate(ent.Count()).
		Scan(ctx, &buckets)
	if err != nil {
		return nil, fmt.Errorf("app runner log count by app environment: %w", err)
	}
	out := make(map[uuid.UUID]map[string]int64)
	for _, bucket := range buckets {
		if out[bucket.AppID] == nil {
			out[bucket.AppID] = map[string]int64{}
		}
		out[bucket.AppID][bucket.EnvironmentID] = int64(bucket.Count)
	}
	return out, nil
}

func (r *appRunnerLogRepo) LatestByEnvironment(
	ctx context.Context,
	sel biz.AppRunnerLogSelector,
) (map[string]time.Time, error) {
	var buckets []struct {
		EnvironmentID string        `json:"environment_id"`
		Latest        aggregateTime `json:"latest"`
	}
	err := r.baseQuery(sel).
		GroupBy(apprunnerlog.FieldEnvironmentID).
		Aggregate(func(s *sql.Selector) string {
			return sql.As(sql.Max(s.C(apprunnerlog.FieldTimestamp)), "latest")
		}).
		Scan(ctx, &buckets)
	if err != nil {
		return nil, fmt.Errorf("app runner log latest by environment: %w", err)
	}
	out := make(map[string]time.Time, len(buckets))
	for _, bucket := range buckets {
		out[bucket.EnvironmentID] = bucket.Latest.UTC()
	}
	return out, nil
}

// aggregateTime scans MAX(timestamp). Postgres and MySQL keep the column type
// and hand back a time.Time; SQLite drops it and hands back the stored text.
type aggregateTime struct{ time.Time }

var sqliteTimeLayouts = []string{
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02T15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
}

func (t *aggregateTime) Scan(src any) error {
	var text string
	switch v := src.(type) {
	case time.Time:
		t.Time = v
		return nil
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		return fmt.Errorf("scan aggregate time: unsupported type %T", src)
	}
	for _, layout := range sqliteTimeLayouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			t.Time = parsed
			return nil
		}
	}
	return fmt.Errorf("scan aggregate time: unrecognized value %q", text)
}

func (r *appRunnerLogRepo) baseQuery(sel biz.AppRunnerLogSelector) *ent.AppRunnerLogQuery {
	q := r.enterpriseClient.AppRunnerLog.Query().
		Where(
			apprunnerlog.TimestampGTE(sel.Since.UTC()),
			apprunnerlog.TimestampLT(sel.Until.UTC()),
		)
	if len(sel.WorkspaceIDIn) > 0 {
		q.Where(apprunnerlog.TenantIDIn(sel.WorkspaceIDIn...))
	}
	if len(sel.EnvironmentIDIn) > 0 {
		q.Where(apprunnerlog.EnvironmentIDIn(sel.EnvironmentIDIn...))
	}
	if len(sel.DeploymentIDIn) > 0 {
		q.Where(apprunnerlog.DeploymentIDIn(sel.DeploymentIDIn...))
	}
	if len(sel.AppIDIn) > 0 {
		q.Where(apprunnerlog.AppIDIn(sel.AppIDIn...))
	}
	if name := strings.TrimSpace(sel.AppNameContains); name != "" {
		q.Where(appRunnerLogAppNameContainsFold(name))
	}
	if len(sel.StatusIn) > 0 {
		q.Where(apprunnerlog.WorkflowStatusIn(appRunnerLogWorkflowStatuses(sel.StatusIn)...))
	}
	if len(sel.SourceIn) > 0 {
		q.Where(appRunnerLogSourceIn(sel.SourceIn))
	}
	if sel.CreatedByEquals != "" {
		q.Where(apprunnerlog.CreatedBy(sel.CreatedByEquals))
	}
	return q
}

func appRunnerLogAppNameContainsFold(name string) predicate.AppRunnerLog {
	return predicate.AppRunnerLog(func(selector *sql.Selector) {
		operations := sql.Table(entoperation.Table)
		newer := sql.Table(entoperation.Table).As("newer")
		selector.Where(sql.Exists(
			sql.Select(operations.C(entoperation.FieldID)).
				From(operations).
				Where(sql.And(
					sql.ColumnsEQ(operations.C(entoperation.FieldAppID), selector.C(apprunnerlog.FieldAppID)),
					sql.ContainsFold(operations.C(entoperation.FieldAppName), name),
					sql.NotExists(
						sql.Select(newer.C(entoperation.FieldID)).
							From(newer).
							Where(sql.And(
								sql.ColumnsEQ(newer.C(entoperation.FieldAppID), operations.C(entoperation.FieldAppID)),
								sql.Or(
									sql.ColumnsGT(newer.C(entoperation.FieldRequestedAt), operations.C(entoperation.FieldRequestedAt)),
									sql.And(
										sql.ColumnsEQ(newer.C(entoperation.FieldRequestedAt), operations.C(entoperation.FieldRequestedAt)),
										sql.ColumnsGT(newer.C(entoperation.FieldID), operations.C(entoperation.FieldID)),
									),
								),
							)),
					),
				)),
		))
	})
}

// appRunnerLogBefore and appRunnerLogAfter compare the (timestamp, id) pair as
// a whole, spelled out because ent has no row-value comparison.
func appRunnerLogBefore(cursor biz.AppRunnerLogCursor) predicate.AppRunnerLog {
	return apprunnerlog.Or(
		apprunnerlog.TimestampLT(cursor.Timestamp.UTC()),
		apprunnerlog.And(
			apprunnerlog.TimestampEQ(cursor.Timestamp.UTC()),
			apprunnerlog.IDLT(cursor.ID),
		),
	)
}

func appRunnerLogAfter(cursor biz.AppRunnerLogCursor) predicate.AppRunnerLog {
	return apprunnerlog.Or(
		apprunnerlog.TimestampGT(cursor.Timestamp.UTC()),
		apprunnerlog.And(
			apprunnerlog.TimestampEQ(cursor.Timestamp.UTC()),
			apprunnerlog.IDGT(cursor.ID),
		),
	)
}

// foldedColumnStatuses names the column values a status answers to beyond its
// own. The app runner writes one word graphon does not: a run whose worker died
// before reporting anything is abandoned, which is not the same as failed but
// is not worth a sixth word in the console either, so it reads as failed and
// says the difference in its message.
//
// Reading and filtering both derive from this one table, or a run would show as
// failed in the list and go missing from a filter on failed.
var foldedColumnStatuses = map[biz.AppRunnerLogStatus][]string{
	biz.AppRunnerLogStatusFailed: {appdeploy.WorkflowStatusAbandoned},
}

func appRunnerLogWorkflowStatuses(statuses []biz.AppRunnerLogStatus) []string {
	out := make([]string, 0, len(statuses))
	for _, status := range statuses {
		out = append(out, string(status))
		out = append(out, foldedColumnStatuses[status]...)
	}
	return out
}

// appRunnerLogStatusOf reads the status column into the domain
// vocabulary. Both stores write graphon's own value there, so the two agree
// spelling for spelling; a value the console has no name for reads as no status
// rather than as itself.
func appRunnerLogStatusOf(workflowStatus string) biz.AppRunnerLogStatus {
	for status, folded := range foldedColumnStatuses {
		if slices.Contains(folded, workflowStatus) {
			return status
		}
	}
	status := biz.AppRunnerLogStatus(workflowStatus)
	if !status.Valid() {
		return ""
	}
	return status
}

var invokeFromBySource = map[biz.AppRunnerLogSource]string{
	biz.AppRunnerLogSourceWebApp:     string(runtimeidentity.InvokeFromWebApp),
	biz.AppRunnerLogSourceServiceAPI: string(runtimeidentity.InvokeFromServiceAPI),
	biz.AppRunnerLogSourceTrigger:    "trigger",
	biz.AppRunnerLogSourceExplore:    "explore",
	biz.AppRunnerLogSourceDebugger:   string(runtimeidentity.InvokeFromDebugger),
	biz.AppRunnerLogSourceValidation: "validation",
	biz.AppRunnerLogSourceOpenAPI:    "openapi",
}

func appRunnerLogSourceOf(invokeFrom string) (biz.AppRunnerLogSource, error) {
	for source, value := range invokeFromBySource {
		if value == invokeFrom {
			return source, nil
		}
	}
	return "", fmt.Errorf("unknown app runner log source %q", invokeFrom)
}

func appRunnerLogSourceIn(sources []biz.AppRunnerLogSource) predicate.AppRunnerLog {
	alternatives := make([]predicate.AppRunnerLog, 0, len(sources))
	for _, source := range sources {
		if invokeFrom, ok := invokeFromBySource[source]; ok {
			alternatives = append(alternatives, apprunnerlog.InvokeFromEQ(invokeFrom))
		}
	}
	if len(alternatives) == 0 {
		return predicate.AppRunnerLog(func(s *sql.Selector) { s.Where(sql.False()) })
	}
	return apprunnerlog.Or(alternatives...)
}

func toAppRunnerLogEntries(rows []*ent.AppRunnerLog) ([]*biz.AppRunnerLogEntry, error) {
	out := make([]*biz.AppRunnerLogEntry, len(rows))
	for i, row := range rows {
		entry, err := toAppRunnerLogEntry(row)
		if err != nil {
			return nil, err
		}
		out[i] = entry
	}
	return out, nil
}

func toAppRunnerLogEntry(r *ent.AppRunnerLog) (*biz.AppRunnerLogEntry, error) {
	out := &biz.AppRunnerLogEntry{
		ID:                      r.ID,
		Timestamp:               r.Timestamp,
		TraceID:                 r.TraceID,
		WorkflowStatus:          appRunnerLogStatusOf(r.WorkflowStatus),
		WorkflowDurationSeconds: r.WorkflowDurationSeconds,
		WorkflowTotalTokens:     r.WorkflowTotalTokens,
		AppID:                   r.AppID,
		TenantID:                r.TenantID,
		EnvironmentID:           r.EnvironmentID,
		DeploymentID:            r.DeploymentID,
		RevisionID:              r.RevisionID,
		CreatedBy:               r.CreatedBy,
		CreatedByRole:           biz.AppRunnerLogCreatedByRole(r.CreatedByRole),
		WorkflowError:           r.WorkflowError,
		CreatedAt:               r.CreatedAt,
	}
	if r.InvokeFrom == nil {
		return nil, fmt.Errorf("app runner log %s has no invoke_from", r.ID)
	}
	source, err := appRunnerLogSourceOf(*r.InvokeFrom)
	if err != nil {
		return nil, fmt.Errorf("app runner log %s: %w", r.ID, err)
	}
	out.Source = source
	return out, nil
}

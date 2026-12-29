package data

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	difymessage "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/message"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	difyworkflow "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflow"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflowapplog"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/workflowrun"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

const (
	builtInTriggeredFromAppRun   = "app-run"
	builtInTriggeredFromDebugger = "debugging"
)

var builtInRunTypes = []string{workflow.TypeWorkflow, workflow.TypeChat}

var builtInTriggeredFromTriggers = []string{"webhook", "schedule", "plugin"}

var workflowAppLogSource = map[string]biz.AppRunnerLogSource{
	"service-api":   biz.AppRunnerLogSourceServiceAPI,
	"web-app":       biz.AppRunnerLogSourceWebApp,
	"installed-app": biz.AppRunnerLogSourceExplore,
	"openapi":       biz.AppRunnerLogSourceOpenAPI,
}

var workflowAppLogCreatedFromValues = []string{"installed-app", "openapi", "service-api", "web-app"}

type builtInAppRunnerLogRepo struct {
	client *difyent.Client
}

func NewBuiltInAppRunnerLogRepo(client basedata.DifyClient) biz.BuiltInAppRunnerLogRepo {
	return &builtInAppRunnerLogRepo{client: (*difyent.Client)(client)}
}

func (r *builtInAppRunnerLogRepo) ListKeyset(
	ctx context.Context,
	query biz.AppRunnerLogPageQuery,
) ([]*biz.AppRunnerLogEntry, error) {
	if query.Limit <= 0 {
		return nil, biz.ErrInvalidArgument
	}
	workflowQuery := r.workflowQuery(query.Selector)
	messageQuery := r.messageQuery(query.Selector)
	if query.Direction == biz.AppRunnerLogOldestFirst {
		if cursor := query.Cursor; cursor != nil {
			workflowQuery.Where(builtInRunAfter(*cursor))
			messageQuery.Where(builtInMessageAfter(*cursor))
		}
		workflowQuery.Order(difyent.Asc(workflowrun.FieldCreatedAt), difyent.Asc(workflowrun.FieldID))
		messageQuery.Order(difyent.Asc(difymessage.FieldCreatedAt), difyent.Asc(difymessage.FieldID))
	} else {
		if cursor := query.Cursor; cursor != nil {
			workflowQuery.Where(builtInRunBefore(*cursor))
			messageQuery.Where(builtInMessageBefore(*cursor))
		}
		workflowQuery.Order(difyent.Desc(workflowrun.FieldCreatedAt), difyent.Desc(workflowrun.FieldID))
		messageQuery.Order(difyent.Desc(difymessage.FieldCreatedAt), difyent.Desc(difymessage.FieldID))
	}

	var workflowRows []*difyent.WorkflowRun
	var messageRows []*difyent.Message
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		workflowRows, err = workflowQuery.Limit(query.Limit).All(groupCtx)
		if err != nil {
			return fmt.Errorf("built-in app runner log list workflow runs: %w", err)
		}
		return nil
	})
	group.Go(func() (err error) {
		messageRows, err = messageQuery.Limit(query.Limit).All(groupCtx)
		if err != nil {
			return fmt.Errorf("built-in app runner log list messages: %w", err)
		}
		return nil
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}

	workflowEntries, err := r.toWorkflowEntries(ctx, workflowRows)
	if err != nil {
		return nil, err
	}
	messageEntries, err := r.toMessageEntries(ctx, messageRows)
	if err != nil {
		return nil, err
	}
	entries := slices.Concat(workflowEntries, messageEntries)
	sortBuiltInAppRunnerLogRows(entries, query.Direction)
	if len(entries) > query.Limit {
		entries = entries[:query.Limit]
	}
	return entries, nil
}

func sortBuiltInAppRunnerLogRows(
	rows []*biz.AppRunnerLogEntry,
	direction biz.AppRunnerLogPageDirection,
) {
	slices.SortFunc(rows, func(a, b *biz.AppRunnerLogEntry) int {
		order := a.Timestamp.Compare(b.Timestamp)
		if order == 0 {
			order = bytes.Compare(a.ID[:], b.ID[:])
		}
		if direction == biz.AppRunnerLogOldestFirst {
			return order
		}
		return -order
	})
}

func (r *builtInAppRunnerLogRepo) Count(
	ctx context.Context,
	sel biz.AppRunnerLogSelector,
) (int64, error) {
	var workflowTotal int
	var messageTotal int
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		workflowTotal, err = r.workflowQuery(sel).Count(groupCtx)
		if err != nil {
			return fmt.Errorf("built-in app runner log count workflow runs: %w", err)
		}
		return nil
	})
	group.Go(func() (err error) {
		messageTotal, err = r.messageQuery(sel).Count(groupCtx)
		if err != nil {
			return fmt.Errorf("built-in app runner log count messages: %w", err)
		}
		return nil
	})
	if err := group.Wait(); err != nil {
		return 0, err
	}
	return int64(workflowTotal) + int64(messageTotal), nil
}

// Versions is keyed by the workflow the run served, which is the key
// AppRunnerLogEntry.VersionKey hands back for a run with no deployment
// revision. A workflow whose row is gone is absent rather than zeroed.
func (r *builtInAppRunnerLogRepo) Versions(
	ctx context.Context,
	rows []*biz.AppRunnerLogEntry,
) (map[string]biz.AppRunnerLogVersion, error) {
	versions := map[string]biz.AppRunnerLogVersion{}
	parsed := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		id, err := uuid.Parse(row.WorkflowID)
		if err != nil {
			continue
		}
		parsed = append(parsed, id)
	}
	workflowIDs := uniqueUUIDs(parsed)
	if len(workflowIDs) == 0 {
		return versions, nil
	}
	found, err := r.client.Workflow.Query().
		Where(difyworkflow.IDIn(workflowIDs...)).
		Select(difyworkflow.FieldID, difyworkflow.FieldMarkedName, difyworkflow.FieldVersionNumber).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("built-in app runner log versions: %w", err)
	}
	for _, row := range found {
		versions[row.ID.String()] = biz.AppRunnerLogVersion{
			ID:            row.ID,
			MarkedName:    row.MarkedName,
			VersionNumber: row.VersionNumber,
		}
	}
	return versions, nil
}

// workflowQuery has no answer for EnvironmentIDIn or DeploymentIDIn: built-in
// records carry neither, so selectors naming either do not route to this store.
func (r *builtInAppRunnerLogRepo) workflowQuery(
	sel biz.AppRunnerLogSelector,
) *difyent.WorkflowRunQuery {
	q := r.client.WorkflowRun.Query().
		Where(
			workflowrun.TypeIn(builtInRunTypes...),
			workflowrun.CreatedAtGTE(sel.Since.UTC()),
			workflowrun.CreatedAtLT(sel.Until.UTC()),
		)
	if len(sel.SourceIn) > 0 {
		q.Where(builtInWorkflowSourceIn(sel, sel.SourceIn))
	} else {
		q.Where(builtInWorkflowHasSupportedSource(sel))
	}
	if len(sel.WorkspaceIDIn) > 0 {
		q.Where(workflowrun.TenantIDIn(parseBuiltInIDs(sel.WorkspaceIDIn)...))
	}
	if len(sel.AppIDIn) > 0 {
		q.Where(workflowrun.AppIDIn(sel.AppIDIn...))
	}
	if name := strings.TrimSpace(sel.AppNameContains); name != "" {
		q.Where(builtInWorkflowAppNameContainsFold(name))
	}
	if len(sel.StatusIn) > 0 {
		q.Where(workflowrun.StatusIn(appRunnerLogWorkflowStatuses(sel.StatusIn)...))
	}
	if sel.CreatedByEquals != "" {
		q.Where(workflowrun.CreatedByIn(parseBuiltInIDs([]string{sel.CreatedByEquals})...))
	}
	return q
}

func builtInWorkflowAppNameContainsFold(name string) predicate.WorkflowRun {
	return predicate.WorkflowRun(func(selector *sql.Selector) {
		whereBuiltInAppNameContainsFold(selector, workflowrun.FieldAppID, name)
	})
}

func whereBuiltInAppNameContainsFold(selector *sql.Selector, appIDField, name string) {
	apps := sql.Table(difyapp.Table)
	selector.Where(sql.Exists(
		sql.Select(apps.C(difyapp.FieldID)).
			From(apps).
			Where(sql.And(
				sql.ColumnsEQ(apps.C(difyapp.FieldID), selector.C(appIDField)),
				sql.ContainsFold(apps.C(difyapp.FieldName), name),
			)),
	))
}

func builtInWorkflowSourceIn(sel biz.AppRunnerLogSelector, sources []biz.AppRunnerLogSource) predicate.WorkflowRun {
	alternatives := make([]predicate.WorkflowRun, 0, len(sources)+2)
	createdFroms := make([]string, 0, len(sources))
	for _, source := range sources {
		switch source {
		case biz.AppRunnerLogSourceDebugger:
			alternatives = append(alternatives, workflowrun.TriggeredFromEQ(builtInTriggeredFromDebugger))
		case biz.AppRunnerLogSourceTrigger:
			alternatives = append(alternatives, workflowrun.TriggeredFromIn(builtInTriggeredFromTriggers...))
		default:
			for createdFrom, mapped := range workflowAppLogSource {
				if mapped == source {
					createdFroms = append(createdFroms, createdFrom)
				}
			}
		}
	}
	if len(createdFroms) > 0 {
		alternatives = append(alternatives, builtInWorkflowHasAppLog(createdFroms...))
	}
	alternatives = append(alternatives, builtInWorkflowHasLinkedMessage(sel, builtInMessageSourceIn(sources)))
	return workflowrun.Or(alternatives...)
}

func builtInWorkflowHasSupportedSource(sel biz.AppRunnerLogSelector) predicate.WorkflowRun {
	return workflowrun.Or(
		workflowrun.TriggeredFromEQ(builtInTriggeredFromDebugger),
		workflowrun.TriggeredFromIn(builtInTriggeredFromTriggers...),
		builtInWorkflowHasAppLog(workflowAppLogCreatedFromValues...),
		builtInWorkflowHasLinkedMessage(sel, difymessage.InvokeFromIn(supportedInvokeFromValues()...)),
	)
}

func builtInWorkflowHasAppLog(createdFrom ...string) predicate.WorkflowRun {
	return predicate.WorkflowRun(func(s *sql.Selector) {
		logs := sql.Table(workflowapplog.Table)
		matching := sql.Select(logs.C(workflowapplog.FieldID)).
			From(logs).
			Where(sql.ColumnsEQ(logs.C(workflowapplog.FieldWorkflowRunID), s.C(workflowrun.FieldID)))
		workflowapplog.CreatedFromIn(createdFrom...)(matching)
		s.Where(sql.Exists(matching))
	})
}

// A chatflow run has no workflow_app_logs row; the message that carries the
// run names its source instead. Dify indexes messages by app_mode and by
// created_at but not by workflow_run_id, so the lookup is one windowed scan
// whose run ids the outer query probes, rather than an EXISTS per run. The
// message row is written before its run starts, so its window opens earlier.
func builtInWorkflowHasLinkedMessage(sel biz.AppRunnerLogSelector, match predicate.Message) predicate.WorkflowRun {
	return predicate.WorkflowRun(func(s *sql.Selector) {
		messages := sql.Table(difymessage.Table)
		linked := sql.Select(messages.C(difymessage.FieldWorkflowRunID)).
			From(messages).
			Where(sql.And(
				sql.NotNull(messages.C(difymessage.FieldWorkflowRunID)),
				sql.EQ(messages.C(difymessage.FieldAppMode), builtInAdvancedChatAppMode),
				sql.GTE(messages.C(difymessage.FieldCreatedAt), sel.Since.Add(-builtInLinkedMessageLead).UTC()),
				sql.LT(messages.C(difymessage.FieldCreatedAt), sel.Until.UTC()),
			))
		match(linked)
		s.Where(sql.In(s.C(workflowrun.FieldID), linked))
	})
}

func builtInRunBefore(cursor biz.AppRunnerLogCursor) predicate.WorkflowRun {
	return workflowrun.Or(
		workflowrun.CreatedAtLT(cursor.Timestamp.UTC()),
		workflowrun.And(
			workflowrun.CreatedAtEQ(cursor.Timestamp.UTC()),
			workflowrun.IDLT(cursor.ID),
		),
	)
}

func builtInRunAfter(cursor biz.AppRunnerLogCursor) predicate.WorkflowRun {
	return workflowrun.Or(
		workflowrun.CreatedAtGT(cursor.Timestamp.UTC()),
		workflowrun.And(
			workflowrun.CreatedAtEQ(cursor.Timestamp.UTC()),
			workflowrun.IDGT(cursor.ID),
		),
	)
}

// parseBuiltInIDs drops what Dify cannot hold. An all-unparsable filter leaves
// an empty list, which Ent renders as a falsy IN -- the filter matched nothing,
// which is the answer, rather than dropping the filter altogether.
func parseBuiltInIDs(values []string) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(values))
	for _, value := range values {
		id, err := uuid.Parse(value)
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

func (r *builtInAppRunnerLogRepo) toWorkflowEntries(
	ctx context.Context,
	rows []*difyent.WorkflowRun,
) ([]*biz.AppRunnerLogEntry, error) {
	runIDs := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		runIDs[i] = row.ID
	}
	appLogs, err := r.client.WorkflowAppLog.Query().
		Where(workflowapplog.WorkflowRunIDIn(runIDs...)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("built-in app runner log read workflow app logs: %w", err)
	}
	appLogByRun := make(map[uuid.UUID]*difyent.WorkflowAppLog, len(appLogs))
	for _, appLog := range appLogs {
		if _, exists := appLogByRun[appLog.WorkflowRunID]; exists {
			return nil, fmt.Errorf("built-in app runner log workflow run %s has multiple app logs", appLog.WorkflowRunID)
		}
		appLogByRun[appLog.WorkflowRunID] = appLog
	}
	messageByRun, err := r.linkedMessages(ctx, runIDs)
	if err != nil {
		return nil, err
	}
	out := make([]*biz.AppRunnerLogEntry, len(rows))
	for i, row := range rows {
		source, err := builtInWorkflowSource(row, appLogByRun[row.ID], messageByRun[row.ID])
		if err != nil {
			return nil, err
		}
		entry := &biz.AppRunnerLogEntry{
			ID:                      row.ID,
			Timestamp:               row.CreatedAt,
			WorkflowID:              row.WorkflowID.String(),
			WorkflowStatus:          appRunnerLogStatusOf(row.Status),
			WorkflowDurationSeconds: row.ElapsedTime,
			WorkflowTotalTokens:     row.TotalTokens,
			AppID:                   row.AppID,
			TenantID:                row.TenantID.String(),
			CreatedBy:               row.CreatedBy.String(),
			CreatedByRole:           biz.AppRunnerLogCreatedByRole(row.CreatedByRole),
			Source:                  source,
			CreatedAt:               row.CreatedAt,
		}
		if row.Error != nil && *row.Error != "" {
			entry.WorkflowError = *row.Error
		} else if message := messageByRun[row.ID]; message != nil && message.Error != nil && *message.Error != "" {
			entry.WorkflowError = *message.Error
		}
		out[i] = entry
	}
	return out, nil
}

func (r *builtInAppRunnerLogRepo) linkedMessages(
	ctx context.Context,
	runIDs []uuid.UUID,
) (map[uuid.UUID]*difyent.Message, error) {
	messageByRun := make(map[uuid.UUID]*difyent.Message, len(runIDs))
	messages, err := r.client.Message.Query().
		Where(difymessage.WorkflowRunIDIn(runIDs...)).
		Select(difymessage.FieldID, difymessage.FieldWorkflowRunID, difymessage.FieldInvokeFrom, difymessage.FieldError).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("built-in app runner log read linked messages: %w", err)
	}
	for _, message := range messages {
		if message.WorkflowRunID == nil {
			continue
		}
		if _, exists := messageByRun[*message.WorkflowRunID]; exists {
			return nil, fmt.Errorf(
				"built-in app runner log workflow run %s has multiple messages",
				*message.WorkflowRunID,
			)
		}
		messageByRun[*message.WorkflowRunID] = message
	}
	return messageByRun, nil
}

func builtInWorkflowSource(
	row *difyent.WorkflowRun,
	appLog *difyent.WorkflowAppLog,
	message *difyent.Message,
) (biz.AppRunnerLogSource, error) {
	switch row.TriggeredFrom {
	case builtInTriggeredFromAppRun:
		if appLog != nil {
			source, ok := workflowAppLogSource[appLog.CreatedFrom]
			if !ok {
				return "", fmt.Errorf("built-in app runner log workflow run %s has unknown source %q", row.ID, appLog.CreatedFrom)
			}
			return source, nil
		}
		if message == nil {
			return "", fmt.Errorf("built-in app runner log workflow run %s has no app log or message", row.ID)
		}
		source, err := builtInMessageSource(message)
		if err != nil {
			return "", fmt.Errorf("built-in app runner log workflow run %s: %w", row.ID, err)
		}
		return source, nil
	case builtInTriggeredFromDebugger:
		return biz.AppRunnerLogSourceDebugger, nil
	case "webhook", "schedule", "plugin":
		return biz.AppRunnerLogSourceTrigger, nil
	default:
		return "", fmt.Errorf("built-in app runner log workflow run %s has unknown trigger %q", row.ID, row.TriggeredFrom)
	}
}

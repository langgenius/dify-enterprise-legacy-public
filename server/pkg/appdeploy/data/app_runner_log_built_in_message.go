package data

import (
	"context"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	difymessage "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/message"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
)

const (
	builtInAdvancedChatAppMode = "advanced-chat"
	builtInLinkedMessageLead   = time.Hour
	builtInMessageStatusNormal = "normal"
	builtInMessageStatusError  = "error"
	builtInMessageStatusPaused = "paused"
)

var builtInMessageAppModes = []string{"completion", "chat", "agent-chat", "agent"}

func (r *builtInAppRunnerLogRepo) messageQuery(
	sel biz.AppRunnerLogSelector,
) *difyent.MessageQuery {
	q := r.client.Message.Query().
		Where(
			builtInMessageHasApp(),
			difymessage.InvokeFromIn(supportedInvokeFromValues()...),
			difymessage.Or(
				difymessage.AppModeIn(builtInMessageAppModes...),
				difymessage.And(
					difymessage.AppModeEQ(builtInAdvancedChatAppMode),
					difymessage.WorkflowRunIDIsNil(),
				),
			),
			difymessage.CreatedAtGTE(sel.Since.UTC()),
			difymessage.CreatedAtLT(sel.Until.UTC()),
		)
	if len(sel.WorkspaceIDIn) > 0 {
		q.Where(builtInMessageWorkspaceIn(parseBuiltInIDs(sel.WorkspaceIDIn)))
	}
	if len(sel.AppIDIn) > 0 {
		q.Where(difymessage.AppIDIn(sel.AppIDIn...))
	}
	if name := strings.TrimSpace(sel.AppNameContains); name != "" {
		q.Where(builtInMessageAppNameContainsFold(name))
	}
	if len(sel.StatusIn) > 0 {
		q.Where(builtInMessageStatusIn(sel.StatusIn))
	}
	if len(sel.SourceIn) > 0 {
		q.Where(builtInMessageSourceIn(sel.SourceIn))
	}
	if sel.CreatedByEquals != "" {
		q.Where(builtInMessageCreatedBy(sel.CreatedByEquals))
	}
	return q
}

func builtInMessageAppNameContainsFold(name string) predicate.Message {
	return predicate.Message(func(selector *sql.Selector) {
		whereBuiltInAppNameContainsFold(selector, difymessage.FieldAppID, name)
	})
}

func builtInMessageHasApp() predicate.Message {
	return predicate.Message(func(s *sql.Selector) {
		apps := sql.Table(difyapp.Table)
		s.Where(sql.Exists(
			sql.Select(apps.C(difyapp.FieldID)).
				From(apps).
				Where(sql.ColumnsEQ(apps.C(difyapp.FieldID), s.C(difymessage.FieldAppID))),
		))
	})
}

func builtInMessageWorkspaceIn(workspaceIDs []uuid.UUID) predicate.Message {
	if len(workspaceIDs) == 0 {
		return noBuiltInMessages()
	}
	values := make([]any, len(workspaceIDs))
	for i, id := range workspaceIDs {
		values[i] = id
	}
	return predicate.Message(func(s *sql.Selector) {
		apps := sql.Table(difyapp.Table)
		s.Where(sql.Exists(
			sql.Select(apps.C(difyapp.FieldID)).
				From(apps).
				Where(sql.And(
					sql.ColumnsEQ(apps.C(difyapp.FieldID), s.C(difymessage.FieldAppID)),
					sql.In(apps.C(difyapp.FieldTenantID), values...),
				)),
		))
	})
}

func builtInMessageStatusIn(statuses []biz.AppRunnerLogStatus) predicate.Message {
	alternatives := make([]predicate.Message, 0, len(statuses))
	for _, status := range statuses {
		switch status {
		case biz.AppRunnerLogStatusSucceeded:
			alternatives = append(alternatives, difymessage.And(
				difymessage.StatusEQ(builtInMessageStatusNormal),
				builtInMessageHasNoError(),
			))
		case biz.AppRunnerLogStatusFailed:
			alternatives = append(alternatives, difymessage.Or(
				difymessage.StatusEQ(builtInMessageStatusError),
				builtInMessageHasError(),
			))
		case biz.AppRunnerLogStatusPaused:
			alternatives = append(alternatives, difymessage.And(
				difymessage.StatusEQ(builtInMessageStatusPaused),
				builtInMessageHasNoError(),
			))
		}
	}
	if len(alternatives) == 0 {
		return noBuiltInMessages()
	}
	return difymessage.Or(alternatives...)
}

func builtInMessageHasError() predicate.Message {
	return difymessage.And(difymessage.ErrorNotNil(), difymessage.ErrorNEQ(""))
}

func builtInMessageHasNoError() predicate.Message {
	return difymessage.Or(difymessage.ErrorIsNil(), difymessage.ErrorEQ(""))
}

func builtInMessageSourceIn(sources []biz.AppRunnerLogSource) predicate.Message {
	alternatives := make([]predicate.Message, 0, len(sources))
	for _, source := range sources {
		if invokeFrom, ok := invokeFromBySource[source]; ok {
			alternatives = append(alternatives, difymessage.InvokeFromEQ(invokeFrom))
		}
	}
	if len(alternatives) == 0 {
		return noBuiltInMessages()
	}
	return difymessage.Or(alternatives...)
}

func supportedInvokeFromValues() []string {
	return []string{"service-api", "web-app", "trigger", "explore", "debugger", "validation", "openapi"}
}

func builtInMessageCreatedBy(rawID string) predicate.Message {
	id, err := uuid.Parse(rawID)
	if err != nil {
		return noBuiltInMessages()
	}
	return difymessage.Or(difymessage.FromAccountIDEQ(id), difymessage.FromEndUserIDEQ(id))
}

func noBuiltInMessages() predicate.Message {
	return predicate.Message(func(s *sql.Selector) { s.Where(sql.False()) })
}

func builtInMessageBefore(cursor biz.AppRunnerLogCursor) predicate.Message {
	return difymessage.Or(
		difymessage.CreatedAtLT(cursor.Timestamp.UTC()),
		difymessage.And(
			difymessage.CreatedAtEQ(cursor.Timestamp.UTC()),
			difymessage.IDLT(cursor.ID),
		),
	)
}

func builtInMessageAfter(cursor biz.AppRunnerLogCursor) predicate.Message {
	return difymessage.Or(
		difymessage.CreatedAtGT(cursor.Timestamp.UTC()),
		difymessage.And(
			difymessage.CreatedAtEQ(cursor.Timestamp.UTC()),
			difymessage.IDGT(cursor.ID),
		),
	)
}

func (r *builtInAppRunnerLogRepo) toMessageEntries(
	ctx context.Context,
	rows []*difyent.Message,
) ([]*biz.AppRunnerLogEntry, error) {
	appIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		appIDs = append(appIDs, row.AppID)
	}
	appIDs = uniqueUUIDs(appIDs)
	tenantByApp := make(map[uuid.UUID]uuid.UUID, len(appIDs))
	if len(appIDs) > 0 {
		apps, err := r.client.DifyApp.Query().
			Where(difyapp.IDIn(appIDs...)).
			Select(difyapp.FieldID, difyapp.FieldTenantID).
			All(ctx)
		if err != nil {
			return nil, fmt.Errorf("built-in app runner log read message apps: %w", err)
		}
		for _, app := range apps {
			tenantByApp[app.ID] = app.TenantID
		}
	}

	out := make([]*biz.AppRunnerLogEntry, len(rows))
	for i, row := range rows {
		createdBy, createdByRole := builtInMessageOperator(row)
		source, err := builtInMessageSource(row)
		if err != nil {
			return nil, fmt.Errorf("built-in app runner log message %s: %w", row.ID, err)
		}
		entry := &biz.AppRunnerLogEntry{
			ID:                      row.ID,
			Timestamp:               row.CreatedAt,
			WorkflowStatus:          builtInMessageStatusOf(row.Status, row.Error),
			WorkflowDurationSeconds: row.ProviderResponseLatency,
			WorkflowTotalTokens:     int64(row.MessageTokens) + int64(row.AnswerTokens),
			AppID:                   row.AppID,
			CreatedBy:               createdBy,
			CreatedByRole:           createdByRole,
			Source:                  source,
			CreatedAt:               row.CreatedAt,
		}
		tenantID, ok := tenantByApp[row.AppID]
		if !ok {
			return nil, fmt.Errorf("built-in app runner log message app %s not found", row.AppID)
		}
		entry.TenantID = tenantID.String()
		if row.Error != nil && *row.Error != "" {
			entry.WorkflowError = *row.Error
		}
		out[i] = entry
	}
	return out, nil
}

func builtInMessageSource(message *difyent.Message) (biz.AppRunnerLogSource, error) {
	invokeFrom := ""
	if message.InvokeFrom != nil {
		invokeFrom = *message.InvokeFrom
	}
	return appRunnerLogSourceOf(invokeFrom)
}

func builtInMessageStatusOf(status string, messageError *string) biz.AppRunnerLogStatus {
	if messageError != nil && *messageError != "" {
		return biz.AppRunnerLogStatusFailed
	}
	switch status {
	case builtInMessageStatusNormal:
		return biz.AppRunnerLogStatusSucceeded
	case builtInMessageStatusError:
		return biz.AppRunnerLogStatusFailed
	case builtInMessageStatusPaused:
		return biz.AppRunnerLogStatusPaused
	default:
		return ""
	}
}

func builtInMessageOperator(row *difyent.Message) (string, biz.AppRunnerLogCreatedByRole) {
	if row.FromAccountID != nil {
		return row.FromAccountID.String(), biz.AppRunnerLogCreatedByRoleAccount
	}
	if row.FromEndUserID != nil {
		return row.FromEndUserID.String(), biz.AppRunnerLogCreatedByRoleEndUser
	}
	return "", ""
}

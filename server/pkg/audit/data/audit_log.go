package data

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/auditlog"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type auditLogRepo struct {
	data    *Data
	emitter AuditOtelEmitter
}

func NewAuditLogRepo(data *Data, emitter AuditOtelEmitter) biz.AuditLogRepo {
	return &auditLogRepo{
		data:    data,
		emitter: emitter,
	}
}

// Count implements biz.AuditLogRepo.
func (a *auditLogRepo) Count(ctx context.Context, selector *biz.AuditLogSelector) (int, error) {
	filters := selectorToAuditLogFilter(selector)
	count, err := a.data.client.AuditLog.Query().Where(filters...).Count(ctx)
	if err != nil {
		return 0, err
	}

	return count, nil
}

// Create implements biz.AuditLogRepo.
func (a *auditLogRepo) Create(ctx context.Context, log *biz.AuditLog) (*biz.AuditLog, error) {
	stmt := a.data.client.AuditLog.Create().
		SetOperatorID(log.OperatorID).
		SetOperatorType(int32(log.OperatorType)).
		SetOperatorName(log.OperatorName).
		SetResourceType(int32(log.ResourceType)).
		SetResourceID(log.ResourceID).
		SetResourceName(log.ResourceName).
		SetParentResourceID(log.ParentResourceID).
		SetParentResourceName(log.ParentResourceName).
		SetWorkspaceID(log.WorkspaceID).
		SetWorkspaceName(log.WorkspaceName).
		SetOperationType(int32(log.OperationType)).
		SetExtras(log.Extras).
		SetIPAddress(log.IPAddress).
		SetOperatedAt(log.OperatedAt.UTC())

	createdLog, err := stmt.Save(ctx)
	if err != nil {
		return nil, err
	}
	res := ConvertAuditLogToBiz(createdLog)
	if a.emitter != nil {
		a.emitter.Emit(ctx, res)
	}
	return res, nil
}

// Delete implements biz.AuditLogRepo.
func (a *auditLogRepo) Delete(ctx context.Context, selector *biz.AuditLogSelector) (int, error) {
	filters := selectorToAuditLogFilter(selector)

	deletedCount, err := a.data.client.AuditLog.Delete().Where(filters...).Exec(ctx)
	if err != nil {
		return 0, err
	}

	return deletedCount, nil
}

// Exists implements biz.AuditLogRepo.
func (a *auditLogRepo) Exists(ctx context.Context, selector *biz.AuditLogSelector) (bool, error) {
	filters := selectorToAuditLogFilter(selector)
	exists, err := a.data.client.AuditLog.Query().Where(filters...).Exist(ctx)
	if err != nil {
		return false, err
	}

	return exists, nil
}

// Get implements biz.AuditLogRepo.
func (a *auditLogRepo) Get(ctx context.Context, selector *biz.AuditLogSelector) (*biz.AuditLog, error) {
	filters := selectorToAuditLogFilter(selector)
	log, err := a.data.client.AuditLog.Query().Where(filters...).Order(ent.Asc(auditlog.FieldOperatedAt)).First(ctx)
	if err != nil {
		return nil, err
	}
	return ConvertAuditLogToBiz(log), nil
}

// List implements biz.AuditLogRepo.
func (a *auditLogRepo) List(ctx context.Context, selector *biz.AuditLogSelector, offset int, limit int) ([]*biz.AuditLog, error) {
	filters := selectorToAuditLogFilter(selector)
	stmt := a.data.client.AuditLog.Query().Where(filters...).Offset(offset)
	if limit > 0 {
		stmt = stmt.Limit(limit)
	}
	logs, err := stmt.Order(ent.Desc(auditlog.FieldOperatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}

	ret := make([]*biz.AuditLog, 0, len(logs))
	for _, log := range logs {
		ret = append(ret, ConvertAuditLogToBiz(log))
	}
	return ret, nil
}

// ListByCursor implements cursor-based pagination (OperatedAt DESC, ID DESC).
func (a *auditLogRepo) ListByCursor(ctx context.Context, selector *biz.AuditLogSelector, cursor *pagination.Cursor, limit int) ([]*biz.AuditLog, error) {
	filters := selectorToAuditLogFilter(selector)
	if cursor != nil {
		cursorID, err := uuid.Parse(cursor.ID)
		if err != nil {
			return nil, biz.ErrorInvalidArgument.WithCause(err)
		}
		filters = append(filters, auditlog.Or(
			auditlog.OperatedAtLT(cursor.Time),
			auditlog.And(
				auditlog.OperatedAtEQ(cursor.Time),
				auditlog.IDLT(cursorID),
			),
		))
	}

	stmt := a.data.client.AuditLog.Query().Where(filters...)
	if limit > 0 {
		stmt = stmt.Limit(limit)
	}
	logs, err := stmt.Order(ent.Desc(auditlog.FieldOperatedAt), ent.Desc(auditlog.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}

	ret := make([]*biz.AuditLog, 0, len(logs))
	for _, log := range logs {
		ret = append(ret, ConvertAuditLogToBiz(log))
	}
	return ret, nil
}

// ListByCursorPrev implements cursor-based pagination toward newer records.
func (a *auditLogRepo) ListByCursorPrev(ctx context.Context, selector *biz.AuditLogSelector, cursor *pagination.Cursor, limit int) ([]*biz.AuditLog, error) {
	filters := selectorToAuditLogFilter(selector)
	if cursor != nil {
		cursorID, err := uuid.Parse(cursor.ID)
		if err != nil {
			return nil, biz.ErrorInvalidArgument.WithCause(err)
		}
		filters = append(filters, auditlog.Or(
			auditlog.OperatedAtGT(cursor.Time),
			auditlog.And(
				auditlog.OperatedAtEQ(cursor.Time),
				auditlog.IDGT(cursorID),
			),
		))
	}

	stmt := a.data.client.AuditLog.Query().Where(filters...)
	if limit > 0 {
		stmt = stmt.Limit(limit)
	}
	logs, err := stmt.Order(ent.Desc(auditlog.FieldOperatedAt), ent.Desc(auditlog.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}

	ret := make([]*biz.AuditLog, 0, len(logs))
	for _, log := range logs {
		ret = append(ret, ConvertAuditLogToBiz(log))
	}
	return ret, nil
}

// HasNewerThan checks if there are logs newer than the cursor (OperatedAt DESC, ID DESC).
func (a *auditLogRepo) HasNewerThan(ctx context.Context, selector *biz.AuditLogSelector, cursor pagination.Cursor) (bool, error) {
	filters := selectorToAuditLogFilter(selector)
	cursorID, err := uuid.Parse(cursor.ID)
	if err != nil {
		return false, biz.ErrorInvalidArgument.WithCause(err)
	}
	filters = append(filters, auditlog.Or(
		auditlog.OperatedAtGT(cursor.Time),
		auditlog.And(
			auditlog.OperatedAtEQ(cursor.Time),
			auditlog.IDGT(cursorID),
		),
	))
	return a.data.client.AuditLog.Query().Where(filters...).Exist(ctx)
}

// HasOlderThan checks if there are logs older than the cursor (OperatedAt DESC, ID DESC).
func (a *auditLogRepo) HasOlderThan(ctx context.Context, selector *biz.AuditLogSelector, cursor pagination.Cursor) (bool, error) {
	filters := selectorToAuditLogFilter(selector)
	cursorID, err := uuid.Parse(cursor.ID)
	if err != nil {
		return false, biz.ErrorInvalidArgument.WithCause(err)
	}
	filters = append(filters, auditlog.Or(
		auditlog.OperatedAtLT(cursor.Time),
		auditlog.And(
			auditlog.OperatedAtEQ(cursor.Time),
			auditlog.IDLT(cursorID),
		),
	))
	return a.data.client.AuditLog.Query().Where(filters...).Exist(ctx)
}

// ListAsc implements biz.AuditLogRepo.
func (a *auditLogRepo) ListAsc(ctx context.Context, selector *biz.AuditLogSelector, offset int, limit int) ([]*biz.AuditLog, error) {
	filters := selectorToAuditLogFilter(selector)
	stmt := a.data.client.AuditLog.Query().Where(filters...).Offset(offset)
	if limit > 0 {
		stmt = stmt.Limit(limit)
	}
	logs, err := stmt.Order(ent.Asc(auditlog.FieldOperatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}

	ret := make([]*biz.AuditLog, 0, len(logs))
	for _, log := range logs {
		ret = append(ret, ConvertAuditLogToBiz(log))
	}
	return ret, nil
}

func (a *auditLogRepo) GetOldestLogOperationTime(ctx context.Context) (time.Time, error) {
	// Get the oldest log operation time from the database
	logList, err := a.data.client.AuditLog.Query().
		Order(ent.Asc(auditlog.FieldOperatedAt)).
		Limit(1).
		All(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if len(logList) == 0 {
		return time.Time{}, nil
	}
	return logList[0].OperatedAt.UTC(), nil
}

func selectorToAuditLogFilter(selector *biz.AuditLogSelector) []predicate.AuditLog {
	filters := []predicate.AuditLog{}

	// ID
	if selector.ID != uuid.Nil {
		filters = append(filters, auditlog.IDEQ(selector.ID))
	}
	if len(selector.IDsIn) > 0 {
		filters = append(filters, auditlog.IDIn(selector.IDsIn...))
	}

	// OperatorID
	if selector.OperatorID != uuid.Nil {
		filters = append(filters, auditlog.OperatorIDEQ(selector.OperatorID))
	}
	if len(selector.OperatorIDsIn) > 0 {
		filters = append(filters, auditlog.OperatorIDIn(selector.OperatorIDsIn...))
	}

	// OperatorType
	if selector.OperatorType != nil {
		filters = append(filters, auditlog.OperatorTypeEQ(int32(*selector.OperatorType)))
	}
	if len(selector.OperatorTypesIn) > 0 {
		opTypes := make([]int32, len(selector.OperatorTypesIn))
		for i, opType := range selector.OperatorTypesIn {
			opTypes[i] = int32(opType)
		}
		filters = append(filters, auditlog.OperatorTypeIn(opTypes...))
	}

	// WorkspaceID
	if selector.WorkspaceID != uuid.Nil {
		filters = append(filters, auditlog.WorkspaceIDEQ(selector.WorkspaceID))
	}
	if len(selector.WorkspaceIDsIn) > 0 {
		filters = append(filters, auditlog.WorkspaceIDIn(selector.WorkspaceIDsIn...))
	}

	// ResourceType
	if selector.ResourceType != nil {
		filters = append(filters, auditlog.ResourceTypeEQ(int32(*selector.ResourceType)))
	}
	if len(selector.ResourceTypesIn) > 0 {
		resTypes := make([]int32, len(selector.ResourceTypesIn))
		for i, resType := range selector.ResourceTypesIn {
			resTypes[i] = int32(resType)
		}
		filters = append(filters, auditlog.ResourceTypeIn(resTypes...))
	}

	// OperationType
	if selector.OperationType != nil {
		filters = append(filters, auditlog.OperationTypeEQ(int32(*selector.OperationType)))
	}
	if len(selector.OperationTypesIn) > 0 {
		opTypes := make([]int32, len(selector.OperationTypesIn))
		for i, opType := range selector.OperationTypesIn {
			opTypes[i] = int32(opType)
		}
		filters = append(filters, auditlog.OperationTypeIn(opTypes...))
	}

	// ResourceID
	if selector.ResourceID != uuid.Nil {
		filters = append(filters, auditlog.ResourceIDEQ(selector.ResourceID))
	}
	if len(selector.ResourceIDsIn) > 0 {
		filters = append(filters, auditlog.ResourceIDIn(selector.ResourceIDsIn...))
	}

	// ResourceName
	if selector.ResourceName != nil {
		filters = append(filters, auditlog.ResourceNameEQ(*selector.ResourceName))
	}
	if selector.ResourceNameContains != nil {
		filters = append(filters, auditlog.ResourceNameContains(*selector.ResourceNameContains))
	}

	// IPAddress
	if selector.IPAddress != nil {
		filters = append(filters, auditlog.IPAddressEQ(*selector.IPAddress))
	}

	// OperatedAt
	if selector.OperatedAt != nil {
		filters = append(filters, auditlog.OperatedAtEQ((*selector.OperatedAt).UTC()))
	}
	if selector.OperatedSince != nil {
		filters = append(filters, auditlog.OperatedAtGTE((*selector.OperatedSince).UTC()))
	}
	if selector.OperatedUntil != nil {
		filters = append(filters, auditlog.OperatedAtLTE((*selector.OperatedUntil).UTC()))
	}
	if selector.OperatedAfter != nil {
		filters = append(filters, auditlog.OperatedAtGT((*selector.OperatedAfter).UTC()))
	}
	if selector.OperatedBefore != nil {
		filters = append(filters, auditlog.OperatedAtLT((*selector.OperatedBefore).UTC()))
	}

	// CreatedAt
	if selector.CreatedAt != nil {
		filters = append(filters, auditlog.CreatedAtEQ(*selector.CreatedAt))
	}
	if selector.CreatedSince != nil {
		filters = append(filters, auditlog.CreatedAtGTE(*selector.CreatedSince))
	}
	if selector.CreatedUntil != nil {
		filters = append(filters, auditlog.CreatedAtLTE(*selector.CreatedUntil))
	}
	if selector.CreatedAfter != nil {
		filters = append(filters, auditlog.CreatedAtGT(*selector.CreatedAfter))
	}
	if selector.CreatedBefore != nil {
		filters = append(filters, auditlog.CreatedAtLT(*selector.CreatedBefore))
	}

	return filters
}

func ConvertAuditLogToBiz(log *ent.AuditLog) *biz.AuditLog {
	if log == nil {
		return nil
	}

	return &biz.AuditLog{
		ID:                 log.ID,
		OperatorID:         log.OperatorID,
		OperatorType:       biz.OperatorType(log.OperatorType),
		OperatorName:       log.OperatorName,
		WorkspaceID:        log.WorkspaceID,
		WorkspaceName:      log.WorkspaceName,
		ResourceType:       biz.ResourceType(log.ResourceType),
		OperationType:      biz.OperationType(log.OperationType),
		ResourceID:         log.ResourceID,
		ParentResourceID:   log.ParentResourceID,
		ParentResourceName: log.ParentResourceName,
		ResourceName:       log.ResourceName,
		IPAddress:          log.IPAddress,
		OperatedAt:         log.OperatedAt,
		Extras:             log.Extras,
		CreatedAt:          log.CreatedAt,
	}
}

func FilterAuditLogsBySelector(selector *biz.AuditLogSelector, logs []*biz.AuditLog) []*biz.AuditLog {
	if selector == nil {
		return logs
	}

	filteredLogs := make([]*biz.AuditLog, 0)
	for _, log := range logs {
		if selector.OperatedSince != nil {
			if log.OperatedAt.Before(*selector.OperatedSince) {
				continue
			}
		}

		if selector.OperatedUntil != nil {
			if log.OperatedAt.After(*selector.OperatedUntil) {
				continue
			}
		}

		if selector.OperatedAfter != nil {
			if log.OperatedAt.Before(*selector.OperatedAfter) || log.OperatedAt.Equal(*selector.OperatedAfter) {
				continue
			}
		}

		if selector.OperatedBefore != nil {
			if log.OperatedAt.After(*selector.OperatedBefore) || log.OperatedAt.Equal(*selector.OperatedBefore) {
				continue
			}
		}

		if selector.ResourceType != nil {
			if log.ResourceType != *selector.ResourceType {
				continue
			}
		}

		if selector.OperationType != nil {
			if log.OperationType != *selector.OperationType {
				continue
			}
		}

		filteredLogs = append(filteredLogs, log)
	}
	return filteredLogs
}

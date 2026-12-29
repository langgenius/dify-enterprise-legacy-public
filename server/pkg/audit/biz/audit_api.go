package biz

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/util/csvsafe"
)

var csvSanitizer = csvsafe.New()

const DefaultPageSize int32 = 20

func ConvertRawLogToLogEntry(rawLog *auditevents.AuditEntryV1) (*LogEntry, error) {
	queryParams := make(map[string][]string)
	if rawLog.Query != "" {
		queryParams = httpUtils.ParseQueryParams(rawLog.Query)
	}
	return &LogEntry{
		Method:       httpUtils.ConvertStringToHTTPMethod(rawLog.Method),
		Path:         rawLog.Path,
		Request:      rawLog.Request,
		Response:     rawLog.Response,
		ResponseCode: rawLog.StatusCode,
		UserID:       rawLog.UserId,
		UserName:     rawLog.UserName,
		IPAddress:    rawLog.ClientIP,
		Timestamp:    time.Unix(rawLog.Timestamp, 0).UTC(),
		QueryParams:  queryParams,
	}, nil
}

func (uc *AuditLogUsecase) FillAuditLogToAuditLogRes(ctx context.Context, log *AuditLog) (*AuditLogRes, error) {
	ret := &AuditLogRes{
		Operator: &AuditLogResOperator{},
	}
	ret.ID = log.ID
	switch log.OperatorType {
	case v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER:
		acc, err := uc.difyRepo.GetAccountByID(ctx, log.OperatorID.String())
		if err == nil {
			ret.Operator.AvatarURL = acc.Avatar
			ret.Operator.Name = acc.Name
			ret.Operator.OperatorType = int(v1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER)
			ret.Operator.OperatorID = log.OperatorID // Set OperatorID for members
		}
	case v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER:
		sysUser, err := uc.enterpriseRepo.GetSysUserByID(ctx, log.OperatorID.String())
		if err == nil {
			ret.Operator.AvatarURL = sysUser.Avatar
			ret.Operator.Name = sysUser.Name
			ret.Operator.OperatorType = int(v1.AuditLogOperatorType_OPERATOR_TYPE_SYSTEM_USER)
			ret.Operator.OperatorID = log.OperatorID // Set OperatorID for system users
		}
	default:
		ret.Operator.OperatorType = int(log.OperatorType)
	}

	if ret.Operator.Name == "" {
		ret.Operator.Name = log.OperatorName
	}

	if ret.Operator.OperatorID == uuid.Nil {
		ret.Operator.OperatorID = log.OperatorID
	}

	ret.WorkspaceID = log.WorkspaceID
	ret.WorkspaceName = log.WorkspaceName
	ret.ResourceType = log.ResourceType
	ret.ResourceName = log.ResourceName
	ret.ResourceID = log.ResourceID
	ret.ParentResourceID = log.ParentResourceID
	ret.ParentResourceName = log.ParentResourceName
	ret.OperationType = log.OperationType
	ret.IPAddress = log.IPAddress
	ret.Extras = log.Extras
	ret.OperatedAt = log.OperatedAt

	return ret, nil
}

func (uc *AuditLogUsecase) ListAuditLogs(ctx context.Context, selector *AuditLogSelector, pageSize int32, cursor string, prevDirection bool) (*AuditLogList, error) {
	if selector.OperatedSince == nil || selector.OperatedUntil == nil {
		return nil, ErrorUnsupportedSearchRange
	}

	// check if search range involves OSS logs
	ossGatekeeperTime, err := uc.sysRepo.GetOssGatekeeperTime(ctx)
	if err != nil {
		return nil, err
	}
	if selector.OperatedSince.Before(ossGatekeeperTime) || selector.OperatedSince.Equal(ossGatekeeperTime) {
		// OSS logs are involved, return an error indicating that the search range is too wide
		return nil, ErrorUnsupportedSearchRange
	}

	pageSize = pagination.NormalizePageSize(pageSize, DefaultPageSize)
	limit := int(pageSize)
	if !prevDirection {
		limit = int(pageSize) + 1
	}

	var decodedCursor *pagination.Cursor
	if cursor != "" {
		parsed, err := pagination.DecodeCursor(cursor)
		if err != nil {
			return nil, ErrorInvalidArgument.WithCause(err)
		}
		decodedCursor = &parsed
	}

	var logs []*AuditLog
	var listErr error
	if prevDirection {
		logs, listErr = uc.auditLogRepo.ListByCursorPrev(ctx, selector, decodedCursor, limit)
	} else {
		logs, listErr = uc.auditLogRepo.ListByCursor(ctx, selector, decodedCursor, limit)
	}
	if listErr != nil {
		uc.logger.Error("failed to list audit logs", "error", listErr)
		return nil, listErr
	}

	hasNextPage := false
	if !prevDirection {
		hasNextPage = len(logs) > int(pageSize)
		if hasNextPage {
			logs = logs[:pageSize]
		}
	}

	uc.fillModelCredentialJobContexts(ctx, logs)
	items := make([]*AuditLogRes, len(logs))
	for i, log := range logs {
		item, err := uc.FillAuditLogToAuditLogRes(ctx, log)
		if err != nil {
			return nil, err
		}
		items[i] = item
	}

	nextCursor := ""
	if hasNextPage && len(items) > 0 {
		last := items[len(items)-1]
		nextCursor = pagination.EncodeCursor(last.OperatedAt, last.ID.String())
	}

	prevCursor := ""
	hasPrevPage := false
	if len(items) > 0 {
		first := items[0]
		prevCursor = pagination.EncodeCursor(first.OperatedAt, first.ID.String())
		if cursor != "" {
			hasPrev, err := uc.auditLogRepo.HasNewerThan(ctx, selector, pagination.Cursor{
				Time: first.OperatedAt,
				ID:   first.ID.String(),
			})
			if err != nil {
				uc.logger.Error("failed to check newer audit logs", "error", err)
				return nil, err
			}
			hasPrevPage = hasPrev
		}
	}
	if prevDirection && len(items) > 0 {
		last := items[len(items)-1]
		hasOlder, err := uc.auditLogRepo.HasOlderThan(ctx, selector, pagination.Cursor{
			Time: last.OperatedAt,
			ID:   last.ID.String(),
		})
		if err != nil {
			uc.logger.Error("failed to check older audit logs", "error", err)
			return nil, err
		}
		hasNextPage = hasOlder
		if hasNextPage {
			nextCursor = pagination.EncodeCursor(last.OperatedAt, last.ID.String())
		}
	}
	return &AuditLogList{
		Items:      items,
		Pagination: pagination.BuildCursorPagination(pageSize, nextCursor, hasNextPage, prevCursor, hasPrevPage),
	}, nil
}

func (uc *AuditLogUsecase) DownloadAuditLogs(ctx context.Context, r *http.Request, w http.ResponseWriter, startTime time.Time, endTime time.Time, timezone *time.Location) error {
	uc.logger.Debug("starting audit log download", "start", startTime.UTC().Format(time.RFC3339), "end", endTime.UTC().Format(time.RFC3339), "timezone", timezone)

	ossGateKeeperTime, err := uc.sysRepo.GetOssGatekeeperTime(ctx)
	if err != nil {
		return ErrorDatabase.WithCause(fmt.Errorf("failed to get OSS gatekeeper time: %w", err))
	}
	ossEndTime := endTime
	if endTime.After(ossGateKeeperTime) {
		ossEndTime = ossGateKeeperTime
	}

	// create a CSV writer and prepare the response
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.Header().Set("Content-Disposition", "attachment; filename="+uc.getDownloadFileName(startTime, endTime, timezone))
	w.WriteHeader(http.StatusOK)

	writer := csv.NewWriter(w)
	flusher, ok := w.(http.Flusher)
	if !ok {
		return ErrorInternal.WithCause(fmt.Errorf("response writer does not support flushing"))
	}
	flusher.Flush()
	defer func() {
		if r := recover(); r != nil {
			uc.logger.Error("panic while writing CSV", "panic", r)
		}
		writer.Flush()
		flusher.Flush()
	}()

	if err := writer.Write(uc.getCsvHeader(timezone)); err != nil {
		return ErrorInternal.WithCause(fmt.Errorf("failed to write CSV header: %w", err))
	}

	// handle OSS logs
	if err := uc.handleOSSDownload(ctx, startTime, ossEndTime, timezone, writer, flusher); err != nil {
		return ErrorInternal.WithCause(fmt.Errorf("failed to handle OSS download: %w", err))
	}

	// handle PG logs
	pgStartTime := ossEndTime
	if startTime.After(ossEndTime) {
		pgStartTime = startTime
	}
	if err := uc.handlePGDownload(ctx, pgStartTime, endTime, timezone, writer, flusher); err != nil {
		return ErrorInternal.WithCause(fmt.Errorf("failed to handle PG download: %w", err))
	}

	return nil
}

func (uc *AuditLogUsecase) getDownloadFileName(startTime, endTime time.Time, loc *time.Location) string {
	// Format time range in local time (YYYYMMDD)
	startLocal := startTime.In(loc).Format("20060102")
	endLocal := endTime.In(loc).Format("20060102")

	// Format timezone (remove slashes from IANA format)
	timezone := strings.ReplaceAll(loc.String(), "/", "")

	// Current export time in user's local time (YYYYMMDDHHMMSS)
	exportTime := time.Now().In(loc).Format("20060102150405")

	// Construct filename
	filename := fmt.Sprintf("AuditLog_%s_%s_TZ%s_%s.csv",
		startLocal,
		endLocal,
		timezone,
		exportTime)

	return filename
}

func (uc *AuditLogUsecase) getCsvHeader(loc *time.Location) []string {
	ret := []string{
		"OperatorID",
		"OperatorType",
		"OperatorName",
		"WorkspaceID",
		"WorkspaceName",
		"ResourceType",
		"ResourceName",
		"ResourceID",
		"ParentResourceID",
		"ParentResourceName",
		"OperationType",
		"IPAddress",
		"Extras",
		"OperatedAt(UTC)",
	}
	if loc != nil {
		ret = append(ret, "OperatedAt("+loc.String()+")")
	}

	return ret
}

func (uc *AuditLogUsecase) convertAuditLogToCSVRow(log *AuditLog, loc *time.Location) []string {
	extras, _ := json.Marshal(log.Extras)
	if string(extras) == "null" {
		extras = []byte("")
	}
	ret := []string{
		func() string {
			if log.OperatorID != uuid.Nil {
				return log.OperatorID.String()
			}
			return ""
		}(),
		v1.AuditLogOperatorType(log.OperatorType).String(),
		log.OperatorName,
		func() string {
			if log.WorkspaceID != uuid.Nil {
				return log.WorkspaceID.String()
			}
			return ""
		}(),
		log.WorkspaceName,
		v1.AuditResourceType(log.ResourceType).String(),
		log.ResourceName,
		func() string {
			if log.ResourceID != uuid.Nil {
				return log.ResourceID.String()
			}
			return ""
		}(),
		func() string {
			if log.ParentResourceID != uuid.Nil {
				return log.ParentResourceID.String()
			}
			return ""
		}(),
		log.ParentResourceName,
		v1.AuditOperationType(log.OperationType).String(),
		log.IPAddress,
		string(extras),
		log.OperatedAt.UTC().Format(time.RFC3339),
	}

	if loc != nil {
		operatedAtInLoc := log.OperatedAt.UTC().In(loc).Format(time.RFC3339)
		ret = append(ret, operatedAtInLoc)
	}

	return csvSanitizer.SanitizeSlice(ret)
}

func (uc *AuditLogUsecase) handleOSSDownload(ctx context.Context, startTime, endTime time.Time, timezone *time.Location, csvWriter *csv.Writer, flusher http.Flusher) error {
	uc.logger.Debug("starting OSS download", "start", startTime.UTC().Format(time.RFC3339), "end", endTime.UTC().Format(time.RFC3339))
	metaBatchSize := 50

	// Get metas from pg
	metaSelector := &AuditOSSMetadataSelector{
		Overlap: &AuditOSSMetadataSelectorOverlapInterval{
			From: &startTime,
			To:   &endTime,
		},
	}
	metaTotalCount, err := uc.auditLogOSSRepo.CountMetadata(ctx, metaSelector)
	if err != nil {
		return fmt.Errorf("failed to count OSS metadata: %w", err)
	}
	if metaTotalCount == 0 {
		return nil // No OSS logs to download
	}
	uc.logger.Debug("found OSS metadata entries to process", "count", metaTotalCount)

	numMetaBatches := (metaTotalCount + metaBatchSize - 1) / metaBatchSize
	for i := range numMetaBatches {
		// check for context cancellation
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		offset := i * metaBatchSize
		ossMetas, err := uc.auditLogOSSRepo.ListMetadata(ctx, metaSelector, offset, metaBatchSize)
		if err != nil {
			return fmt.Errorf("failed to list OSS metadata: %w", err)
		}
		if len(ossMetas) == 0 {
			continue
		}

		for _, meta := range ossMetas {
			// Download logs from OSS
			uc.logger.Debug("downloading logs for key", "key", meta.Name)
			ossLogs, err := uc.auditLogOSSRepo.DownloadLogsByKey(ctx, meta.Name)
			if err != nil {
				uc.logger.Error("failed to download logs for key", "key", meta.Name, "error", err)
				continue // Skip this key if download fails
			}

			if len(ossLogs) == 0 {
				continue
			}

			uc.fillModelCredentialJobContexts(ctx, ossLogs)
			for _, log := range ossLogs {
				// check if record is within the specified time range
				if log.OperatedAt.Before(startTime) || log.OperatedAt.After(endTime) {
					continue // Skip logs outside the time range
				}

				record := uc.convertAuditLogToCSVRow(log, timezone)
				if err := csvWriter.Write(record); err != nil {
					return fmt.Errorf("failed to write record to CSV: %w", err)
				}
				if err := csvWriter.Error(); err != nil {
					return fmt.Errorf("failed to flush CSV writer: %w", err)
				}
				csvWriter.Flush()
				flusher.Flush()
			}
		}
	}
	return nil
}

func (uc *AuditLogUsecase) handlePGDownload(ctx context.Context, startTime, endTime time.Time, loc *time.Location, csvWriter *csv.Writer, flusher http.Flusher) error {
	// batch handle the logs from the database
	totalCount, err := uc.auditLogRepo.Count(ctx, &AuditLogSelector{
		OperatedSince: &startTime,
		OperatedUntil: &endTime,
	})
	if err != nil {
		return fmt.Errorf("failed to count audit logs: %w", err)
	}

	if totalCount == 0 {
		return nil
	}

	batchSize := 1000
	numBatches := (totalCount + batchSize - 1) / batchSize // Calculate number of batches
	for i := range numBatches {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		offset := i * batchSize
		logs, err := uc.auditLogRepo.ListAsc(ctx, &AuditLogSelector{
			OperatedSince: &startTime,
			OperatedUntil: &endTime,
		}, offset, batchSize)
		if err != nil {
			return fmt.Errorf("failed to list audit logs: %w", err)
		}

		if len(logs) == 0 {
			continue
		}

		uc.fillModelCredentialJobContexts(ctx, logs)
		for _, log := range logs {
			record := uc.convertAuditLogToCSVRow(log, loc)
			if err := csvWriter.Write(record); err != nil {
				return fmt.Errorf("failed to write record to CSV: %w", err)
			}
			if err := csvWriter.Error(); err != nil {
				return fmt.Errorf("failed to flush CSV writer: %w", err)
			}
			csvWriter.Flush()
			flusher.Flush()
		}

	}
	return nil
}

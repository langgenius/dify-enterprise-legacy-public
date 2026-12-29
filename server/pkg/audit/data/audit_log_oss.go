package data

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/audit/util/compress"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/auditossmetadata"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/util/buffer"
)

type auditLogOSSRepo struct {
	data       *Data
	logger     *slog.Logger
	compressor compress.Compressor

	bufferPool *buffer.Pool // Buffer pool for temporary storage
	serverConf *conf.Server
}

func NewAuditLogOSSRepo(data *Data, logger *slog.Logger, serverConf *conf.Server) biz.AuditLogOSSRepo {
	compressor := compress.NewZstdCompressor()
	return &auditLogOSSRepo{
		data:       data,
		logger:     logger,
		compressor: compressor,
		serverConf: serverConf,
		bufferPool: buffer.NewPool(1024, 1024*1024), // 1KB initial, 1MB max
	}
}

func ConvertAuditOSSMetadataToBiz(metadata *ent.AuditOSSMetadata) *biz.AuditOSSMetadata {
	return &biz.AuditOSSMetadata{
		ID:        metadata.ID,
		Name:      metadata.Name,
		Rows:      metadata.Rows,
		From:      metadata.From,
		To:        metadata.To,
		CreatedAt: metadata.CreatedAt,
	}
}

func ConvertAuditOSSToBiz(metadata *ent.AuditOSSMetadata, logs []*ent.AuditLog) *biz.AuditLogOSS {
	m := &biz.AuditOSSMetadata{
		ID:        metadata.ID,
		Name:      metadata.Name,
		Rows:      metadata.Rows,
		From:      metadata.From,
		To:        metadata.To,
		CreatedAt: metadata.CreatedAt,
	}

	var bizLogs []*biz.AuditLog
	for _, log := range logs {
		bizLogs = append(bizLogs, ConvertAuditLogToBiz(log))
	}

	return &biz.AuditLogOSS{
		Metadata: m,
		Items:    bizLogs,
	}
}

func (a *auditLogOSSRepo) Count(ctx context.Context, metaSelector *biz.AuditOSSMetadataSelector, logSelector *biz.AuditLogSelector) (int, error) {
	filters := selectorToAuditOSSMetadataFilter(metaSelector)
	metas, err := a.data.client.AuditOSSMetadata.Query().Where(filters...).All(ctx)
	if err != nil {
		a.logger.Error("failed to count audit OSS metadata", "error", err)
		return 0, err
	}

	total := 0
	for _, meta := range metas {
		logs, err := a.DownloadLogsByKey(ctx, meta.Name)
		if err != nil {
			a.logger.Error("failed to download logs from OSS", "error", err)
			continue
		}

		filteredLogs := FilterAuditLogsBySelector(logSelector, logs)
		total += len(filteredLogs)
	}

	return total, nil
}

func (a *auditLogOSSRepo) Create(ctx context.Context, meta *biz.AuditOSSMetadata, logs []*biz.AuditLog) (*biz.AuditOSSMetadata, error) {
	if meta.Rows == 0 {
		return nil, fmt.Errorf("invalid metadata: %v", meta)
	}
	if meta.From.UTC().Truncate(24*time.Hour) != meta.To.UTC().Truncate(24*time.Hour) {
		return nil, fmt.Errorf("from and to dates must be the same day: %s to %s", meta.From, meta.To)
	}

	if meta.Name == "" {
		meta.Name = biz.GetOSSKey(meta.From.UTC().Format(biz.OSSDateFormat), a.serverConf.Audit.AuditOssPathPrefix)
	}

	stmt := a.data.client.AuditOSSMetadata.Create().
		SetName(meta.Name).
		SetRows(meta.Rows).
		SetFrom(meta.From.UTC()).
		SetTo(meta.To.UTC())

	// upload logs to OSS
	if err := a.UploadLogs(ctx, meta.From.Format(biz.OSSDateFormat), logs); err != nil {
		a.logger.Error("failed to upload logs to OSS", "error", err)
		return nil, err
	}

	createdMetadata, err := stmt.Save(ctx)
	if err != nil {
		a.logger.Error("failed to create audit OSS metadata", "error", err)
		return nil, err
	}

	return ConvertAuditOSSMetadataToBiz(createdMetadata), nil
}

func (a *auditLogOSSRepo) Exists(ctx context.Context, metaSelector *biz.AuditOSSMetadataSelector, logSelector *biz.AuditLogSelector) (bool, error) {
	filters := selectorToAuditOSSMetadataFilter(metaSelector)
	metas, err := a.data.client.AuditOSSMetadata.Query().Where(filters...).All(ctx)
	if err != nil {
		a.logger.Error("failed to count audit OSS metadata", "error", err)
		return false, err
	}

	exists := false
	for _, meta := range metas {
		logs, err := a.DownloadLogsByKey(ctx, meta.Name)
		if err != nil {
			a.logger.Error("failed to download logs from OSS", "error", err)
			continue
		}

		filteredLogs := FilterAuditLogsBySelector(logSelector, logs)
		if len(filteredLogs) > 0 {
			exists = true
			break
		}
	}
	return exists, nil
}

func (a *auditLogOSSRepo) Get(ctx context.Context, metaSelector *biz.AuditOSSMetadataSelector, logSelector *biz.AuditLogSelector) (*biz.AuditLog, error) {
	filters := selectorToAuditOSSMetadataFilter(metaSelector)
	metadata, err := a.data.client.AuditOSSMetadata.Query().Where(filters...).Order(ent.Asc(auditossmetadata.FieldCreatedAt)).First(ctx)
	if err != nil {
		a.logger.Error("failed to get audit OSS metadata", "error", err)
		return nil, err
	}
	// Download logs from OSS
	logs, err := a.DownloadLogsByKey(ctx, metadata.Name)
	if err != nil {
		a.logger.Error("failed to download logs from OSS", "error", err)
		return nil, err
	}

	filteredLogs := FilterAuditLogsBySelector(logSelector, logs)
	if len(filteredLogs) == 0 {
		return nil, nil
	}
	return filteredLogs[0], nil

}

func (a *auditLogOSSRepo) List(ctx context.Context, metaSelector *biz.AuditOSSMetadataSelector, logSelector *biz.AuditLogSelector, offset int, limit int) ([]*biz.AuditLog, []*biz.AuditOSSMetadata, error) {
	filters := selectorToAuditOSSMetadataFilter(metaSelector)
	stmt := a.data.client.AuditOSSMetadata.Query().Where(filters...).Offset(offset)
	metadatas, err := stmt.Order(ent.Asc(auditossmetadata.FieldFrom)).All(ctx)
	if err != nil {
		a.logger.Error("failed to list audit OSS metadata", "error", err)
		return nil, nil, err
	}
	fetched := make([]*ent.AuditOSSMetadata, 0)
	remaining := limit
	logs := make([]*biz.AuditLog, 0)
	for _, metadata := range metadatas {
		if remaining == 0 {
			break
		}

		currLogs, err := a.DownloadLogsByKey(ctx, metadata.Name)
		if err != nil {
			a.logger.Error("failed to download logs from OSS", "error", err)
			continue
		}
		currLogs = FilterAuditLogsBySelector(logSelector, currLogs)
		if remaining > 0 && remaining < len(currLogs) {
			// If remaining is less than the number of rows, we can only fetch part of the logs
			fetched = append(fetched, metadata)
			logs = append(logs, currLogs[:remaining]...)
			break
		} else {
			// If remaining is greater than or equal to the number of rows, we can fetch all logs
			fetched = append(fetched, metadata)
			remaining -= len(currLogs)
		}
	}

	ossMetadatas := make([]*biz.AuditOSSMetadata, 0, len(fetched))
	for _, metadata := range fetched {
		ossMetadatas = append(ossMetadatas, ConvertAuditOSSMetadataToBiz(metadata))
	}

	return logs, ossMetadatas, nil
}

func (a *auditLogOSSRepo) ListMetadata(ctx context.Context, selector *biz.AuditOSSMetadataSelector, offset int, limit int) ([]*biz.AuditOSSMetadata, error) {
	filters := selectorToAuditOSSMetadataFilter(selector)
	stmt := a.data.client.AuditOSSMetadata.Query().Where(filters...).Offset(offset)
	if limit > 0 {
		stmt = stmt.Limit(limit)
	}
	metas, err := stmt.Order(ent.Asc(auditossmetadata.FieldFrom)).All(ctx)
	if err != nil {
		a.logger.Error("failed to list audit OSS metadata", "error", err)
		return nil, err
	}

	var bizMetas []*biz.AuditOSSMetadata
	for _, meta := range metas {
		bizMetas = append(bizMetas, ConvertAuditOSSMetadataToBiz(meta))
	}
	return bizMetas, nil
}

func (a *auditLogOSSRepo) CountMetadata(ctx context.Context, selector *biz.AuditOSSMetadataSelector) (int, error) {
	filters := selectorToAuditOSSMetadataFilter(selector)
	count, err := a.data.client.AuditOSSMetadata.Query().Where(filters...).Count(ctx)
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (a *auditLogOSSRepo) UploadLogs(ctx context.Context, datetime string, logs []*biz.AuditLog) error {
	if len(logs) == 0 {
		return nil
	}
	logJSON, err := json.Marshal(logs)
	if err != nil {
		return err
	}
	key := biz.GetOSSKey(datetime, a.serverConf.Audit.AuditOssPathPrefix)
	compressedData, err := a.compressor.Compress(logJSON)
	if err != nil {
		return fmt.Errorf("failed to compress logs: %w", err)
	}
	err = a.data.ossStore.Save(key, compressedData)
	if err != nil {
		return fmt.Errorf("failed to upload logs to OSS: %w", err)
	}
	return nil
}

func (a *auditLogOSSRepo) DownloadLogsByKey(ctx context.Context, key string) ([]*biz.AuditLog, error) {
	exists, err := a.data.ossStore.Exists(key)
	if err != nil {
		return nil, fmt.Errorf("failed to check if logs exist: %w", err)
	}
	if !exists {
		return nil, nil
	}

	logs, err := a.data.ossStore.Load(key)
	if err != nil {
		return nil, err
	}

	var auditLogs []*biz.AuditLog
	err = a.bufferPool.WithBuffer(func(buf *bytes.Buffer) error {
		err := a.compressor.DecompressToBuffer(logs, buf)
		if err != nil {
			return err
		}
		return json.Unmarshal(buf.Bytes(), &auditLogs)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to decompress logs: %w", err)
	}

	return auditLogs, nil
}

func (a *auditLogOSSRepo) DownloadAllLogsByTimeRange(ctx context.Context, begin time.Time, end time.Time) ([]*biz.AuditLog, error) {
	keys, err := biz.GetLogKeysByTimeRange(begin, end, a.serverConf.Audit.AuditOssPathPrefix)
	if err != nil {
		return nil, fmt.Errorf("failed to query log keys: %w", err)
	}

	allLogs := make([]*biz.AuditLog, 0)
	for _, key := range keys {
		logs, err := a.DownloadLogsByKey(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("failed to download logs by key %s: %w", key, err)
		}

		allLogs = append(allLogs, logs...)
		a.logger.Info("downloaded logs", "key", key, "count", len(logs))
	}
	return allLogs, nil
}

func selectorToAuditOSSMetadataFilter(selector *biz.AuditOSSMetadataSelector) []predicate.AuditOSSMetadata {
	var filters []predicate.AuditOSSMetadata

	if selector.ID != uuid.Nil {
		filters = append(filters, auditossmetadata.ID(selector.ID))
	}
	if len(selector.IDsIn) > 0 {
		filters = append(filters, auditossmetadata.IDIn(selector.IDsIn...))
	}

	if selector.Name != nil {
		filters = append(filters, auditossmetadata.Name(*selector.Name))
	}
	if selector.Since != nil {
		filters = append(filters, auditossmetadata.FromGTE(*selector.Since))
	}
	if selector.Until != nil {
		filters = append(filters, auditossmetadata.ToLTE(*selector.Until))
	}
	if selector.After != nil {
		filters = append(filters, auditossmetadata.FromGT(*selector.After))
	}
	if selector.Before != nil {
		filters = append(filters, auditossmetadata.ToLT(*selector.Before))
	}

	if selector.CreatedAt != nil {
		filters = append(filters, auditossmetadata.CreatedAt(*selector.CreatedAt))
	}

	if selector.Overlap != nil {
		// select metadata that has any overlap with the given interval [a, b] and [c, d]
		// # Overlap condition:
		// - a <= d && c <= b
		if selector.Overlap.From != nil && selector.Overlap.To != nil {
			filters = append(filters,
				auditossmetadata.FromLTE(*selector.Overlap.To),
				auditossmetadata.ToGTE(*selector.Overlap.From),
			)
		}
	}
	return filters
}

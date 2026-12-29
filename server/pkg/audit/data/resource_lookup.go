package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/auditresourcelookup"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/predicate"
)

type ResourceLookupRepo struct {
	data   *Data
	logger *slog.Logger
}

func ConvertAuditResourceLookupToBiz(lookup *ent.AuditResourceLookup) *biz.AuditResourceLookup {
	return &biz.AuditResourceLookup{
		ID:          lookup.ID,
		SubjectID:   lookup.SubjectID,
		SubjectName: lookup.SubjectName,
		Scope:       lookup.Scope,
		TenantID:    lookup.TenantID,
		TenantName:  lookup.TenantName,
		ParentID:    lookup.ParentID,
		ParentName:  lookup.ParentName,
		CreatedAt:   lookup.CreatedAt,
	}
}

func NewResourceLookupRepo(data *Data, logger *slog.Logger) biz.AuditResourceLookupRepo {
	return &ResourceLookupRepo{
		data:   data,
		logger: logger,
	}
}

// Count implements biz.AuditResourceLookupRepo.
func (r *ResourceLookupRepo) Count(ctx context.Context, selector *biz.AuditResourceLookupSelector) (int, error) {
	filters := selectorToAuditResourceLookupFilter(selector)
	count, err := r.data.client.AuditResourceLookup.Query().Where(filters...).Count(ctx)
	if err != nil {
		// r.logger.Error("Failed to count audit resource lookups", "error", err)
		return 0, err
	}
	return count, nil
}

// Create implements biz.AuditResourceLookupRepo.
func (r *ResourceLookupRepo) Create(ctx context.Context, lookup *biz.AuditResourceLookup) (*biz.AuditResourceLookup, error) {
	// double check if subject id already exists
	existingLookup, err := r.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &lookup.SubjectID,
		Scope:     &lookup.Scope,
	})
	if err != nil && !data.IsNotFound(err) {
		// r.logger.Error("Failed to check existing audit resource lookup", "error", err)
		return nil, err
	}
	if existingLookup != nil {
		return existingLookup, nil
	}

	stmt := r.data.client.AuditResourceLookup.Create().
		SetSubjectID(lookup.SubjectID).
		SetSubjectName(lookup.SubjectName).
		SetScope(lookup.Scope).
		SetTenantID(lookup.TenantID).
		SetTenantName(lookup.TenantName).
		SetParentID(lookup.ParentID).
		SetParentName(lookup.ParentName)

	createdLookup, err := stmt.Save(ctx)
	if err != nil {
		// r.logger.Error("Failed to create audit resource lookup", "error", err)
		return nil, err
	}
	return ConvertAuditResourceLookupToBiz(createdLookup), nil
}

func (r *ResourceLookupRepo) UpdateOrCreate(ctx context.Context, lookup *biz.AuditResourceLookup) (*biz.AuditResourceLookup, error) {
	// Check if the resource lookup already exists
	existingLookup, err := r.Get(ctx, &biz.AuditResourceLookupSelector{
		SubjectID: &lookup.SubjectID,
		Scope:     &lookup.Scope,
	})
	if err != nil && !data.IsNotFound(err) {
		// r.logger.Error("Failed to check existing audit resource lookup", "error", err)
		return nil, err
	}

	if existingLookup != nil {
		merged := mergeLookup(existingLookup, lookup)
		if !needUpdateLookup(existingLookup, merged) {
			return existingLookup, nil
		}
		// Update existing lookup
		updated, err := r.data.client.AuditResourceLookup.UpdateOneID(existingLookup.ID).
			SetScope(merged.Scope).
			SetSubjectID(merged.SubjectID).
			SetSubjectName(merged.SubjectName).
			SetTenantID(merged.TenantID).
			SetTenantName(merged.TenantName).
			SetParentID(merged.ParentID).
			SetParentName(merged.ParentName).
			Save(ctx)
		if err != nil {
			// r.logger.Error("Failed to update audit resource lookup", "error", err)
			return nil, err
		}
		return ConvertAuditResourceLookupToBiz(updated), nil
	}

	// Create new lookup if it doesn't exist
	return r.Create(ctx, lookup)
}

func mergeLookup(existing *biz.AuditResourceLookup, incoming *biz.AuditResourceLookup) *biz.AuditResourceLookup {
	merged := *incoming
	if merged.TenantID == "" {
		merged.TenantID = existing.TenantID
	}
	if merged.TenantName == "" {
		merged.TenantName = existing.TenantName
	}
	if merged.ParentID == "" {
		merged.ParentID = existing.ParentID
	}
	if merged.ParentName == "" {
		merged.ParentName = existing.ParentName
	}
	return &merged
}

// Delete implements biz.AuditResourceLookupRepo.
func (r *ResourceLookupRepo) Delete(ctx context.Context, selector *biz.AuditResourceLookupSelector) (int, error) {
	filters := selectorToAuditResourceLookupFilter(selector)
	deletedCount, err := r.data.client.AuditResourceLookup.Delete().Where(filters...).Exec(ctx)
	if err != nil {
		// r.logger.Error("Failed to delete audit resource lookups", "error", err)
		return 0, err
	}
	return deletedCount, nil
}

// Exists implements biz.AuditResourceLookupRepo.
func (r *ResourceLookupRepo) Exists(ctx context.Context, selector *biz.AuditResourceLookupSelector) (bool, error) {
	filters := selectorToAuditResourceLookupFilter(selector)
	exists, err := r.data.client.AuditResourceLookup.Query().Where(filters...).Exist(ctx)
	if err != nil {
		// r.logger.Error("Failed to check existence of audit resource lookup", "error", err)
		return false, err
	}
	return exists, nil
}

// Get implements biz.AuditResourceLookupRepo.
func (r *ResourceLookupRepo) Get(ctx context.Context, selector *biz.AuditResourceLookupSelector) (*biz.AuditResourceLookup, error) {
	filters := selectorToAuditResourceLookupFilter(selector)
	lookup, err := r.data.client.AuditResourceLookup.Query().Where(filters...).Order(ent.Asc(auditresourcelookup.FieldCreatedAt)).First(ctx)
	if err != nil {
		// r.logger.Error("Failed to get audit resource lookup", "error", err)
		return nil, err
	}
	return ConvertAuditResourceLookupToBiz(lookup), nil
}

// List implements biz.AuditResourceLookupRepo.
func (r *ResourceLookupRepo) List(ctx context.Context, selector *biz.AuditResourceLookupSelector, offset int, limit int) ([]*biz.AuditResourceLookup, error) {
	filters := selectorToAuditResourceLookupFilter(selector)
	stmt := r.data.client.AuditResourceLookup.Query().Where(filters...).Offset(offset)
	if limit > 0 {
		stmt = stmt.Limit(limit)
	}
	lookups, err := stmt.Order(ent.Asc(auditresourcelookup.FieldCreatedAt)).All(ctx)
	if err != nil {
		// r.logger.Error("Failed to list audit resource lookups", "error", err)
		return nil, err
	}
	var results []*biz.AuditResourceLookup
	for _, lookup := range lookups {
		results = append(results, ConvertAuditResourceLookupToBiz(lookup))
	}
	return results, nil
}

func selectorToAuditResourceLookupFilter(selector *biz.AuditResourceLookupSelector) []predicate.AuditResourceLookup {
	var filters []predicate.AuditResourceLookup

	if selector.ID != uuid.Nil {
		filters = append(filters, auditresourcelookup.IDEQ(selector.ID))
	}
	if len(selector.IDsIn) > 0 {
		filters = append(filters, auditresourcelookup.IDIn(selector.IDsIn...))
	}

	if selector.SubjectID != nil {
		filters = append(filters, auditresourcelookup.SubjectIDEQ(*selector.SubjectID))
	}
	if selector.SubjectName != nil {
		filters = append(filters, auditresourcelookup.SubjectNameEQ(*selector.SubjectName))
	}
	if selector.Scope != nil {
		filters = append(filters, auditresourcelookup.ScopeEQ(*selector.Scope))
	}

	if !selector.CreatedAt.IsZero() {
		filters = append(filters, auditresourcelookup.CreatedAtEQ(selector.CreatedAt))
	}

	return filters
}

func needUpdateLookup(l1 *biz.AuditResourceLookup, l2 *biz.AuditResourceLookup) bool {
	if l1 == nil || l2 == nil {
		return false
	}
	if l1.SubjectID != l2.SubjectID ||
		l1.SubjectName != l2.SubjectName ||
		l1.Scope != l2.Scope ||
		l1.TenantID != l2.TenantID ||
		l1.TenantName != l2.TenantName ||
		l1.ParentID != l2.ParentID ||
		l1.ParentName != l2.ParentName {
		return true
	}
	return false
}

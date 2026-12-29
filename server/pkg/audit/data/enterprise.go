package data

import (
	"bytes"
	"context"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjob"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/modelcredentialjobitem"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/user"
)

type enterpriseRepo struct {
	data   *Data
	logger *slog.Logger
}

func (e *enterpriseRepo) GetMemberGroupByID(ctx context.Context, groupID string) (*biz.MemberGroup, error) {
	id, err := uuid.Parse(groupID)
	if err != nil {
		return nil, biz.ErrorInvalidID
	}

	group, err := e.data.enterpriseClient.MemberGroup.Query().Where(
		membergroup.ID(id),
	).Only(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.MemberGroup{
		ID:   group.ID.String(),
		Name: group.Name,
	}, nil
}

// GetSysUserByID implements biz.EnterpriseRepo.
func (e *enterpriseRepo) GetSysUserByID(ctx context.Context, userID string) (*biz.SysUser, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return nil, biz.ErrorInvalidID
	}

	u, err := e.data.enterpriseClient.User.Query().Where(
		user.ID(id),
	).Only(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.SysUser{
		ID:        u.ID.String(),
		Name:      u.Name,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
	}, nil
}

// GetSysUserByEmail implements biz.EnterpriseRepo.
func (e *enterpriseRepo) GetSysUserByEmail(ctx context.Context, email string) (*biz.SysUser, error) {
	u, err := e.data.enterpriseClient.User.Query().Where(
		user.Email(email),
	).Only(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.SysUser{
		ID:        u.ID.String(),
		Name:      u.Name,
		Email:     u.Email,
		CreatedAt: u.CreatedAt,
	}, nil
}

func (e *enterpriseRepo) GetModelCredentialJobAuditContexts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*biz.ModelCredentialJobAuditContext, error) {
	jobs, err := e.data.enterpriseClient.ModelCredentialJob.Query().
		Where(modelcredentialjob.IDIn(ids...)).
		Select(modelcredentialjob.FieldID, modelcredentialjob.FieldOperation, modelcredentialjob.FieldPluginID,
			modelcredentialjob.FieldPluginVersion, modelcredentialjob.FieldTotal).
		All(ctx)
	if err != nil {
		return nil, err
	}
	contexts := make(map[uuid.UUID]*biz.ModelCredentialJobAuditContext, len(jobs))
	for _, job := range jobs {
		contexts[job.ID] = &biz.ModelCredentialJobAuditContext{
			Operation: job.Operation, PluginID: job.PluginID, PluginVersion: job.PluginVersion,
			Total: job.Total, WorkspaceIDs: []uuid.UUID{}, Counts: make(map[string]int),
		}
	}
	var items []struct {
		JobID       uuid.UUID `json:"job_id"`
		WorkspaceID uuid.UUID `json:"workspace_id"`
		Status      string
		Count       int
	}
	err = e.data.enterpriseClient.ModelCredentialJobItem.Query().
		Where(modelcredentialjobitem.JobIDIn(ids...)).
		GroupBy(modelcredentialjobitem.FieldJobID, modelcredentialjobitem.FieldWorkspaceID, modelcredentialjobitem.FieldStatus).
		Aggregate(ent.Count()).Scan(ctx, &items)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if summary := contexts[item.JobID]; summary != nil {
			summary.WorkspaceIDs = append(summary.WorkspaceIDs, item.WorkspaceID)
			summary.Counts[item.Status] += item.Count
		}
	}
	for _, summary := range contexts {
		slices.SortFunc(summary.WorkspaceIDs, func(a, b uuid.UUID) int {
			return bytes.Compare(a[:], b[:])
		})
		summary.WorkspaceIDs = slices.Compact(summary.WorkspaceIDs)
	}
	return contexts, nil
}

func NewEnterpriseRepo(data *Data, logger *slog.Logger) biz.EnterpriseRepo {
	return &enterpriseRepo{data: data, logger: logger}
}

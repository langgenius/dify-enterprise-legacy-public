package quota

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegrouptokenusage"
	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
)

// Repo provides access to token usage storage.
type Repo interface {
	GetByGroupID(ctx context.Context, groupID string) ([]*rg.TokenUsage, error)
	UpsertDelta(ctx context.Context, groupID string, appID string, delta int64) error
	DeleteByGroupID(ctx context.Context, groupID string) error
	DeleteByGroupAndApp(ctx context.Context, groupID string, appID string) error
	ResetByGroupID(ctx context.Context, groupID string) error
	// GetTotalsByGroupIDs returns total token count per group ID.
	GetTotalsByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int64, error)
	// GetTotalsByAppIDs returns token count per app ID for a given group.
	GetTotalsByAppIDs(ctx context.Context, groupID string, appIDs []string) (map[string]int64, error)
}

type repo struct {
	client *enterprise_ent.Client
	logger *slog.Logger
}

func NewRepo(enterpriseClient data.EnterpriseClient, logger *slog.Logger) Repo {
	return &repo{
		client: enterpriseClient,
		logger: logger,
	}
}

func (r *repo) GetByGroupID(ctx context.Context, groupID string) ([]*rg.TokenUsage, error) {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	rows, err := r.client.ResourceGroupTokenUsage.Query().
		Where(resourcegrouptokenusage.ResourceGroupID(gid)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	usages := make([]*rg.TokenUsage, len(rows))
	for i, row := range rows {
		usages[i] = &rg.TokenUsage{
			ResourceGroupID: row.ResourceGroupID.String(),
			AppID:           row.AppID.String(),
			TokenCount:      row.TokenCount,
			UpdatedAt:       row.UpdatedAt,
		}
	}
	return usages, nil
}

func (r *repo) UpsertDelta(ctx context.Context, groupID string, appID string, delta int64) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	aid, err := uuid.Parse(appID)
	if err != nil {
		return rg.ErrInvalidID
	}
	return r.client.ResourceGroupTokenUsage.Create().
		SetResourceGroupID(gid).
		SetAppID(aid).
		SetTokenCount(delta).
		OnConflictColumns(resourcegrouptokenusage.FieldResourceGroupID, resourcegrouptokenusage.FieldAppID).
		AddTokenCount(delta).
		Exec(ctx)
}

func (r *repo) DeleteByGroupID(ctx context.Context, groupID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	_, err = r.client.ResourceGroupTokenUsage.Delete().
		Where(resourcegrouptokenusage.ResourceGroupID(gid)).
		Exec(ctx)
	return err
}

func (r *repo) DeleteByGroupAndApp(ctx context.Context, groupID string, appID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	aid, err := uuid.Parse(appID)
	if err != nil {
		return rg.ErrInvalidID
	}
	_, err = r.client.ResourceGroupTokenUsage.Delete().
		Where(
			resourcegrouptokenusage.ResourceGroupID(gid),
			resourcegrouptokenusage.AppID(aid),
		).Exec(ctx)
	return err
}

func (r *repo) ResetByGroupID(ctx context.Context, groupID string) error {
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return rg.ErrInvalidID
	}
	_, err = r.client.ResourceGroupTokenUsage.Update().
		Where(resourcegrouptokenusage.ResourceGroupID(gid)).
		SetTokenCount(0).
		Save(ctx)
	return err
}

func (r *repo) GetTotalsByGroupIDs(ctx context.Context, groupIDs []string) (map[string]int64, error) {
	if len(groupIDs) == 0 {
		return map[string]int64{}, nil
	}
	gidUUIDs := make([]uuid.UUID, 0, len(groupIDs))
	for _, id := range groupIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		gidUUIDs = append(gidUUIDs, uid)
	}
	if len(gidUUIDs) == 0 {
		return map[string]int64{}, nil
	}
	var results []struct {
		ResourceGroupID uuid.UUID `json:"resource_group_id"`
		Sum             int64     `json:"sum"`
	}
	err := r.client.ResourceGroupTokenUsage.Query().
		Where(resourcegrouptokenusage.ResourceGroupIDIn(gidUUIDs...)).
		GroupBy(resourcegrouptokenusage.FieldResourceGroupID).
		Aggregate(enterprise_ent.Sum(resourcegrouptokenusage.FieldTokenCount)).
		Scan(ctx, &results)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(results))
	for _, r := range results {
		out[r.ResourceGroupID.String()] = r.Sum
	}
	return out, nil
}

func (r *repo) GetTotalsByAppIDs(ctx context.Context, groupID string, appIDs []string) (map[string]int64, error) {
	if len(appIDs) == 0 {
		return map[string]int64{}, nil
	}
	gid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, rg.ErrInvalidID
	}
	aidUUIDs := make([]uuid.UUID, 0, len(appIDs))
	for _, id := range appIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			continue
		}
		aidUUIDs = append(aidUUIDs, uid)
	}
	rows, err := r.client.ResourceGroupTokenUsage.Query().
		Where(
			resourcegrouptokenusage.ResourceGroupID(gid),
			resourcegrouptokenusage.AppIDIn(aidUUIDs...),
		).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(appIDs))
	for _, row := range rows {
		out[row.AppID.String()] = row.TokenCount
	}
	return out, nil
}

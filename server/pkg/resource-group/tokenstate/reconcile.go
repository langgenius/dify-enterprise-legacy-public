package tokenstate

import (
	"context"
	"time"

	"github.com/google/uuid"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegroup"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/resourcegrouptokenusage"
)

type groupRow struct {
	ID                  uuid.UUID  `json:"id,omitempty"`
	Enabled             bool       `json:"enabled,omitempty"`
	TokenQuota          int64      `json:"token_quota,omitempty"`
	TokenLimitReachedAt *time.Time `json:"token_limit_reached_at,omitempty"`
}

type tokenTotalRow struct {
	ResourceGroupID uuid.UUID `json:"resource_group_id,omitempty"`
	Sum             int64     `json:"sum,omitempty"`
}

func ReconcileByGroupID(ctx context.Context, client *enterprise_ent.Client, groupID string) (*time.Time, error) {
	uid, err := uuid.Parse(groupID)
	if err != nil {
		return nil, err
	}
	return ReconcileByUUID(ctx, client, uid)
}

func ReconcileByUUID(ctx context.Context, client *enterprise_ent.Client, groupID uuid.UUID) (*time.Time, error) {
	var rows []groupRow
	err := client.ResourceGroup.Query().
		Where(resourcegroup.ID(groupID)).
		Select(resourcegroup.FieldID, resourcegroup.FieldEnabled, resourcegroup.FieldTokenQuota, resourcegroup.FieldTokenLimitReachedAt).
		Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	group := rows[0]
	currentTotal, err := totalTokensByGroup(ctx, client, groupID)
	if err != nil {
		return nil, err
	}
	desired := desiredReachedAt(group.Enabled, group.TokenQuota, currentTotal, group.TokenLimitReachedAt, time.Now().UTC())
	if sameTimePtr(group.TokenLimitReachedAt, desired) {
		return desired, nil
	}
	if err := updateTokenLimitReachedAt(ctx, client, groupID, desired); err != nil {
		return nil, err
	}
	return desired, nil
}

func desiredReachedAt(enabled bool, quota int64, total int64, current *time.Time, now time.Time) *time.Time {
	if !enabled || quota <= 0 {
		return nil
	}
	if total >= quota {
		if current != nil {
			return current
		}
		return &now
	}
	return nil
}

func totalTokensByGroup(ctx context.Context, client *enterprise_ent.Client, groupID uuid.UUID) (int64, error) {
	var rows []tokenTotalRow
	err := client.ResourceGroupTokenUsage.Query().
		Where(resourcegrouptokenusage.ResourceGroupID(groupID)).
		GroupBy(resourcegrouptokenusage.FieldResourceGroupID).
		Aggregate(enterprise_ent.Sum(resourcegrouptokenusage.FieldTokenCount)).
		Scan(ctx, &rows)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0].Sum, nil
}

func updateTokenLimitReachedAt(ctx context.Context, client *enterprise_ent.Client, groupID uuid.UUID, t *time.Time) error {
	q := client.ResourceGroup.UpdateOneID(groupID)
	if t == nil {
		q = q.ClearTokenLimitReachedAt()
	} else {
		q = q.SetTokenLimitReachedAt(*t)
	}
	return q.Exec(ctx)
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

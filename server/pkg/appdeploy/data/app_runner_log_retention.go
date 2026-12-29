package data

import (
	"context"
	"fmt"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/apprunnerlog"
)

type appRunnerLogRetentionRepo struct {
	enterpriseClient *ent.Client
}

func NewAppRunnerLogRetentionRepo(
	enterpriseClient basedata.EnterpriseClient,
) biz.AppRunnerLogRetentionRepo {
	return &appRunnerLogRetentionRepo{enterpriseClient: (*ent.Client)(enterpriseClient)}
}

func (r *appRunnerLogRetentionRepo) DeleteExpiredBatch(
	ctx context.Context,
	cutoff time.Time,
	limit int,
) (int, error) {
	if limit <= 0 {
		return 0, biz.ErrInvalidArgument
	}
	ids, err := r.enterpriseClient.AppRunnerLog.Query().
		Where(apprunnerlog.CreatedAtLT(cutoff.UTC())).
		Order(ent.Asc(apprunnerlog.FieldCreatedAt), ent.Asc(apprunnerlog.FieldID)).
		Limit(limit).
		IDs(ctx)
	if err != nil {
		return 0, fmt.Errorf("select expired app runner logs: %w", err)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	deleted, err := r.enterpriseClient.AppRunnerLog.Delete().
		Where(apprunnerlog.IDIn(ids...)).
		Exec(ctx)
	if err != nil {
		return 0, fmt.Errorf("delete expired app runner logs: %w", err)
	}
	return deleted, nil
}

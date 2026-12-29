package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entenvironment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
)

func bumpAssignmentRevision(ctx context.Context, client *enterprise_ent.Client, environmentID uuid.UUID) error {
	n, err := client.Environment.Update().
		Where(entenvironment.ID(environmentID)).
		AddAssignmentRevision(1).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("bump environment assignment revision: %w", err)
	}
	if n == 0 {
		return biz.ErrEnvironmentNotFound
	}
	return nil
}

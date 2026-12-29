package bootstrap

import (
	"context"
	"fmt"

	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entguard "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentmutationguard"
)

// EnvironmentMutationGuardID identifies the singleton capacity-mutation lock row.
const EnvironmentMutationGuardID = 1

func Ensure(ctx context.Context, client *enterprise_ent.Client) error {
	err := client.EnvironmentMutationGuard.Create().
		SetID(EnvironmentMutationGuardID).
		OnConflictColumns(entguard.FieldID).
		Ignore().
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("bootstrap environment mutation guard: %w", err)
	}
	return nil
}

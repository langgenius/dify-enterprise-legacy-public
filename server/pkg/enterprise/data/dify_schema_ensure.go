package data

import (
	"context"
	"fmt"

	sqlschema "entgo.io/ent/dialect/sql/schema"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	dify_migrate "github.com/langgenius/dify-enterprise/pkg/data/dify/ent/migrate"
)

func ensureDifyTables(client *dify_ent.Client) error {
	if client == nil {
		return fmt.Errorf("dify client is nil")
	}
	if err := ensureDifyAccountFilterStagingTable(client); err != nil {
		return err
	}
	return nil
}

func ensureDifyAccountFilterStagingTable(client *dify_ent.Client) error {
	if err := dify_migrate.Create(context.Background(), client.Schema, []*sqlschema.Table{
		dify_migrate.EnterpriseAccountFilterStagingTable,
	}); err != nil {
		return fmt.Errorf("failed creating dify ensured tables: %w", err)
	}
	return nil
}

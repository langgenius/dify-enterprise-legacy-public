package testdb

import (
	"math"
	"testing"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/schema"
	"entgo.io/ent/schema/field"
	"github.com/stretchr/testify/require"

	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difybuiltintoolprovider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyprovidercredential"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/migrate"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/provider"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/providermodelcredential"
)

// NewDifyCredentialClient provides the Dify-owned tables used by credential projection tests.
// Dify's Alembic migrations create these tables in production.
func NewDifyCredentialClient(t testing.TB) *difyent.Client {
	t.Helper()
	ds := New(t)
	db, err := OpenSQL(ds)
	require.NoError(t, err)
	client := difyent.NewClient(difyent.Driver(entsql.OpenDB(string(ds.GetDriver()), db)))
	t.Cleanup(func() { require.NoError(t, client.Close()) })

	table := func(name string, columns ...*schema.Column) *schema.Table {
		result := schema.NewTable(name).
			AddPrimary(&schema.Column{Name: "id", Type: field.TypeUUID}).
			AddColumn(&schema.Column{Name: "created_at", Type: field.TypeTime}).
			AddColumn(&schema.Column{Name: "updated_at", Type: field.TypeTime})
		for _, column := range columns {
			result.AddColumn(column)
		}
		return result
	}
	tables := []*schema.Table{
		table(difybuiltintoolprovider.Table,
			&schema.Column{Name: "tenant_id", Type: field.TypeUUID, Nullable: true},
			&schema.Column{Name: "user_id", Type: field.TypeUUID},
			&schema.Column{Name: "provider", Type: field.TypeString, Size: 256},
			&schema.Column{Name: "name", Type: field.TypeString, Size: 256},
			&schema.Column{Name: "encrypted_credentials", Type: field.TypeString, Size: math.MaxInt32, Nullable: true},
			&schema.Column{Name: "credential_type", Type: field.TypeString, Size: 32},
			&schema.Column{Name: "is_default", Type: field.TypeBool},
			&schema.Column{Name: "expires_at", Type: field.TypeInt64},
			&schema.Column{Name: "visibility", Type: field.TypeString, Size: 40, Default: "all_team_members"},
		).AddIndex("unique_builtin_tool_provider", true, []string{"tenant_id", "provider", "name"}),
		table(difyprovidercredential.Table,
			&schema.Column{Name: "tenant_id", Type: field.TypeUUID},
			&schema.Column{Name: "provider_name", Type: field.TypeString, Size: 255},
			&schema.Column{Name: "credential_name", Type: field.TypeString, Size: 255},
			&schema.Column{Name: "encrypted_config", Type: field.TypeString, Size: math.MaxInt32},
			&schema.Column{Name: "user_id", Type: field.TypeUUID, Nullable: true},
			&schema.Column{Name: "visibility", Type: field.TypeString, Size: 40, Default: "all_team_members"},
		),
		table(providermodelcredential.Table,
			&schema.Column{Name: "tenant_id", Type: field.TypeUUID},
			&schema.Column{Name: "provider_name", Type: field.TypeString, Size: 255},
			&schema.Column{Name: "model_name", Type: field.TypeString, Size: 255},
			&schema.Column{Name: "model_type", Type: field.TypeString, Size: 40},
			&schema.Column{Name: "credential_name", Type: field.TypeString, Size: 255},
			&schema.Column{Name: "encrypted_config", Type: field.TypeString, Size: math.MaxInt32},
		),
		table(provider.Table,
			&schema.Column{Name: "tenant_id", Type: field.TypeUUID},
			&schema.Column{Name: "provider_name", Type: field.TypeString, Size: 255},
			&schema.Column{Name: "provider_type", Type: field.TypeString, Size: 40},
			&schema.Column{Name: "is_valid", Type: field.TypeBool},
			&schema.Column{Name: "quota_type", Type: field.TypeString, Size: 40, Nullable: true, Default: ""},
			&schema.Column{Name: "credential_id", Type: field.TypeUUID, Nullable: true},
		).AddIndex("unique_provider_name_type_quota", true, []string{"tenant_id", "provider_name", "provider_type", "quota_type"}),
	}
	require.NoError(t, migrate.Create(t.Context(), client.Schema, tables))
	return client
}

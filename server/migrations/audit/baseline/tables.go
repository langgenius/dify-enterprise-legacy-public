// Frozen baseline copied from Ent. Do not regenerate after release.

package baseline

import (
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/dialect/sql/schema"
	"entgo.io/ent/schema/field"
)

var (
	// AuditLogsColumns holds the columns for the "audit_logs" table.
	AuditLogsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "operator_id", Type: field.TypeUUID},
		{Name: "operator_name", Type: field.TypeString, Nullable: true},
		{Name: "operator_type", Type: field.TypeInt32, Nullable: true},
		{Name: "workspace_id", Type: field.TypeUUID, Nullable: true},
		{Name: "workspace_name", Type: field.TypeString, Nullable: true},
		{Name: "resource_type", Type: field.TypeInt32, Nullable: true},
		{Name: "operation_type", Type: field.TypeInt32, Nullable: true},
		{Name: "resource_id", Type: field.TypeUUID, Nullable: true},
		{Name: "resource_name", Type: field.TypeString, Nullable: true},
		{Name: "parent_resource_id", Type: field.TypeUUID, Nullable: true},
		{Name: "parent_resource_name", Type: field.TypeString, Nullable: true},
		{Name: "ip_address", Type: field.TypeString, Nullable: true},
		{Name: "extras", Type: field.TypeJSON, Nullable: true},
		{Name: "operated_at", Type: field.TypeTime, Nullable: true},
		{Name: "created_at", Type: field.TypeTime},
	}
	// AuditLogsTable holds the schema information for the "audit_logs" table.
	AuditLogsTable = &schema.Table{
		Name:       "audit_logs",
		Columns:    AuditLogsColumns,
		PrimaryKey: []*schema.Column{AuditLogsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "auditlog_operated_at_id",
				Unique:  false,
				Columns: []*schema.Column{AuditLogsColumns[14], AuditLogsColumns[0]},
			},
		},
	}
	// AuditOssMetadataColumns holds the columns for the "audit_oss_metadata" table.
	AuditOssMetadataColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString},
		{Name: "rows", Type: field.TypeInt},
		{Name: "from", Type: field.TypeTime},
		{Name: "to", Type: field.TypeTime},
		{Name: "created_at", Type: field.TypeTime},
	}
	// AuditOssMetadataTable holds the schema information for the "audit_oss_metadata" table.
	AuditOssMetadataTable = &schema.Table{
		Name:       "audit_oss_metadata",
		Columns:    AuditOssMetadataColumns,
		PrimaryKey: []*schema.Column{AuditOssMetadataColumns[0]},
	}
	// AuditResourceLookupsColumns holds the columns for the "audit_resource_lookups" table.
	AuditResourceLookupsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "subject_id", Type: field.TypeString},
		{Name: "subject_name", Type: field.TypeString},
		{Name: "tenant_id", Type: field.TypeString, Nullable: true},
		{Name: "tenant_name", Type: field.TypeString, Nullable: true},
		{Name: "parent_id", Type: field.TypeString, Nullable: true},
		{Name: "parent_name", Type: field.TypeString, Nullable: true},
		{Name: "scope", Type: field.TypeString},
		{Name: "created_at", Type: field.TypeTime},
	}
	// AuditResourceLookupsTable holds the schema information for the "audit_resource_lookups" table.
	AuditResourceLookupsTable = &schema.Table{
		Name:       "audit_resource_lookups",
		Columns:    AuditResourceLookupsColumns,
		PrimaryKey: []*schema.Column{AuditResourceLookupsColumns[0]},
	}
	// SysSettingsColumns holds the columns for the "sys_settings" table.
	SysSettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "key", Type: field.TypeString},
		{Name: "value", Type: field.TypeString, Size: 2147483647},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// SysSettingsTable holds the schema information for the "sys_settings" table.
	SysSettingsTable = &schema.Table{
		Name:       "sys_settings",
		Columns:    SysSettingsColumns,
		PrimaryKey: []*schema.Column{SysSettingsColumns[0]},
	}
	// Tables holds all the tables in the schema.
	Tables = []*schema.Table{
		AuditLogsTable,
		AuditOssMetadataTable,
		AuditResourceLookupsTable,
		SysSettingsTable,
	}
)

func init() {
	AuditLogsTable.Annotation = &entsql.Annotation{
		Table: "audit_logs",
	}
	AuditOssMetadataTable.Annotation = &entsql.Annotation{
		Table: "audit_oss_metadata",
	}
	AuditResourceLookupsTable.Annotation = &entsql.Annotation{
		Table: "audit_resource_lookups",
	}
	SysSettingsTable.Annotation = &entsql.Annotation{
		Table: "sys_settings",
	}
}

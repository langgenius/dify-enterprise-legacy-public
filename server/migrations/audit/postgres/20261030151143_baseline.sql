-- Create "audit_logs" table
CREATE TABLE "audit_logs" ("id" uuid NOT NULL, "operator_id" uuid NOT NULL, "operator_name" character varying NULL, "operator_type" integer NULL, "workspace_id" uuid NULL, "workspace_name" character varying NULL, "resource_type" integer NULL, "operation_type" integer NULL, "resource_id" uuid NULL, "resource_name" character varying NULL, "parent_resource_id" uuid NULL, "parent_resource_name" character varying NULL, "ip_address" character varying NULL, "extras" jsonb NULL, "operated_at" timestamptz NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "auditlog_operated_at_id" to table: "audit_logs"
CREATE INDEX "auditlog_operated_at_id" ON "audit_logs" ("operated_at", "id");
-- Create "audit_oss_metadata" table
CREATE TABLE "audit_oss_metadata" ("id" uuid NOT NULL, "name" character varying NOT NULL, "rows" bigint NOT NULL, "from" timestamptz NOT NULL, "to" timestamptz NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "audit_resource_lookups" table
CREATE TABLE "audit_resource_lookups" ("id" uuid NOT NULL, "subject_id" character varying NOT NULL, "subject_name" character varying NOT NULL, "tenant_id" character varying NULL, "tenant_name" character varying NULL, "parent_id" character varying NULL, "parent_name" character varying NULL, "scope" character varying NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "sys_settings" table
CREATE TABLE "sys_settings" ("id" uuid NOT NULL, "key" character varying NOT NULL, "value" text NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));

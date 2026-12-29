-- Create "member_group_closures" table
CREATE TABLE "member_group_closures" ("id" uuid NOT NULL, "ancestor_group_id" uuid NOT NULL, "descendant_group_id" uuid NOT NULL, "depth" bigint NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "app_deploy_artifacts" table
CREATE TABLE "app_deploy_artifacts" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "kind" character varying NOT NULL, "dsl" bytea NOT NULL, "dsl_hash" character varying NOT NULL, "env_vars" jsonb NOT NULL, "credentials" jsonb NOT NULL, "workflow_templates" jsonb NULL, "workflow_call_sites" jsonb NULL, "digest" character varying NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "deploymentartifact_tenant_id_app_id_digest" to table: "app_deploy_artifacts"
CREATE UNIQUE INDEX "deploymentartifact_tenant_id_app_id_digest" ON "app_deploy_artifacts" ("tenant_id", "app_id", "digest");
-- Create "app_sso_settings" table
CREATE TABLE "app_sso_settings" ("id" uuid NOT NULL, "app_id" uuid NOT NULL, "web_sso_enabled" boolean NOT NULL, "last_updated_by" uuid NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "mfa_backup_codes" table
CREATE TABLE "mfa_backup_codes" ("id" uuid NOT NULL, "code" character varying NOT NULL, "used" boolean NOT NULL, "created_at" timestamptz NOT NULL, "used_at" timestamptz NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"));
-- Create "enterprise_buckets" table
CREATE TABLE "enterprise_buckets" ("id" uuid NOT NULL, "name" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "bucket_name" to table: "enterprise_buckets"
CREATE UNIQUE INDEX "bucket_name" ON "enterprise_buckets" ("name");
-- Create "app_deploy_chat_messages" table
CREATE TABLE "app_deploy_chat_messages" ("id" uuid NOT NULL, "conversation_id" uuid NOT NULL, "parent_message_id" uuid NULL, "dialogue_count" bigint NOT NULL DEFAULT 1, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "query" text NOT NULL DEFAULT '', "inputs" jsonb NOT NULL, "answer" text NOT NULL DEFAULT '', "status" character varying NOT NULL DEFAULT 'created', "error" text NULL, "total_tokens" bigint NOT NULL DEFAULT 0, "usage" jsonb NULL, "message_metadata" jsonb NULL, "files" jsonb NULL, "task_id" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "chatmessage_conversation_id_created_at_id" to table: "app_deploy_chat_messages"
CREATE INDEX "chatmessage_conversation_id_created_at_id" ON "app_deploy_chat_messages" ("conversation_id", "created_at", "id");
-- Create index "chatmessage_environment_id" to table: "app_deploy_chat_messages"
CREATE INDEX "chatmessage_environment_id" ON "app_deploy_chat_messages" ("environment_id");
-- Create index "chatmessage_environment_id_task_id" to table: "app_deploy_chat_messages"
CREATE UNIQUE INDEX "chatmessage_environment_id_task_id" ON "app_deploy_chat_messages" ("environment_id", "task_id");
-- Create index "chatmessage_tenant_id_created_at" to table: "app_deploy_chat_messages"
CREATE INDEX "chatmessage_tenant_id_created_at" ON "app_deploy_chat_messages" ("tenant_id", "created_at");
-- Create "app_deploy_conversations" table
CREATE TABLE "app_deploy_conversations" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "deployment_id" uuid NOT NULL, "name" character varying NOT NULL DEFAULT '', "introduction" text NOT NULL DEFAULT '', "inputs" jsonb NOT NULL, "from_end_user_id" character varying NOT NULL, "from_subject_type" character varying NOT NULL, "from_channel" character varying NOT NULL, "dialogue_count" bigint NOT NULL DEFAULT 0, "is_deleted" boolean NOT NULL DEFAULT false, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "conversation_environment_id" to table: "app_deploy_conversations"
CREATE INDEX "conversation_environment_id" ON "app_deploy_conversations" ("environment_id");
-- Create index "conversation_tenant_id_app_id__259cfd51d516d0078a88a3d7cc6a4e40" to table: "app_deploy_conversations"
CREATE INDEX "conversation_tenant_id_app_id__259cfd51d516d0078a88a3d7cc6a4e40" ON "app_deploy_conversations" ("tenant_id", "app_id", "environment_id", "from_end_user_id", "updated_at");
-- Create "app_deploy_conversation_variables" table
CREATE TABLE "app_deploy_conversation_variables" ("id" uuid NOT NULL, "conversation_id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "name" character varying NOT NULL, "value_type" character varying NOT NULL, "data" text NOT NULL, "description" text NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "conversationvariable_conversation_id_name" to table: "app_deploy_conversation_variables"
CREATE UNIQUE INDEX "conversationvariable_conversation_id_name" ON "app_deploy_conversation_variables" ("conversation_id", "name");
-- Create index "conversationvariable_environment_id_app_id" to table: "app_deploy_conversation_variables"
CREATE INDEX "conversationvariable_environment_id_app_id" ON "app_deploy_conversation_variables" ("environment_id", "app_id");
-- Create index "conversationvariable_tenant_id_app_id" to table: "app_deploy_conversation_variables"
CREATE INDEX "conversationvariable_tenant_id_app_id" ON "app_deploy_conversation_variables" ("tenant_id", "app_id");
-- Create "workspace_permissions" table
CREATE TABLE "workspace_permissions" ("id" uuid NOT NULL, "workspace_id" uuid NOT NULL, "allow_member_invite" boolean NOT NULL DEFAULT true, "allow_owner_transfer" boolean NOT NULL DEFAULT true, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "workspace_permissions_workspace_id_key" to table: "workspace_permissions"
CREATE UNIQUE INDEX "workspace_permissions_workspace_id_key" ON "workspace_permissions" ("workspace_id");
-- Create "credential_policies" table
CREATE TABLE "credential_policies" ("id" uuid NOT NULL, "allow_tools_use_custom_token" boolean NOT NULL, "except_tool_plugins" jsonb NULL, "allow_models_use_custom_token" boolean NOT NULL, "except_model_plugins" jsonb NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "web_app_settings" table
CREATE TABLE "web_app_settings" ("id" uuid NOT NULL, "app_id" uuid NOT NULL, "app_code" character varying NOT NULL, "access_mode" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "web_app_settings_app_id_key" to table: "web_app_settings"
CREATE UNIQUE INDEX "web_app_settings_app_id_key" ON "web_app_settings" ("app_id");
-- Create "app_deploy_deployments" table
CREATE TABLE "app_deploy_deployments" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "serving_revision_id" uuid NULL, "candidate_revision_id" uuid NULL, "admission" character varying NOT NULL, "generation" bigint NOT NULL, "serving_assignment_revision" bigint NOT NULL DEFAULT 0, "isolated_cpu" bigint NOT NULL, "max_memory_mib" bigint NULL, "serving_report_revision_id" uuid NULL, "serving_report_residency" character varying NULL, "serving_report_failure_stage" character varying NULL, "serving_report_message" character varying NULL, "serving_reported_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "deployment_environment_id_isolated_cpu" to table: "app_deploy_deployments"
CREATE INDEX "deployment_environment_id_isolated_cpu" ON "app_deploy_deployments" ("environment_id", "isolated_cpu");
-- Create index "deployment_tenant_id_app_id_environment_id" to table: "app_deploy_deployments"
CREATE UNIQUE INDEX "deployment_tenant_id_app_id_environment_id" ON "app_deploy_deployments" ("tenant_id", "app_id", "environment_id");
-- Create "member_group_joins" table
CREATE TABLE "member_group_joins" ("id" uuid NOT NULL, "member_group_id" uuid NOT NULL, "account_id" uuid NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "membergroupjoin_account_id" to table: "member_group_joins"
CREATE INDEX "membergroupjoin_account_id" ON "member_group_joins" ("account_id");
-- Create index "membergroupjoin_member_group_id" to table: "member_group_joins"
CREATE INDEX "membergroupjoin_member_group_id" ON "member_group_joins" ("member_group_id");
-- Create index "membergroupjoin_member_group_id_account_id" to table: "member_group_joins"
CREATE INDEX "membergroupjoin_member_group_id_account_id" ON "member_group_joins" ("member_group_id", "account_id");
-- Create "app_deploy_operations" table
CREATE TABLE "app_deploy_operations" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "tenant_name" character varying NOT NULL, "operator_type" character varying NOT NULL, "operator_id" uuid NULL, "operator_name" character varying NULL, "app_id" uuid NOT NULL, "app_name" character varying NOT NULL, "environment_id" uuid NOT NULL, "environment_name" character varying NULL, "source_version_id" uuid NOT NULL, "source_version" character varying NULL, "source_version_name" character varying NULL, "source_version_number" integer NULL, "source_dsl_hash" character varying NULL, "operation_type" character varying NOT NULL, "status" character varying NOT NULL, "failure_code" character varying NULL, "failure_message" character varying NULL, "requested_at" timestamptz NOT NULL, "started_at" timestamptz NULL, "finalized_at" timestamptz NULL, PRIMARY KEY ("id"));
-- Create index "deploymentoperation_app_id_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_app_id_requested_at_id" ON "app_deploy_operations" ("app_id", "requested_at", "id");
-- Create index "deploymentoperation_environment_id_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_environment_id_requested_at_id" ON "app_deploy_operations" ("environment_id", "requested_at", "id");
-- Create index "deploymentoperation_operator_id_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_operator_id_requested_at_id" ON "app_deploy_operations" ("operator_id", "requested_at", "id");
-- Create index "deploymentoperation_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_requested_at_id" ON "app_deploy_operations" ("requested_at", "id");
-- Create index "deploymentoperation_status_failure_code_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_status_failure_code_requested_at_id" ON "app_deploy_operations" ("status", "failure_code", "requested_at", "id");
-- Create index "deploymentoperation_status_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_status_requested_at_id" ON "app_deploy_operations" ("status", "requested_at", "id");
-- Create index "deploymentoperation_status_started_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_status_started_at_id" ON "app_deploy_operations" ("status", "started_at", "id");
-- Create index "deploymentoperation_tenant_id__9fbd48568d816d07c67fd0b5f4f844af" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_tenant_id__9fbd48568d816d07c67fd0b5f4f844af" ON "app_deploy_operations" ("tenant_id", "app_id", "environment_id", "requested_at", "id");
-- Create index "deploymentoperation_tenant_id_requested_at_id" to table: "app_deploy_operations"
CREATE INDEX "deploymentoperation_tenant_id_requested_at_id" ON "app_deploy_operations" ("tenant_id", "requested_at", "id");
-- Create "app_deploy_revisions" table
CREATE TABLE "app_deploy_revisions" ("id" uuid NOT NULL, "deployment_id" uuid NOT NULL, "operation_id" uuid NOT NULL, "status" character varying NOT NULL, "artifact_id" uuid NULL, "source_version_id" uuid NULL, "kind" character varying NULL, "memory_message_limit" bigint NULL, "file_policy" jsonb NULL, "serving_generation" bigint NULL, "created_at" timestamptz NOT NULL, "finalized_at" timestamptz NULL, PRIMARY KEY ("id"));
-- Create index "deploymentrevision_deployment_id_created_at_id" to table: "app_deploy_revisions"
CREATE INDEX "deploymentrevision_deployment_id_created_at_id" ON "app_deploy_revisions" ("deployment_id", "created_at", "id");
-- Create index "deploymentrevision_operation_id" to table: "app_deploy_revisions"
CREATE UNIQUE INDEX "deploymentrevision_operation_id" ON "app_deploy_revisions" ("operation_id");
-- Create index "deploymentrevision_status_created_at_id" to table: "app_deploy_revisions"
CREATE INDEX "deploymentrevision_status_created_at_id" ON "app_deploy_revisions" ("status", "created_at", "id");
-- Create "licenses" table
CREATE TABLE "licenses" ("id" bigint NOT NULL, "cluster_id" character varying NULL, "license" character varying NOT NULL, PRIMARY KEY ("id"));
-- Create index "licenses_cluster_id_key" to table: "licenses"
CREATE UNIQUE INDEX "licenses_cluster_id_key" ON "licenses" ("cluster_id");
-- Create "app_deploy_environments" table
CREATE TABLE "app_deploy_environments" ("id" uuid NOT NULL, "name" character varying NOT NULL, "description" text NULL, "mode" character varying NOT NULL, "backend" character varying NOT NULL, "namespace" character varying NULL, "cpu_pool" bigint NOT NULL DEFAULT 1000, "max_memory_mib" bigint NULL, "status" character varying NOT NULL, "status_message" text NULL, "last_error" jsonb NULL, "assignment_revision" bigint NOT NULL DEFAULT 1, "version" bigint NOT NULL DEFAULT 1, "created_by" uuid NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "environment_name" to table: "app_deploy_environments"
CREATE UNIQUE INDEX "environment_name" ON "app_deploy_environments" ("name");
-- Create index "environment_status_updated_at" to table: "app_deploy_environments"
CREATE INDEX "environment_status_updated_at" ON "app_deploy_environments" ("status", "updated_at");
-- Create "app_deploy_environment_api_settings" table
CREATE TABLE "app_deploy_environment_api_settings" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "enabled" boolean NOT NULL DEFAULT false, "generation" bigint NOT NULL DEFAULT 0, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "environmentapisetting_tenant_id_app_id_environment_id" to table: "app_deploy_environment_api_settings"
CREATE UNIQUE INDEX "environmentapisetting_tenant_id_app_id_environment_id" ON "app_deploy_environment_api_settings" ("tenant_id", "app_id", "environment_id");
-- Create "app_deploy_environment_mutation_guards" table
CREATE TABLE "app_deploy_environment_mutation_guards" ("id" bigint NOT NULL GENERATED BY DEFAULT AS IDENTITY, PRIMARY KEY ("id"));
-- Create "environment_web_app_acls" table
CREATE TABLE "environment_web_app_acls" ("id" uuid NOT NULL, "web_app_setting_id" uuid NOT NULL, "subject_type" character varying NOT NULL, "subject_id" uuid NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "environmentwebappacl_web_app_setting_id" to table: "environment_web_app_acls"
CREATE INDEX "environmentwebappacl_web_app_setting_id" ON "environment_web_app_acls" ("web_app_setting_id");
-- Create index "environmentwebappacl_web_app_setting_id_subject_type_subject_id" to table: "environment_web_app_acls"
CREATE UNIQUE INDEX "environmentwebappacl_web_app_setting_id_subject_type_subject_id" ON "environment_web_app_acls" ("web_app_setting_id", "subject_type", "subject_id");
-- Create "app_deploy_environment_web_app_settings" table
CREATE TABLE "app_deploy_environment_web_app_settings" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "app_code" character varying NOT NULL, "enabled" boolean NOT NULL DEFAULT false, "access_mode" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "app_deploy_environment_web_app_settings_app_code_key" to table: "app_deploy_environment_web_app_settings"
CREATE UNIQUE INDEX "app_deploy_environment_web_app_settings_app_code_key" ON "app_deploy_environment_web_app_settings" ("app_code");
-- Create index "environmentwebappsetting_tenant_id_app_id_environment_id" to table: "app_deploy_environment_web_app_settings"
CREATE UNIQUE INDEX "environmentwebappsetting_tenant_id_app_id_environment_id" ON "app_deploy_environment_web_app_settings" ("tenant_id", "app_id", "environment_id");
-- Create "member_groups" table
CREATE TABLE "member_groups" ("id" uuid NOT NULL, "name" character varying NOT NULL, "sort_order" bigint NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "membergroup_name" to table: "member_groups"
CREATE INDEX "membergroup_name" ON "member_groups" ("name");
-- Create index "membergroup_sort_order" to table: "member_groups"
CREATE INDEX "membergroup_sort_order" ON "member_groups" ("sort_order");
-- Create "app_deploy_runner_logs" table
CREATE TABLE "app_deploy_runner_logs" ("id" uuid NOT NULL, "timestamp" timestamptz NOT NULL, "trace_id" character varying NOT NULL DEFAULT '', "workflow_status" character varying NOT NULL DEFAULT '', "workflow_duration_seconds" double precision NOT NULL DEFAULT 0, "workflow_total_tokens" bigint NOT NULL DEFAULT 0, "app_id" uuid NOT NULL, "tenant_id" character varying NOT NULL DEFAULT '', "environment_id" character varying NOT NULL DEFAULT '', "deployment_id" character varying NOT NULL DEFAULT '', "revision_id" character varying NOT NULL DEFAULT '', "created_by" character varying NOT NULL DEFAULT '', "created_by_role" character varying NOT NULL DEFAULT '', "invoke_from" character varying NULL, "workflow_error" text NOT NULL DEFAULT '', "created_at" timestamptz NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY ("id"), CONSTRAINT "app_runner_logs_created_at_not_null" CHECK (created_at IS NOT NULL));
-- Create index "apprunnerlog_app_id_timestamp_id" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_app_id_timestamp_id" ON "app_deploy_runner_logs" ("app_id", "timestamp", "id");
-- Create index "apprunnerlog_created_at_id" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_created_at_id" ON "app_deploy_runner_logs" ("created_at", "id");
-- Create index "apprunnerlog_created_by" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_created_by" ON "app_deploy_runner_logs" ("created_by");
-- Create index "apprunnerlog_deployment_id_timestamp_id" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_deployment_id_timestamp_id" ON "app_deploy_runner_logs" ("deployment_id", "timestamp", "id");
-- Create index "apprunnerlog_environment_id_timestamp_id" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_environment_id_timestamp_id" ON "app_deploy_runner_logs" ("environment_id", "timestamp", "id");
-- Create index "apprunnerlog_tenant_id_timestamp_id" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_tenant_id_timestamp_id" ON "app_deploy_runner_logs" ("tenant_id", "timestamp", "id");
-- Create index "apprunnerlog_timestamp_id" to table: "app_deploy_runner_logs"
CREATE INDEX "apprunnerlog_timestamp_id" ON "app_deploy_runner_logs" ("timestamp", "id");
-- Create "app_deploy_api_keys" table
CREATE TABLE "app_deploy_api_keys" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "name" character varying NOT NULL, "token" character varying NOT NULL, "last_used_at" timestamptz NULL, "created_by" uuid NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "apikey_app_id_environment_id" to table: "app_deploy_api_keys"
CREATE INDEX "apikey_app_id_environment_id" ON "app_deploy_api_keys" ("app_id", "environment_id");
-- Create index "app_deploy_api_keys_token_key" to table: "app_deploy_api_keys"
CREATE UNIQUE INDEX "app_deploy_api_keys_token_key" ON "app_deploy_api_keys" ("token");
-- Create "resource_group_apps" table
CREATE TABLE "resource_group_apps" ("id" uuid NOT NULL, "resource_group_id" uuid NOT NULL, "app_id" uuid NOT NULL, "app_name" character varying NOT NULL DEFAULT '', "app_status" integer NOT NULL DEFAULT 0, "workspace_id" character varying NOT NULL DEFAULT '', "workspace_name" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "resourcegroupapp_app_id" to table: "resource_group_apps"
CREATE INDEX "resourcegroupapp_app_id" ON "resource_group_apps" ("app_id");
-- Create index "resourcegroupapp_resource_group_id" to table: "resource_group_apps"
CREATE INDEX "resourcegroupapp_resource_group_id" ON "resource_group_apps" ("resource_group_id");
-- Create index "resourcegroupapp_resource_group_id_app_id" to table: "resource_group_apps"
CREATE UNIQUE INDEX "resourcegroupapp_resource_group_id_app_id" ON "resource_group_apps" ("resource_group_id", "app_id");
-- Create "enterprise_object_contents" table
CREATE TABLE "enterprise_object_contents" ("id" uuid NOT NULL, "object_id" uuid NOT NULL, "content" bytea NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "app_deploy_pinned_conversations" table
CREATE TABLE "app_deploy_pinned_conversations" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "conversation_id" uuid NOT NULL, "from_end_user_id" character varying NOT NULL, "from_subject_type" character varying NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "pinnedconversation_environment_id" to table: "app_deploy_pinned_conversations"
CREATE INDEX "pinnedconversation_environment_id" ON "app_deploy_pinned_conversations" ("environment_id");
-- Create index "pinnedconversation_tenant_id_a_0368ffa1ce50fd95993d33aa535dbb6b" to table: "app_deploy_pinned_conversations"
CREATE INDEX "pinnedconversation_tenant_id_a_0368ffa1ce50fd95993d33aa535dbb6b" ON "app_deploy_pinned_conversations" ("tenant_id", "app_id", "environment_id", "from_end_user_id", "from_subject_type", "created_at");
-- Create index "pinnedconversation_tenant_id_a_f2e93356afb4c9eaa35d1f1913b19a0e" to table: "app_deploy_pinned_conversations"
CREATE UNIQUE INDEX "pinnedconversation_tenant_id_a_f2e93356afb4c9eaa35d1f1913b19a0e" ON "app_deploy_pinned_conversations" ("tenant_id", "app_id", "environment_id", "conversation_id", "from_end_user_id", "from_subject_type");
-- Create "plugin_all_workspace_policies" table
CREATE TABLE "plugin_all_workspace_policies" ("id" uuid NOT NULL, "plugin_id" character varying NOT NULL, "plugin_unique_identifier" character varying NOT NULL, "source" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "plugin_all_workspace_policies_plugin_id_key" to table: "plugin_all_workspace_policies"
CREATE UNIQUE INDEX "plugin_all_workspace_policies_plugin_id_key" ON "plugin_all_workspace_policies" ("plugin_id");
-- Create "plugin_global_references" table
CREATE TABLE "plugin_global_references" ("id" bigint NOT NULL GENERATED BY DEFAULT AS IDENTITY, "plugin_unique_identifier" character varying NOT NULL, "global_tenant_id" character varying NOT NULL, PRIMARY KEY ("id"));
-- Create index "plugin_global_references_global_tenant_id_key" to table: "plugin_global_references"
CREATE UNIQUE INDEX "plugin_global_references_global_tenant_id_key" ON "plugin_global_references" ("global_tenant_id");
-- Create index "plugin_global_references_plugin_unique_identifier_key" to table: "plugin_global_references"
CREATE UNIQUE INDEX "plugin_global_references_plugin_unique_identifier_key" ON "plugin_global_references" ("plugin_unique_identifier");
-- Create index "pluginglobalreference_plugin_unique_identifier_global_tenant_id" to table: "plugin_global_references"
CREATE UNIQUE INDEX "pluginglobalreference_plugin_unique_identifier_global_tenant_id" ON "plugin_global_references" ("plugin_unique_identifier", "global_tenant_id");
-- Create "plugin_instance_configs" table
CREATE TABLE "plugin_instance_configs" ("id" uuid NOT NULL, "plugin_instance_id" character varying NOT NULL, "plugin_unique_identifier" character varying NOT NULL, "key" character varying NOT NULL, "value" text NOT NULL DEFAULT '', "saved_value" text NOT NULL DEFAULT '', "is_dirty" boolean NOT NULL DEFAULT false, "config_type" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "plugininstanceconfigs_plugin_instance_id" to table: "plugin_instance_configs"
CREATE INDEX "plugininstanceconfigs_plugin_instance_id" ON "plugin_instance_configs" ("plugin_instance_id");
-- Create "resource_groups" table
CREATE TABLE "resource_groups" ("id" uuid NOT NULL, "name" character varying NOT NULL, "description" character varying NOT NULL DEFAULT '', "enabled" boolean NOT NULL DEFAULT false, "token_quota" bigint NOT NULL DEFAULT 0, "token_action" integer NOT NULL DEFAULT 2, "rpm_limit" integer NOT NULL DEFAULT 0, "rpm_action" integer NOT NULL DEFAULT 1, "concurrency_limit" integer NOT NULL DEFAULT 0, "concurrency_action" integer NOT NULL DEFAULT 2, "rpm_limit_reached_at" timestamptz NULL, "concurrency_limit_reached_at" timestamptz NULL, "token_limit_reached_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "resourcegroup_name" to table: "resource_groups"
CREATE UNIQUE INDEX "resourcegroup_name" ON "resource_groups" ("name");
-- Create "enterprise_objects" table
CREATE TABLE "enterprise_objects" ("id" uuid NOT NULL, "bucket_id" uuid NOT NULL, "key" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "content_length" bigint NOT NULL, "sha256" character varying NOT NULL, "crc32" character varying NOT NULL, "content_id" uuid NOT NULL, PRIMARY KEY ("id"));
-- Create index "object_bucket_id_key" to table: "enterprise_objects"
CREATE UNIQUE INDEX "object_bucket_id_key" ON "enterprise_objects" ("bucket_id", "key");
-- Create "resource_group_token_usage" table
CREATE TABLE "resource_group_token_usage" ("id" uuid NOT NULL, "resource_group_id" uuid NOT NULL, "app_id" uuid NOT NULL, "token_count" bigint NOT NULL DEFAULT 0, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "resourcegrouptokenusage_resource_group_id_app_id" to table: "resource_group_token_usage"
CREATE UNIQUE INDEX "resourcegrouptokenusage_resource_group_id_app_id" ON "resource_group_token_usage" ("resource_group_id", "app_id");
-- Create "app_deploy_revision_credential_refs" table
CREATE TABLE "app_deploy_revision_credential_refs" ("id" uuid NOT NULL, "revision_id" uuid NOT NULL, "slot_key" character varying NOT NULL, "provider_id" character varying NOT NULL, "category" character varying NOT NULL, "credential_id" uuid NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "revisioncredentialref_credential_id" to table: "app_deploy_revision_credential_refs"
CREATE INDEX "revisioncredentialref_credential_id" ON "app_deploy_revision_credential_refs" ("credential_id");
-- Create index "revisioncredentialref_revision_id_slot_key" to table: "app_deploy_revision_credential_refs"
CREATE UNIQUE INDEX "revisioncredentialref_revision_id_slot_key" ON "app_deploy_revision_credential_refs" ("revision_id", "slot_key");
-- Create "app_deploy_revision_env_values" table
CREATE TABLE "app_deploy_revision_env_values" ("id" uuid NOT NULL, "revision_id" uuid NOT NULL, "template_id" character varying NOT NULL DEFAULT '', "key" character varying NOT NULL, "value_type" character varying NOT NULL, "value_source" character varying NOT NULL, "plaintext_value" text NULL, "encrypted_value" bytea NULL, "masked_value" character varying NULL, "plugin_unique_identifier" character varying NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "revisionenvvalue_revision_id_template_id_key" to table: "app_deploy_revision_env_values"
CREATE UNIQUE INDEX "revisionenvvalue_revision_id_template_id_key" ON "app_deploy_revision_env_values" ("revision_id", "template_id", "key");
-- Create "app_deploy_revision_retirements" table
CREATE TABLE "app_deploy_revision_retirements" ("id" uuid NOT NULL, "deployment_id" uuid NOT NULL, "revision_id" uuid NOT NULL, "generation" bigint NOT NULL, "state" character varying NOT NULL, "force_prune_at" timestamptz NOT NULL, "pruned_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "revisionretirement_deployment_id_revision_id_generation" to table: "app_deploy_revision_retirements"
CREATE UNIQUE INDEX "revisionretirement_deployment_id_revision_id_generation" ON "app_deploy_revision_retirements" ("deployment_id", "revision_id", "generation");
-- Create index "revisionretirement_deployment_id_state" to table: "app_deploy_revision_retirements"
CREATE INDEX "revisionretirement_deployment_id_state" ON "app_deploy_revision_retirements" ("deployment_id", "state");
-- Create index "revisionretirement_state_force_prune_at" to table: "app_deploy_revision_retirements"
CREATE INDEX "revisionretirement_state_force_prune_at" ON "app_deploy_revision_retirements" ("state", "force_prune_at");
-- Create "app_deploy_runners" table
CREATE TABLE "app_deploy_runners" ("id" uuid NOT NULL, "owner_type" character varying NOT NULL, "owner_id" uuid NOT NULL, "environment_id" uuid NOT NULL, "endpoint" character varying NULL, "join_token_digest" character varying NOT NULL, "last_connected_at" timestamptz NULL, "applied_assignment_revision" bigint NOT NULL DEFAULT 0, "applied_regressed_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "runner_environment_id" to table: "app_deploy_runners"
CREATE INDEX "runner_environment_id" ON "app_deploy_runners" ("environment_id");
-- Create index "runner_owner_type_owner_id" to table: "app_deploy_runners"
CREATE UNIQUE INDEX "runner_owner_type_owner_id" ON "app_deploy_runners" ("owner_type", "owner_id");
-- Create "sso_user_tokens" table
CREATE TABLE "sso_user_tokens" ("id" uuid NOT NULL, "user_id" uuid NOT NULL, "encrypted_refresh_token" text NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "ssousertoken_user_id" to table: "sso_user_tokens"
CREATE UNIQUE INDEX "ssousertoken_user_id" ON "sso_user_tokens" ("user_id");
-- Create "secret_keys" table
CREATE TABLE "secret_keys" ("id" uuid NOT NULL, "name" character varying NOT NULL, "created_at" timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP, "last_active_at" timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP, "hashed_secret_key" character varying NULL, "masked_secret_key" character varying NULL, PRIMARY KEY ("id"));
-- Create index "secret_keys_name_key" to table: "secret_keys"
CREATE UNIQUE INDEX "secret_keys_name_key" ON "secret_keys" ("name");
-- Create "sys_settings" table
CREATE TABLE "sys_settings" ("id" uuid NOT NULL, "key" character varying NOT NULL, "value" text NOT NULL, "last_updated_by" uuid NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "mfa_totps" table
CREATE TABLE "mfa_totps" ("id" uuid NOT NULL, "secret" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'pending', "created_at" timestamptz NOT NULL, "user_id" uuid NOT NULL, PRIMARY KEY ("id"));
-- Create "sys_users" table
CREATE TABLE "sys_users" ("id" uuid NOT NULL, "name" character varying NOT NULL, "email" character varying NOT NULL, "password" character varying NOT NULL, "password_salt" character varying NOT NULL, "interface_language" character varying NOT NULL, "timezone" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'active', "last_active_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "password_changed_at" timestamptz NULL, "password_is_temporary" boolean NOT NULL DEFAULT false, "password_strength_cipher" text NULL, PRIMARY KEY ("id"));
-- Create index "sys_users_email_key" to table: "sys_users"
CREATE UNIQUE INDEX "sys_users_email_key" ON "sys_users" ("email");
-- Create index "user_created_at" to table: "sys_users"
CREATE INDEX "user_created_at" ON "sys_users" ("created_at");
-- Create index "user_status" to table: "sys_users"
CREATE INDEX "user_status" ON "sys_users" ("status");
-- Create "user_mfa_settings" table
CREATE TABLE "user_mfa_settings" ("id" uuid NOT NULL, "enabled" boolean NOT NULL DEFAULT false, "user_id" uuid NOT NULL, PRIMARY KEY ("id"));
-- Create "web_app_ac_ls" table
CREATE TABLE "web_app_ac_ls" ("id" uuid NOT NULL, "app_id" uuid NOT NULL, "app_code" character varying NOT NULL, "subject_id" uuid NOT NULL, "subject_type" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create "web_app_sso_user_tokens" table
CREATE TABLE "web_app_sso_user_tokens" ("id" uuid NOT NULL, "tenant_id" uuid NOT NULL, "app_id" uuid NOT NULL, "end_user_id" uuid NOT NULL, "idp_ref" character varying NOT NULL, "subject" character varying NULL, "account_id" uuid NULL, "encrypted_refresh_token" text NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "webappssousertoken_tenant_id_app_id_end_user_id" to table: "web_app_sso_user_tokens"
CREATE UNIQUE INDEX "webappssousertoken_tenant_id_app_id_end_user_id" ON "web_app_sso_user_tokens" ("tenant_id", "app_id", "end_user_id");
-- Create "credentials" table
CREATE TABLE "credentials" ("id" uuid NOT NULL, "display_name" character varying NOT NULL, "plugin_name" character varying NOT NULL, "plugin_version" character varying NOT NULL, "plugin_id" character varying NOT NULL, "plugin_icon" character varying NULL, "plugin_icon_dark" character varying NULL, "plugin_args" jsonb NULL, "custom_model_args" jsonb NULL, "encrypted_token" text NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "general_model" character varying NOT NULL DEFAULT 'unspecified', "type" character varying NOT NULL, "is_all_tenant" boolean NOT NULL DEFAULT false, "provisioning_hash" character varying NULL, "last_rotation_operation" character varying NULL, "last_rotation_hash" character varying NULL, PRIMARY KEY ("id"));
-- Create "credential_tenant_joins" table
CREATE TABLE "credential_tenant_joins" ("id" uuid NOT NULL, "display_name" character varying NOT NULL, "allocated_tenant" character varying NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "dify_credential_id" character varying NULL, "credential_id" uuid NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "credential_tenant_joins_credentials_credential_tenant_joins" FOREIGN KEY ("credential_id") REFERENCES "credentials" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION);
-- Create index "credential_tenant_joins_allocated_tenant" to table: "credential_tenant_joins"
CREATE INDEX "credential_tenant_joins_allocated_tenant" ON "credential_tenant_joins" ("allocated_tenant");
-- Create index "credential_tenant_joins_credential_id" to table: "credential_tenant_joins"
CREATE INDEX "credential_tenant_joins_credential_id" ON "credential_tenant_joins" ("credential_id");
-- Create "model_credential_jobs" table
CREATE TABLE "model_credential_jobs" ("id" uuid NOT NULL, "idempotency_key" character varying NOT NULL, "request_hash" character varying NOT NULL, "operation" character varying NOT NULL, "plugin_id" character varying NOT NULL, "plugin_version" character varying NOT NULL, "total" bigint NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "model_credential_jobs_idempotency_key_key" to table: "model_credential_jobs"
CREATE UNIQUE INDEX "model_credential_jobs_idempotency_key_key" ON "model_credential_jobs" ("idempotency_key");
-- Create "model_credential_job_items" table
CREATE TABLE "model_credential_job_items" ("id" uuid NOT NULL, "job_id" uuid NOT NULL, "operation_id" uuid NOT NULL, "workspace_id" uuid NOT NULL, "ordinal" bigint NOT NULL, "item_ref" character varying NOT NULL, "payload_hash" character varying NOT NULL, "encrypted_input" text NULL, "status" character varying NOT NULL DEFAULT 'queued', "stage" character varying NOT NULL DEFAULT 'validate', "credential_id" character varying NULL, "revision" character varying NULL, "error_code" character varying NULL, "retryable" boolean NOT NULL DEFAULT false, "attempts" bigint NOT NULL DEFAULT 0, "next_run" timestamptz NOT NULL, "lease_token" character varying NULL, "lease_until" timestamptz NULL, PRIMARY KEY ("id"));
-- Create index "modelcredentialjobitem_job_id_ordinal" to table: "model_credential_job_items"
CREATE UNIQUE INDEX "modelcredentialjobitem_job_id_ordinal" ON "model_credential_job_items" ("job_id", "ordinal");
-- Create index "modelcredentialjobitem_status_next_run" to table: "model_credential_job_items"
CREATE INDEX "modelcredentialjobitem_status_next_run" ON "model_credential_job_items" ("status", "next_run");
-- Create index "modelcredentialjobitem_status_lease_until" to table: "model_credential_job_items"
CREATE INDEX "modelcredentialjobitem_status_lease_until" ON "model_credential_job_items" ("status", "lease_until");

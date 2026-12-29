// Frozen baseline copied from Ent. Do not regenerate after release.

package baseline

import (
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/dialect/sql/schema"
	"entgo.io/ent/schema/field"
)

var (
	// AppDeployAPIKeysColumns holds the columns for the "app_deploy_api_keys" table.
	AppDeployAPIKeysColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "name", Type: field.TypeString, Size: 128},
		{Name: "token", Type: field.TypeString, Unique: true, Size: 255},
		{Name: "last_used_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "created_by", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployAPIKeysTable holds the schema information for the "app_deploy_api_keys" table.
	AppDeployAPIKeysTable = &schema.Table{
		Name:       "app_deploy_api_keys",
		Columns:    AppDeployAPIKeysColumns,
		PrimaryKey: []*schema.Column{AppDeployAPIKeysColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "apikey_app_id_environment_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployAPIKeysColumns[2], AppDeployAPIKeysColumns[3]},
			},
		},
	}
	// AppDeployRunnerLogsColumns holds the columns for the "app_deploy_runner_logs" table.
	AppDeployRunnerLogsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "timestamp", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "trace_id", Type: field.TypeString, Default: ""},
		{Name: "workflow_status", Type: field.TypeString, Default: ""},
		{Name: "workflow_duration_seconds", Type: field.TypeFloat64, Default: 0},
		{Name: "workflow_total_tokens", Type: field.TypeInt64, Default: 0},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "tenant_id", Type: field.TypeString, Default: ""},
		{Name: "environment_id", Type: field.TypeString, Default: ""},
		{Name: "deployment_id", Type: field.TypeString, Default: ""},
		{Name: "revision_id", Type: field.TypeString, Default: ""},
		{Name: "created_by", Type: field.TypeString, Default: ""},
		{Name: "created_by_role", Type: field.TypeString, Default: ""},
		{Name: "invoke_from", Type: field.TypeString, Nullable: true},
		{Name: "workflow_error", Type: field.TypeString, Size: 2147483647, Default: ""},
		{Name: "created_at", Type: field.TypeTime, Nullable: true, Default: map[string]schema.Expr{"mysql": "CURRENT_TIMESTAMP(6)", "postgres": "CURRENT_TIMESTAMP", "sqlite3": "CURRENT_TIMESTAMP"}, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployRunnerLogsTable holds the schema information for the "app_deploy_runner_logs" table.
	AppDeployRunnerLogsTable = &schema.Table{
		Name:       "app_deploy_runner_logs",
		Columns:    AppDeployRunnerLogsColumns,
		PrimaryKey: []*schema.Column{AppDeployRunnerLogsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "apprunnerlog_timestamp_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[1], AppDeployRunnerLogsColumns[0]},
			},
			{
				Name:    "apprunnerlog_environment_id_timestamp_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[8], AppDeployRunnerLogsColumns[1], AppDeployRunnerLogsColumns[0]},
			},
			{
				Name:    "apprunnerlog_deployment_id_timestamp_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[9], AppDeployRunnerLogsColumns[1], AppDeployRunnerLogsColumns[0]},
			},
			{
				Name:    "apprunnerlog_tenant_id_timestamp_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[7], AppDeployRunnerLogsColumns[1], AppDeployRunnerLogsColumns[0]},
			},
			{
				Name:    "apprunnerlog_app_id_timestamp_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[6], AppDeployRunnerLogsColumns[1], AppDeployRunnerLogsColumns[0]},
			},
			{
				Name:    "apprunnerlog_created_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[15], AppDeployRunnerLogsColumns[0]},
			},
			{
				Name:    "apprunnerlog_created_by",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnerLogsColumns[11]},
			},
		},
	}
	// AppSSOSettingsColumns holds the columns for the "app_sso_settings" table.
	AppSSOSettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "web_sso_enabled", Type: field.TypeBool},
		{Name: "last_updated_by", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// AppSSOSettingsTable holds the schema information for the "app_sso_settings" table.
	AppSSOSettingsTable = &schema.Table{
		Name:       "app_sso_settings",
		Columns:    AppSSOSettingsColumns,
		PrimaryKey: []*schema.Column{AppSSOSettingsColumns[0]},
	}
	// MfaBackupCodesColumns holds the columns for the "mfa_backup_codes" table.
	MfaBackupCodesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "code", Type: field.TypeString},
		{Name: "used", Type: field.TypeBool},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "used_at", Type: field.TypeTime, Nullable: true},
		{Name: "user_id", Type: field.TypeUUID},
	}
	// MfaBackupCodesTable holds the schema information for the "mfa_backup_codes" table.
	MfaBackupCodesTable = &schema.Table{
		Name:       "mfa_backup_codes",
		Columns:    MfaBackupCodesColumns,
		PrimaryKey: []*schema.Column{MfaBackupCodesColumns[0]},
	}
	// EnterpriseBucketsColumns holds the columns for the "enterprise_buckets" table.
	EnterpriseBucketsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString, Size: 63},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// EnterpriseBucketsTable holds the schema information for the "enterprise_buckets" table.
	EnterpriseBucketsTable = &schema.Table{
		Name:       "enterprise_buckets",
		Columns:    EnterpriseBucketsColumns,
		PrimaryKey: []*schema.Column{EnterpriseBucketsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "bucket_name",
				Unique:  true,
				Columns: []*schema.Column{EnterpriseBucketsColumns[1]},
			},
		},
	}
	// AppDeployChatMessagesColumns holds the columns for the "app_deploy_chat_messages" table.
	AppDeployChatMessagesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "conversation_id", Type: field.TypeUUID},
		{Name: "parent_message_id", Type: field.TypeUUID, Nullable: true},
		{Name: "dialogue_count", Type: field.TypeInt64, Default: 1},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "query", Type: field.TypeString, Size: 2147483647, Default: ""},
		{Name: "inputs", Type: field.TypeJSON},
		{Name: "answer", Type: field.TypeString, Size: 2147483647, Default: ""},
		{Name: "status", Type: field.TypeEnum, Enums: []string{"created", "normal", "stopped", "error"}, Default: "created"},
		{Name: "error", Type: field.TypeString, Nullable: true, Size: 2147483647},
		{Name: "total_tokens", Type: field.TypeInt64, Default: 0},
		{Name: "usage", Type: field.TypeJSON, Nullable: true},
		{Name: "message_metadata", Type: field.TypeJSON, Nullable: true},
		{Name: "files", Type: field.TypeJSON, Nullable: true},
		{Name: "task_id", Type: field.TypeString, Size: 255},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployChatMessagesTable holds the schema information for the "app_deploy_chat_messages" table.
	AppDeployChatMessagesTable = &schema.Table{
		Name:       "app_deploy_chat_messages",
		Columns:    AppDeployChatMessagesColumns,
		PrimaryKey: []*schema.Column{AppDeployChatMessagesColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "chatmessage_conversation_id_created_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployChatMessagesColumns[1], AppDeployChatMessagesColumns[17], AppDeployChatMessagesColumns[0]},
			},
			{
				Name:    "chatmessage_tenant_id_created_at",
				Unique:  false,
				Columns: []*schema.Column{AppDeployChatMessagesColumns[4], AppDeployChatMessagesColumns[17]},
			},
			{
				Name:    "chatmessage_environment_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployChatMessagesColumns[6]},
			},
			{
				Name:    "chatmessage_environment_id_task_id",
				Unique:  true,
				Columns: []*schema.Column{AppDeployChatMessagesColumns[6], AppDeployChatMessagesColumns[16]},
			},
		},
	}
	// AppDeployConversationsColumns holds the columns for the "app_deploy_conversations" table.
	AppDeployConversationsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "deployment_id", Type: field.TypeUUID},
		{Name: "name", Type: field.TypeString, Size: 255, Default: ""},
		{Name: "introduction", Type: field.TypeString, Size: 2147483647, Default: ""},
		{Name: "inputs", Type: field.TypeJSON},
		{Name: "from_end_user_id", Type: field.TypeString, Size: 255},
		{Name: "from_subject_type", Type: field.TypeString, Size: 32},
		{Name: "from_channel", Type: field.TypeEnum, Enums: []string{"web_app", "service_api"}},
		{Name: "dialogue_count", Type: field.TypeInt64, Default: 0},
		{Name: "is_deleted", Type: field.TypeBool, Default: false},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployConversationsTable holds the schema information for the "app_deploy_conversations" table.
	AppDeployConversationsTable = &schema.Table{
		Name:       "app_deploy_conversations",
		Columns:    AppDeployConversationsColumns,
		PrimaryKey: []*schema.Column{AppDeployConversationsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "conversation_tenant_id_app_id_environment_id_from_end_user_id_updated_at",
				Unique:  false,
				Columns: []*schema.Column{AppDeployConversationsColumns[1], AppDeployConversationsColumns[2], AppDeployConversationsColumns[3], AppDeployConversationsColumns[8], AppDeployConversationsColumns[14]},
			},
			{
				Name:    "conversation_environment_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployConversationsColumns[3]},
			},
		},
	}
	// AppDeployConversationVariablesColumns holds the columns for the "app_deploy_conversation_variables" table.
	AppDeployConversationVariablesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "conversation_id", Type: field.TypeUUID},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "name", Type: field.TypeString, Size: 255, SchemaType: map[string]string{"mysql": "varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"}},
		{Name: "value_type", Type: field.TypeString, Size: 64},
		{Name: "data", Type: field.TypeString, Size: 2147483647},
		{Name: "description", Type: field.TypeString, Nullable: true, Size: 2147483647},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployConversationVariablesTable holds the schema information for the "app_deploy_conversation_variables" table.
	AppDeployConversationVariablesTable = &schema.Table{
		Name:       "app_deploy_conversation_variables",
		Columns:    AppDeployConversationVariablesColumns,
		PrimaryKey: []*schema.Column{AppDeployConversationVariablesColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "conversationvariable_conversation_id_name",
				Unique:  true,
				Columns: []*schema.Column{AppDeployConversationVariablesColumns[1], AppDeployConversationVariablesColumns[5]},
			},
			{
				Name:    "conversationvariable_environment_id_app_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployConversationVariablesColumns[4], AppDeployConversationVariablesColumns[3]},
			},
			{
				Name:    "conversationvariable_tenant_id_app_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployConversationVariablesColumns[2], AppDeployConversationVariablesColumns[3]},
			},
		},
	}
	// CredentialsColumns holds the columns for the "credentials" table.
	CredentialsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "display_name", Type: field.TypeString, Size: 255},
		{Name: "plugin_name", Type: field.TypeString, Size: 255},
		{Name: "plugin_version", Type: field.TypeString, Size: 255},
		{Name: "plugin_id", Type: field.TypeString, Size: 255},
		{Name: "plugin_icon", Type: field.TypeString, Nullable: true},
		{Name: "plugin_icon_dark", Type: field.TypeString, Nullable: true},
		{Name: "plugin_args", Type: field.TypeJSON, Nullable: true},
		{Name: "custom_model_args", Type: field.TypeJSON, Nullable: true},
		{Name: "encrypted_token", Type: field.TypeString, Size: 2147483647},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
		{Name: "general_model", Type: field.TypeEnum, Enums: []string{"general", "customer", "unspecified"}, Default: "unspecified"},
		{Name: "type", Type: field.TypeEnum, Enums: []string{"model", "plugin"}},
		{Name: "is_all_tenant", Type: field.TypeBool, Default: false},
		{Name: "provisioning_hash", Type: field.TypeString, Nullable: true, Size: 64},
		{Name: "last_rotation_operation", Type: field.TypeString, Nullable: true, Size: 36},
		{Name: "last_rotation_hash", Type: field.TypeString, Nullable: true, Size: 64},
	}
	// CredentialsTable holds the schema information for the "credentials" table.
	CredentialsTable = &schema.Table{
		Name:       "credentials",
		Columns:    CredentialsColumns,
		PrimaryKey: []*schema.Column{CredentialsColumns[0]},
	}
	// CredentialPoliciesColumns holds the columns for the "credential_policies" table.
	CredentialPoliciesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "allow_tools_use_custom_token", Type: field.TypeBool},
		{Name: "except_tool_plugins", Type: field.TypeJSON, Nullable: true},
		{Name: "allow_models_use_custom_token", Type: field.TypeBool},
		{Name: "except_model_plugins", Type: field.TypeJSON, Nullable: true},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// CredentialPoliciesTable holds the schema information for the "credential_policies" table.
	CredentialPoliciesTable = &schema.Table{
		Name:       "credential_policies",
		Columns:    CredentialPoliciesColumns,
		PrimaryKey: []*schema.Column{CredentialPoliciesColumns[0]},
	}
	// CredentialTenantJoinsColumns holds the columns for the "credential_tenant_joins" table.
	CredentialTenantJoinsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "display_name", Type: field.TypeString, Size: 255},
		{Name: "allocated_tenant", Type: field.TypeString},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
		{Name: "dify_credential_id", Type: field.TypeString, Nullable: true},
		{Name: "credential_id", Type: field.TypeUUID},
	}
	// CredentialTenantJoinsTable holds the schema information for the "credential_tenant_joins" table.
	CredentialTenantJoinsTable = &schema.Table{
		Name:       "credential_tenant_joins",
		Columns:    CredentialTenantJoinsColumns,
		PrimaryKey: []*schema.Column{CredentialTenantJoinsColumns[0]},
		ForeignKeys: []*schema.ForeignKey{
			{
				Symbol:     "credential_tenant_joins_credentials_credential_tenant_joins",
				Columns:    []*schema.Column{CredentialTenantJoinsColumns[6]},
				RefColumns: []*schema.Column{CredentialsColumns[0]},
				OnDelete:   schema.NoAction,
			},
		},
		Indexes: []*schema.Index{
			{
				Name:    "credential_tenant_joins_allocated_tenant",
				Unique:  false,
				Columns: []*schema.Column{CredentialTenantJoinsColumns[2]},
			},
			{
				Name:    "credential_tenant_joins_credential_id",
				Unique:  false,
				Columns: []*schema.Column{CredentialTenantJoinsColumns[6]},
			},
		},
	}
	// AppDeployDeploymentsColumns holds the columns for the "app_deploy_deployments" table.
	AppDeployDeploymentsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "serving_revision_id", Type: field.TypeUUID, Nullable: true},
		{Name: "candidate_revision_id", Type: field.TypeUUID, Nullable: true},
		{Name: "admission", Type: field.TypeEnum, Enums: []string{"OPEN", "CLOSED"}},
		{Name: "generation", Type: field.TypeInt64},
		{Name: "serving_assignment_revision", Type: field.TypeInt64, Default: 0},
		{Name: "isolated_cpu", Type: field.TypeInt64},
		{Name: "max_memory_mib", Type: field.TypeInt64, Nullable: true},
		{Name: "serving_report_revision_id", Type: field.TypeUUID, Nullable: true},
		{Name: "serving_report_residency", Type: field.TypeEnum, Nullable: true, Enums: []string{"resident", "loading", "failed"}},
		{Name: "serving_report_failure_stage", Type: field.TypeString, Nullable: true, Size: 64},
		{Name: "serving_report_message", Type: field.TypeString, Nullable: true, Size: 4096},
		{Name: "serving_reported_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployDeploymentsTable holds the schema information for the "app_deploy_deployments" table.
	AppDeployDeploymentsTable = &schema.Table{
		Name:       "app_deploy_deployments",
		Columns:    AppDeployDeploymentsColumns,
		PrimaryKey: []*schema.Column{AppDeployDeploymentsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "deployment_environment_id_isolated_cpu",
				Unique:  false,
				Columns: []*schema.Column{AppDeployDeploymentsColumns[3], AppDeployDeploymentsColumns[9]},
			},
			{
				Name:    "deployment_tenant_id_app_id_environment_id",
				Unique:  true,
				Columns: []*schema.Column{AppDeployDeploymentsColumns[1], AppDeployDeploymentsColumns[2], AppDeployDeploymentsColumns[3]},
			},
		},
	}
	// AppDeployArtifactsColumns holds the columns for the "app_deploy_artifacts" table.
	AppDeployArtifactsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "kind", Type: field.TypeString, Size: 255},
		{Name: "dsl", Type: field.TypeBytes, SchemaType: map[string]string{"mysql": "longblob"}},
		{Name: "dsl_hash", Type: field.TypeString, Size: 255},
		{Name: "env_vars", Type: field.TypeJSON},
		{Name: "credentials", Type: field.TypeJSON},
		{Name: "workflow_templates", Type: field.TypeJSON, Nullable: true},
		{Name: "workflow_call_sites", Type: field.TypeJSON, Nullable: true},
		{Name: "digest", Type: field.TypeString, Size: 255},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployArtifactsTable holds the schema information for the "app_deploy_artifacts" table.
	AppDeployArtifactsTable = &schema.Table{
		Name:       "app_deploy_artifacts",
		Columns:    AppDeployArtifactsColumns,
		PrimaryKey: []*schema.Column{AppDeployArtifactsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "deploymentartifact_tenant_id_app_id_digest",
				Unique:  true,
				Columns: []*schema.Column{AppDeployArtifactsColumns[1], AppDeployArtifactsColumns[2], AppDeployArtifactsColumns[10]},
			},
		},
	}
	// AppDeployOperationsColumns holds the columns for the "app_deploy_operations" table.
	AppDeployOperationsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "tenant_name", Type: field.TypeString, Size: 255},
		{Name: "operator_type", Type: field.TypeEnum, Enums: []string{"account", "service_account", "system", "dashboard_account"}},
		{Name: "operator_id", Type: field.TypeUUID, Nullable: true},
		{Name: "operator_name", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "app_name", Type: field.TypeString, Size: 255},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "environment_name", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "source_version_id", Type: field.TypeUUID},
		{Name: "source_version", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "source_version_name", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "source_version_number", Type: field.TypeInt32, Nullable: true},
		{Name: "source_dsl_hash", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "operation_type", Type: field.TypeEnum, Enums: []string{"deploy", "undeploy"}},
		{Name: "status", Type: field.TypeEnum, Enums: []string{"processing", "deploying", "succeeded", "failed"}},
		{Name: "failure_code", Type: field.TypeEnum, Nullable: true, Enums: []string{"DEPLOYMENT_IN_PROGRESS", "NOTHING_TO_UNDEPLOY", "DEPLOYMENT_STATE_CHANGED", "APPLICATION_UNAVAILABLE", "TARGET_ENVIRONMENT_UNAVAILABLE", "TARGET_ENVIRONMENT_REMOVED", "TARGET_ENVIRONMENT_INVALID", "TARGET_ENVIRONMENT_ACCESS_DENIED", "VERSION_UNAVAILABLE", "VERSION_NOT_DEPLOYABLE", "REQUIRED_CONFIGURATION_MISSING", "DEPLOYMENT_CONFIGURATION_INVALID", "CREDENTIAL_UNAVAILABLE", "RUNTIME_UNAVAILABLE", "DEPLOYMENT_TIMEOUT", "DEPLOYMENT_INTERRUPTED", "INTERNAL_ERROR", "ENVIRONMENT_CPU_POOL_EXHAUSTED", "APP_RUNNER_ENV_CPU_LIMIT_EXCEEDED"}},
		{Name: "failure_message", Type: field.TypeString, Nullable: true, Size: 4096},
		{Name: "requested_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "started_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "finalized_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployOperationsTable holds the schema information for the "app_deploy_operations" table.
	AppDeployOperationsTable = &schema.Table{
		Name:       "app_deploy_operations",
		Columns:    AppDeployOperationsColumns,
		PrimaryKey: []*schema.Column{AppDeployOperationsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "deploymentoperation_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_tenant_id_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[1], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_tenant_id_app_id_environment_id_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[1], AppDeployOperationsColumns[6], AppDeployOperationsColumns[8], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_app_id_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[6], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_environment_id_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[8], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_operator_id_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[4], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_status_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[16], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_status_started_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[16], AppDeployOperationsColumns[20], AppDeployOperationsColumns[0]},
			},
			{
				Name:    "deploymentoperation_status_failure_code_requested_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployOperationsColumns[16], AppDeployOperationsColumns[17], AppDeployOperationsColumns[19], AppDeployOperationsColumns[0]},
			},
		},
	}
	// AppDeployRevisionsColumns holds the columns for the "app_deploy_revisions" table.
	AppDeployRevisionsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "deployment_id", Type: field.TypeUUID},
		{Name: "operation_id", Type: field.TypeUUID},
		{Name: "status", Type: field.TypeEnum, Enums: []string{"preparing", "ready", "applied", "failed"}},
		{Name: "artifact_id", Type: field.TypeUUID, Nullable: true},
		{Name: "source_version_id", Type: field.TypeUUID, Nullable: true},
		{Name: "kind", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "memory_message_limit", Type: field.TypeInt, Nullable: true},
		{Name: "file_policy", Type: field.TypeJSON, Nullable: true},
		{Name: "serving_generation", Type: field.TypeInt64, Nullable: true},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "finalized_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployRevisionsTable holds the schema information for the "app_deploy_revisions" table.
	AppDeployRevisionsTable = &schema.Table{
		Name:       "app_deploy_revisions",
		Columns:    AppDeployRevisionsColumns,
		PrimaryKey: []*schema.Column{AppDeployRevisionsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "deploymentrevision_operation_id",
				Unique:  true,
				Columns: []*schema.Column{AppDeployRevisionsColumns[2]},
			},
			{
				Name:    "deploymentrevision_deployment_id_created_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRevisionsColumns[1], AppDeployRevisionsColumns[10], AppDeployRevisionsColumns[0]},
			},
			{
				Name:    "deploymentrevision_status_created_at_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRevisionsColumns[3], AppDeployRevisionsColumns[10], AppDeployRevisionsColumns[0]},
			},
		},
	}
	// LicensesColumns holds the columns for the "licenses" table.
	LicensesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeInt},
		{Name: "cluster_id", Type: field.TypeString, Unique: true, Nullable: true, Size: 128},
		{Name: "license", Type: field.TypeString, Size: 1500},
	}
	// LicensesTable holds the schema information for the "licenses" table.
	LicensesTable = &schema.Table{
		Name:       "licenses",
		Columns:    LicensesColumns,
		PrimaryKey: []*schema.Column{LicensesColumns[0]},
	}
	// AppDeployEnvironmentsColumns holds the columns for the "app_deploy_environments" table.
	AppDeployEnvironmentsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString, Size: 255, SchemaType: map[string]string{"mysql": "varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"}},
		{Name: "description", Type: field.TypeString, Nullable: true, Size: 2147483647},
		{Name: "mode", Type: field.TypeEnum, Enums: []string{"shared", "isolated"}},
		{Name: "backend", Type: field.TypeEnum, Enums: []string{"kubernetes", "external"}},
		{Name: "namespace", Type: field.TypeString, Nullable: true, Size: 253},
		{Name: "cpu_pool", Type: field.TypeInt64, Default: 1000},
		{Name: "max_memory_mib", Type: field.TypeInt64, Nullable: true},
		{Name: "status", Type: field.TypeEnum, Enums: []string{"pending", "ready", "failed", "deleting"}},
		{Name: "status_message", Type: field.TypeString, Nullable: true, Size: 2147483647},
		{Name: "last_error", Type: field.TypeJSON, Nullable: true},
		{Name: "assignment_revision", Type: field.TypeInt64, Default: 1},
		{Name: "version", Type: field.TypeInt, Default: 1},
		{Name: "created_by", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployEnvironmentsTable holds the schema information for the "app_deploy_environments" table.
	AppDeployEnvironmentsTable = &schema.Table{
		Name:       "app_deploy_environments",
		Columns:    AppDeployEnvironmentsColumns,
		PrimaryKey: []*schema.Column{AppDeployEnvironmentsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "environment_name",
				Unique:  true,
				Columns: []*schema.Column{AppDeployEnvironmentsColumns[1]},
			},
			{
				Name:    "environment_status_updated_at",
				Unique:  false,
				Columns: []*schema.Column{AppDeployEnvironmentsColumns[8], AppDeployEnvironmentsColumns[15]},
			},
		},
	}
	// AppDeployEnvironmentAPISettingsColumns holds the columns for the "app_deploy_environment_api_settings" table.
	AppDeployEnvironmentAPISettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "enabled", Type: field.TypeBool, Default: false},
		{Name: "generation", Type: field.TypeInt64, Default: 0},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployEnvironmentAPISettingsTable holds the schema information for the "app_deploy_environment_api_settings" table.
	AppDeployEnvironmentAPISettingsTable = &schema.Table{
		Name:       "app_deploy_environment_api_settings",
		Columns:    AppDeployEnvironmentAPISettingsColumns,
		PrimaryKey: []*schema.Column{AppDeployEnvironmentAPISettingsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "environmentapisetting_tenant_id_app_id_environment_id",
				Unique:  true,
				Columns: []*schema.Column{AppDeployEnvironmentAPISettingsColumns[1], AppDeployEnvironmentAPISettingsColumns[2], AppDeployEnvironmentAPISettingsColumns[3]},
			},
		},
	}
	// AppDeployEnvironmentMutationGuardsColumns holds the columns for the "app_deploy_environment_mutation_guards" table.
	AppDeployEnvironmentMutationGuardsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeInt, Increment: true},
	}
	// AppDeployEnvironmentMutationGuardsTable holds the schema information for the "app_deploy_environment_mutation_guards" table.
	AppDeployEnvironmentMutationGuardsTable = &schema.Table{
		Name:       "app_deploy_environment_mutation_guards",
		Columns:    AppDeployEnvironmentMutationGuardsColumns,
		PrimaryKey: []*schema.Column{AppDeployEnvironmentMutationGuardsColumns[0]},
	}
	// EnvironmentWebAppAclsColumns holds the columns for the "environment_web_app_acls" table.
	EnvironmentWebAppAclsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "web_app_setting_id", Type: field.TypeUUID},
		{Name: "subject_type", Type: field.TypeEnum, Enums: []string{"account", "group"}},
		{Name: "subject_id", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// EnvironmentWebAppAclsTable holds the schema information for the "environment_web_app_acls" table.
	EnvironmentWebAppAclsTable = &schema.Table{
		Name:       "environment_web_app_acls",
		Columns:    EnvironmentWebAppAclsColumns,
		PrimaryKey: []*schema.Column{EnvironmentWebAppAclsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "environmentwebappacl_web_app_setting_id",
				Unique:  false,
				Columns: []*schema.Column{EnvironmentWebAppAclsColumns[1]},
			},
			{
				Name:    "environmentwebappacl_web_app_setting_id_subject_type_subject_id",
				Unique:  true,
				Columns: []*schema.Column{EnvironmentWebAppAclsColumns[1], EnvironmentWebAppAclsColumns[2], EnvironmentWebAppAclsColumns[3]},
			},
		},
	}
	// AppDeployEnvironmentWebAppSettingsColumns holds the columns for the "app_deploy_environment_web_app_settings" table.
	AppDeployEnvironmentWebAppSettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "app_code", Type: field.TypeString, Unique: true, Size: 64},
		{Name: "enabled", Type: field.TypeBool, Default: false},
		{Name: "access_mode", Type: field.TypeEnum, Enums: []string{"public", "private", "private_all", "sso_verified"}},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployEnvironmentWebAppSettingsTable holds the schema information for the "app_deploy_environment_web_app_settings" table.
	AppDeployEnvironmentWebAppSettingsTable = &schema.Table{
		Name:       "app_deploy_environment_web_app_settings",
		Columns:    AppDeployEnvironmentWebAppSettingsColumns,
		PrimaryKey: []*schema.Column{AppDeployEnvironmentWebAppSettingsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "environmentwebappsetting_tenant_id_app_id_environment_id",
				Unique:  true,
				Columns: []*schema.Column{AppDeployEnvironmentWebAppSettingsColumns[1], AppDeployEnvironmentWebAppSettingsColumns[2], AppDeployEnvironmentWebAppSettingsColumns[3]},
			},
		},
	}
	// MemberGroupsColumns holds the columns for the "member_groups" table.
	MemberGroupsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString},
		{Name: "sort_order", Type: field.TypeInt},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// MemberGroupsTable holds the schema information for the "member_groups" table.
	MemberGroupsTable = &schema.Table{
		Name:       "member_groups",
		Columns:    MemberGroupsColumns,
		PrimaryKey: []*schema.Column{MemberGroupsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "membergroup_name",
				Unique:  false,
				Columns: []*schema.Column{MemberGroupsColumns[1]},
			},
			{
				Name:    "membergroup_sort_order",
				Unique:  false,
				Columns: []*schema.Column{MemberGroupsColumns[2]},
			},
		},
	}
	// MemberGroupClosuresColumns holds the columns for the "member_group_closures" table.
	MemberGroupClosuresColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "ancestor_group_id", Type: field.TypeUUID},
		{Name: "descendant_group_id", Type: field.TypeUUID},
		{Name: "depth", Type: field.TypeInt},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// MemberGroupClosuresTable holds the schema information for the "member_group_closures" table.
	MemberGroupClosuresTable = &schema.Table{
		Name:       "member_group_closures",
		Columns:    MemberGroupClosuresColumns,
		PrimaryKey: []*schema.Column{MemberGroupClosuresColumns[0]},
	}
	// MemberGroupJoinsColumns holds the columns for the "member_group_joins" table.
	MemberGroupJoinsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "member_group_id", Type: field.TypeUUID},
		{Name: "account_id", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// MemberGroupJoinsTable holds the schema information for the "member_group_joins" table.
	MemberGroupJoinsTable = &schema.Table{
		Name:       "member_group_joins",
		Columns:    MemberGroupJoinsColumns,
		PrimaryKey: []*schema.Column{MemberGroupJoinsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "membergroupjoin_member_group_id",
				Unique:  false,
				Columns: []*schema.Column{MemberGroupJoinsColumns[1]},
			},
			{
				Name:    "membergroupjoin_account_id",
				Unique:  false,
				Columns: []*schema.Column{MemberGroupJoinsColumns[2]},
			},
			{
				Name:    "membergroupjoin_member_group_id_account_id",
				Unique:  false,
				Columns: []*schema.Column{MemberGroupJoinsColumns[1], MemberGroupJoinsColumns[2]},
			},
		},
	}
	// ModelCredentialJobsColumns holds the columns for the "model_credential_jobs" table.
	ModelCredentialJobsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "idempotency_key", Type: field.TypeString, Unique: true, Size: 128},
		{Name: "request_hash", Type: field.TypeString, Size: 64},
		{Name: "operation", Type: field.TypeString, Size: 24},
		{Name: "plugin_id", Type: field.TypeString, Size: 255},
		{Name: "plugin_version", Type: field.TypeString, Size: 64},
		{Name: "total", Type: field.TypeInt},
		{Name: "created_at", Type: field.TypeTime},
	}
	// ModelCredentialJobsTable holds the schema information for the "model_credential_jobs" table.
	ModelCredentialJobsTable = &schema.Table{
		Name:       "model_credential_jobs",
		Columns:    ModelCredentialJobsColumns,
		PrimaryKey: []*schema.Column{ModelCredentialJobsColumns[0]},
	}
	// ModelCredentialJobItemsColumns holds the columns for the "model_credential_job_items" table.
	ModelCredentialJobItemsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "job_id", Type: field.TypeUUID},
		{Name: "operation_id", Type: field.TypeUUID},
		{Name: "workspace_id", Type: field.TypeUUID},
		{Name: "ordinal", Type: field.TypeInt},
		{Name: "item_ref", Type: field.TypeString, Size: 128},
		{Name: "payload_hash", Type: field.TypeString, Size: 64},
		{Name: "encrypted_input", Type: field.TypeString, Nullable: true, Size: 2147483647},
		{Name: "status", Type: field.TypeString, Size: 16, Default: "queued"},
		{Name: "stage", Type: field.TypeString, Size: 24, Default: "validate"},
		{Name: "credential_id", Type: field.TypeString, Nullable: true, Size: 36},
		{Name: "revision", Type: field.TypeString, Nullable: true, Size: 48},
		{Name: "error_code", Type: field.TypeString, Nullable: true, Size: 64},
		{Name: "retryable", Type: field.TypeBool, Default: false},
		{Name: "attempts", Type: field.TypeInt, Default: 0},
		{Name: "next_run", Type: field.TypeTime},
		{Name: "lease_token", Type: field.TypeString, Nullable: true, Size: 36},
		{Name: "lease_until", Type: field.TypeTime, Nullable: true},
	}
	// ModelCredentialJobItemsTable holds the schema information for the "model_credential_job_items" table.
	ModelCredentialJobItemsTable = &schema.Table{
		Name:       "model_credential_job_items",
		Columns:    ModelCredentialJobItemsColumns,
		PrimaryKey: []*schema.Column{ModelCredentialJobItemsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "modelcredentialjobitem_job_id_ordinal",
				Unique:  true,
				Columns: []*schema.Column{ModelCredentialJobItemsColumns[1], ModelCredentialJobItemsColumns[4]},
			},
			{
				Name:    "modelcredentialjobitem_status_next_run",
				Unique:  false,
				Columns: []*schema.Column{ModelCredentialJobItemsColumns[8], ModelCredentialJobItemsColumns[15]},
			},
			{
				Name:    "modelcredentialjobitem_status_lease_until",
				Unique:  false,
				Columns: []*schema.Column{ModelCredentialJobItemsColumns[8], ModelCredentialJobItemsColumns[17]},
			},
		},
	}
	// EnterpriseObjectsColumns holds the columns for the "enterprise_objects" table.
	EnterpriseObjectsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "bucket_id", Type: field.TypeUUID},
		{Name: "key", Type: field.TypeString},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
		{Name: "content_length", Type: field.TypeInt64},
		{Name: "sha256", Type: field.TypeString},
		{Name: "crc32", Type: field.TypeString},
		{Name: "content_id", Type: field.TypeUUID},
	}
	// EnterpriseObjectsTable holds the schema information for the "enterprise_objects" table.
	EnterpriseObjectsTable = &schema.Table{
		Name:       "enterprise_objects",
		Columns:    EnterpriseObjectsColumns,
		PrimaryKey: []*schema.Column{EnterpriseObjectsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "object_bucket_id_key",
				Unique:  true,
				Columns: []*schema.Column{EnterpriseObjectsColumns[1], EnterpriseObjectsColumns[2]},
			},
		},
	}
	// EnterpriseObjectContentsColumns holds the columns for the "enterprise_object_contents" table.
	EnterpriseObjectContentsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "object_id", Type: field.TypeUUID},
		{Name: "content", Type: field.TypeBytes, Size: 67108864},
		{Name: "created_at", Type: field.TypeTime},
	}
	// EnterpriseObjectContentsTable holds the schema information for the "enterprise_object_contents" table.
	EnterpriseObjectContentsTable = &schema.Table{
		Name:       "enterprise_object_contents",
		Columns:    EnterpriseObjectContentsColumns,
		PrimaryKey: []*schema.Column{EnterpriseObjectContentsColumns[0]},
	}
	// AppDeployPinnedConversationsColumns holds the columns for the "app_deploy_pinned_conversations" table.
	AppDeployPinnedConversationsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "conversation_id", Type: field.TypeUUID},
		{Name: "from_end_user_id", Type: field.TypeString, Size: 255},
		{Name: "from_subject_type", Type: field.TypeString, Size: 32},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployPinnedConversationsTable holds the schema information for the "app_deploy_pinned_conversations" table.
	AppDeployPinnedConversationsTable = &schema.Table{
		Name:       "app_deploy_pinned_conversations",
		Columns:    AppDeployPinnedConversationsColumns,
		PrimaryKey: []*schema.Column{AppDeployPinnedConversationsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "pinnedconversation_tenant_id_app_id_environment_id_conversation_id_from_end_user_id_from_subject_type",
				Unique:  true,
				Columns: []*schema.Column{AppDeployPinnedConversationsColumns[1], AppDeployPinnedConversationsColumns[2], AppDeployPinnedConversationsColumns[3], AppDeployPinnedConversationsColumns[4], AppDeployPinnedConversationsColumns[5], AppDeployPinnedConversationsColumns[6]},
			},
			{
				Name:    "pinnedconversation_tenant_id_app_id_environment_id_from_end_user_id_from_subject_type_created_at",
				Unique:  false,
				Columns: []*schema.Column{AppDeployPinnedConversationsColumns[1], AppDeployPinnedConversationsColumns[2], AppDeployPinnedConversationsColumns[3], AppDeployPinnedConversationsColumns[5], AppDeployPinnedConversationsColumns[6], AppDeployPinnedConversationsColumns[7]},
			},
			{
				Name:    "pinnedconversation_environment_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployPinnedConversationsColumns[3]},
			},
		},
	}
	// PluginAllWorkspacePoliciesColumns holds the columns for the "plugin_all_workspace_policies" table.
	PluginAllWorkspacePoliciesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "plugin_id", Type: field.TypeString, Unique: true},
		{Name: "plugin_unique_identifier", Type: field.TypeString},
		{Name: "source", Type: field.TypeString},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// PluginAllWorkspacePoliciesTable holds the schema information for the "plugin_all_workspace_policies" table.
	PluginAllWorkspacePoliciesTable = &schema.Table{
		Name:       "plugin_all_workspace_policies",
		Columns:    PluginAllWorkspacePoliciesColumns,
		PrimaryKey: []*schema.Column{PluginAllWorkspacePoliciesColumns[0]},
	}
	// PluginGlobalReferencesColumns holds the columns for the "plugin_global_references" table.
	PluginGlobalReferencesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeInt, Increment: true},
		{Name: "plugin_unique_identifier", Type: field.TypeString, Unique: true},
		{Name: "global_tenant_id", Type: field.TypeString, Unique: true},
	}
	// PluginGlobalReferencesTable holds the schema information for the "plugin_global_references" table.
	PluginGlobalReferencesTable = &schema.Table{
		Name:       "plugin_global_references",
		Columns:    PluginGlobalReferencesColumns,
		PrimaryKey: []*schema.Column{PluginGlobalReferencesColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "pluginglobalreference_plugin_unique_identifier_global_tenant_id",
				Unique:  true,
				Columns: []*schema.Column{PluginGlobalReferencesColumns[1], PluginGlobalReferencesColumns[2]},
			},
		},
	}
	// PluginInstanceConfigsColumns holds the columns for the "plugin_instance_configs" table.
	PluginInstanceConfigsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID},
		{Name: "plugin_instance_id", Type: field.TypeString},
		{Name: "plugin_unique_identifier", Type: field.TypeString},
		{Name: "key", Type: field.TypeString, Size: 255},
		{Name: "value", Type: field.TypeString, Size: 2147483647, Default: ""},
		{Name: "saved_value", Type: field.TypeString, Size: 2147483647, Default: ""},
		{Name: "is_dirty", Type: field.TypeBool, Default: false},
		{Name: "config_type", Type: field.TypeEnum, Enums: []string{"resource", "env"}},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// PluginInstanceConfigsTable holds the schema information for the "plugin_instance_configs" table.
	PluginInstanceConfigsTable = &schema.Table{
		Name:       "plugin_instance_configs",
		Columns:    PluginInstanceConfigsColumns,
		PrimaryKey: []*schema.Column{PluginInstanceConfigsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "plugininstanceconfigs_plugin_instance_id",
				Unique:  false,
				Columns: []*schema.Column{PluginInstanceConfigsColumns[1]},
			},
		},
	}
	// ResourceGroupsColumns holds the columns for the "resource_groups" table.
	ResourceGroupsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString},
		{Name: "description", Type: field.TypeString, Default: ""},
		{Name: "enabled", Type: field.TypeBool, Default: false},
		{Name: "token_quota", Type: field.TypeInt64, Default: 0},
		{Name: "token_action", Type: field.TypeInt32, Default: 2},
		{Name: "rpm_limit", Type: field.TypeInt32, Default: 0},
		{Name: "rpm_action", Type: field.TypeInt32, Default: 1},
		{Name: "concurrency_limit", Type: field.TypeInt32, Default: 0},
		{Name: "concurrency_action", Type: field.TypeInt32, Default: 2},
		{Name: "rpm_limit_reached_at", Type: field.TypeTime, Nullable: true},
		{Name: "concurrency_limit_reached_at", Type: field.TypeTime, Nullable: true},
		{Name: "token_limit_reached_at", Type: field.TypeTime, Nullable: true},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// ResourceGroupsTable holds the schema information for the "resource_groups" table.
	ResourceGroupsTable = &schema.Table{
		Name:       "resource_groups",
		Columns:    ResourceGroupsColumns,
		PrimaryKey: []*schema.Column{ResourceGroupsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "resourcegroup_name",
				Unique:  true,
				Columns: []*schema.Column{ResourceGroupsColumns[1]},
			},
		},
	}
	// ResourceGroupAppsColumns holds the columns for the "resource_group_apps" table.
	ResourceGroupAppsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "resource_group_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "app_name", Type: field.TypeString, Default: ""},
		{Name: "app_status", Type: field.TypeInt32, Default: 0},
		{Name: "workspace_id", Type: field.TypeString, Default: ""},
		{Name: "workspace_name", Type: field.TypeString, Default: ""},
		{Name: "created_at", Type: field.TypeTime},
	}
	// ResourceGroupAppsTable holds the schema information for the "resource_group_apps" table.
	ResourceGroupAppsTable = &schema.Table{
		Name:       "resource_group_apps",
		Columns:    ResourceGroupAppsColumns,
		PrimaryKey: []*schema.Column{ResourceGroupAppsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "resourcegroupapp_resource_group_id",
				Unique:  false,
				Columns: []*schema.Column{ResourceGroupAppsColumns[1]},
			},
			{
				Name:    "resourcegroupapp_app_id",
				Unique:  false,
				Columns: []*schema.Column{ResourceGroupAppsColumns[2]},
			},
			{
				Name:    "resourcegroupapp_resource_group_id_app_id",
				Unique:  true,
				Columns: []*schema.Column{ResourceGroupAppsColumns[1], ResourceGroupAppsColumns[2]},
			},
		},
	}
	// ResourceGroupTokenUsageColumns holds the columns for the "resource_group_token_usage" table.
	ResourceGroupTokenUsageColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "resource_group_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "token_count", Type: field.TypeInt64, Default: 0},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// ResourceGroupTokenUsageTable holds the schema information for the "resource_group_token_usage" table.
	ResourceGroupTokenUsageTable = &schema.Table{
		Name:       "resource_group_token_usage",
		Columns:    ResourceGroupTokenUsageColumns,
		PrimaryKey: []*schema.Column{ResourceGroupTokenUsageColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "resourcegrouptokenusage_resource_group_id_app_id",
				Unique:  true,
				Columns: []*schema.Column{ResourceGroupTokenUsageColumns[1], ResourceGroupTokenUsageColumns[2]},
			},
		},
	}
	// AppDeployRevisionCredentialRefsColumns holds the columns for the "app_deploy_revision_credential_refs" table.
	AppDeployRevisionCredentialRefsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "revision_id", Type: field.TypeUUID},
		{Name: "slot_key", Type: field.TypeString, Size: 255},
		{Name: "provider_id", Type: field.TypeString, Size: 255},
		{Name: "category", Type: field.TypeEnum, Enums: []string{"model", "tool"}},
		{Name: "credential_id", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployRevisionCredentialRefsTable holds the schema information for the "app_deploy_revision_credential_refs" table.
	AppDeployRevisionCredentialRefsTable = &schema.Table{
		Name:       "app_deploy_revision_credential_refs",
		Columns:    AppDeployRevisionCredentialRefsColumns,
		PrimaryKey: []*schema.Column{AppDeployRevisionCredentialRefsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "revisioncredentialref_revision_id_slot_key",
				Unique:  true,
				Columns: []*schema.Column{AppDeployRevisionCredentialRefsColumns[1], AppDeployRevisionCredentialRefsColumns[2]},
			},
			{
				Name:    "revisioncredentialref_credential_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRevisionCredentialRefsColumns[5]},
			},
		},
	}
	// AppDeployRevisionEnvValuesColumns holds the columns for the "app_deploy_revision_env_values" table.
	AppDeployRevisionEnvValuesColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "revision_id", Type: field.TypeUUID},
		{Name: "template_id", Type: field.TypeString, Size: 64, Default: ""},
		{Name: "key", Type: field.TypeString, Size: 255, SchemaType: map[string]string{"mysql": "varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"}},
		{Name: "value_type", Type: field.TypeEnum, Enums: []string{"string", "number", "secret", "llm"}},
		{Name: "value_source", Type: field.TypeEnum, Enums: []string{"configured", "last_deployed", "custom"}},
		{Name: "plaintext_value", Type: field.TypeString, Nullable: true, Size: 2147483647},
		{Name: "encrypted_value", Type: field.TypeBytes, Nullable: true, SchemaType: map[string]string{"mysql": "longblob"}},
		{Name: "masked_value", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "plugin_unique_identifier", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployRevisionEnvValuesTable holds the schema information for the "app_deploy_revision_env_values" table.
	AppDeployRevisionEnvValuesTable = &schema.Table{
		Name:       "app_deploy_revision_env_values",
		Columns:    AppDeployRevisionEnvValuesColumns,
		PrimaryKey: []*schema.Column{AppDeployRevisionEnvValuesColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "revisionenvvalue_revision_id_template_id_key",
				Unique:  true,
				Columns: []*schema.Column{AppDeployRevisionEnvValuesColumns[1], AppDeployRevisionEnvValuesColumns[2], AppDeployRevisionEnvValuesColumns[3]},
			},
		},
	}
	// AppDeployRevisionRetirementsColumns holds the columns for the "app_deploy_revision_retirements" table.
	AppDeployRevisionRetirementsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "deployment_id", Type: field.TypeUUID},
		{Name: "revision_id", Type: field.TypeUUID},
		{Name: "generation", Type: field.TypeInt64},
		{Name: "state", Type: field.TypeEnum, Enums: []string{"PENDING", "PRUNED"}},
		{Name: "force_prune_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "pruned_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployRevisionRetirementsTable holds the schema information for the "app_deploy_revision_retirements" table.
	AppDeployRevisionRetirementsTable = &schema.Table{
		Name:       "app_deploy_revision_retirements",
		Columns:    AppDeployRevisionRetirementsColumns,
		PrimaryKey: []*schema.Column{AppDeployRevisionRetirementsColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "revisionretirement_deployment_id_revision_id_generation",
				Unique:  true,
				Columns: []*schema.Column{AppDeployRevisionRetirementsColumns[1], AppDeployRevisionRetirementsColumns[2], AppDeployRevisionRetirementsColumns[3]},
			},
			{
				Name:    "revisionretirement_deployment_id_state",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRevisionRetirementsColumns[1], AppDeployRevisionRetirementsColumns[4]},
			},
			{
				Name:    "revisionretirement_state_force_prune_at",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRevisionRetirementsColumns[4], AppDeployRevisionRetirementsColumns[5]},
			},
		},
	}
	// AppDeployRunnersColumns holds the columns for the "app_deploy_runners" table.
	AppDeployRunnersColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "owner_type", Type: field.TypeEnum, Enums: []string{"environment", "deployment"}},
		{Name: "owner_id", Type: field.TypeUUID},
		{Name: "environment_id", Type: field.TypeUUID},
		{Name: "endpoint", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "join_token_digest", Type: field.TypeString, Size: 255},
		{Name: "last_connected_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "applied_assignment_revision", Type: field.TypeInt64, Default: 0},
		{Name: "applied_regressed_at", Type: field.TypeTime, Nullable: true, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "created_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
		{Name: "updated_at", Type: field.TypeTime, SchemaType: map[string]string{"mysql": "datetime(6)"}},
	}
	// AppDeployRunnersTable holds the schema information for the "app_deploy_runners" table.
	AppDeployRunnersTable = &schema.Table{
		Name:       "app_deploy_runners",
		Columns:    AppDeployRunnersColumns,
		PrimaryKey: []*schema.Column{AppDeployRunnersColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "runner_owner_type_owner_id",
				Unique:  true,
				Columns: []*schema.Column{AppDeployRunnersColumns[1], AppDeployRunnersColumns[2]},
			},
			{
				Name:    "runner_environment_id",
				Unique:  false,
				Columns: []*schema.Column{AppDeployRunnersColumns[3]},
			},
		},
	}
	// SSOUserTokensColumns holds the columns for the "sso_user_tokens" table.
	SSOUserTokensColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "user_id", Type: field.TypeUUID},
		{Name: "encrypted_refresh_token", Type: field.TypeString, Size: 2147483647},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// SSOUserTokensTable holds the schema information for the "sso_user_tokens" table.
	SSOUserTokensTable = &schema.Table{
		Name:       "sso_user_tokens",
		Columns:    SSOUserTokensColumns,
		PrimaryKey: []*schema.Column{SSOUserTokensColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "ssousertoken_user_id",
				Unique:  true,
				Columns: []*schema.Column{SSOUserTokensColumns[1]},
			},
		},
	}
	// SecretKeysColumns holds the columns for the "secret_keys" table.
	SecretKeysColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString, Unique: true, Size: 255},
		{Name: "created_at", Type: field.TypeTime, Default: "CURRENT_TIMESTAMP"},
		{Name: "last_active_at", Type: field.TypeTime, Default: "CURRENT_TIMESTAMP"},
		{Name: "hashed_secret_key", Type: field.TypeString, Nullable: true, Size: 255},
		{Name: "masked_secret_key", Type: field.TypeString, Nullable: true, Size: 255},
	}
	// SecretKeysTable holds the schema information for the "secret_keys" table.
	SecretKeysTable = &schema.Table{
		Name:       "secret_keys",
		Columns:    SecretKeysColumns,
		PrimaryKey: []*schema.Column{SecretKeysColumns[0]},
	}
	// SysSettingsColumns holds the columns for the "sys_settings" table.
	SysSettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "key", Type: field.TypeString},
		{Name: "value", Type: field.TypeString, Size: 2147483647},
		{Name: "last_updated_by", Type: field.TypeUUID},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// SysSettingsTable holds the schema information for the "sys_settings" table.
	SysSettingsTable = &schema.Table{
		Name:       "sys_settings",
		Columns:    SysSettingsColumns,
		PrimaryKey: []*schema.Column{SysSettingsColumns[0]},
	}
	// MfaTotpsColumns holds the columns for the "mfa_totps" table.
	MfaTotpsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "secret", Type: field.TypeString},
		{Name: "status", Type: field.TypeEnum, Enums: []string{"pending", "active"}, Default: "pending"},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "user_id", Type: field.TypeUUID},
	}
	// MfaTotpsTable holds the schema information for the "mfa_totps" table.
	MfaTotpsTable = &schema.Table{
		Name:       "mfa_totps",
		Columns:    MfaTotpsColumns,
		PrimaryKey: []*schema.Column{MfaTotpsColumns[0]},
	}
	// SysUsersColumns holds the columns for the "sys_users" table.
	SysUsersColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "name", Type: field.TypeString},
		{Name: "email", Type: field.TypeString, Unique: true},
		{Name: "password", Type: field.TypeString},
		{Name: "password_salt", Type: field.TypeString},
		{Name: "interface_language", Type: field.TypeString},
		{Name: "timezone", Type: field.TypeString},
		{Name: "status", Type: field.TypeString, Default: "active"},
		{Name: "last_active_at", Type: field.TypeTime, Nullable: true},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
		{Name: "password_changed_at", Type: field.TypeTime, Nullable: true},
		{Name: "password_is_temporary", Type: field.TypeBool, Default: false},
		{Name: "password_strength_cipher", Type: field.TypeString, Nullable: true, Size: 2147483647},
	}
	// SysUsersTable holds the schema information for the "sys_users" table.
	SysUsersTable = &schema.Table{
		Name:       "sys_users",
		Columns:    SysUsersColumns,
		PrimaryKey: []*schema.Column{SysUsersColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "user_status",
				Unique:  false,
				Columns: []*schema.Column{SysUsersColumns[7]},
			},
			{
				Name:    "user_created_at",
				Unique:  false,
				Columns: []*schema.Column{SysUsersColumns[9]},
			},
		},
	}
	// UserMfaSettingsColumns holds the columns for the "user_mfa_settings" table.
	UserMfaSettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "enabled", Type: field.TypeBool, Default: false},
		{Name: "user_id", Type: field.TypeUUID},
	}
	// UserMfaSettingsTable holds the schema information for the "user_mfa_settings" table.
	UserMfaSettingsTable = &schema.Table{
		Name:       "user_mfa_settings",
		Columns:    UserMfaSettingsColumns,
		PrimaryKey: []*schema.Column{UserMfaSettingsColumns[0]},
	}
	// WebAppAcLsColumns holds the columns for the "web_app_ac_ls" table.
	WebAppAcLsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "app_code", Type: field.TypeString},
		{Name: "subject_id", Type: field.TypeUUID},
		{Name: "subject_type", Type: field.TypeEnum, Enums: []string{"account", "group"}},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// WebAppAcLsTable holds the schema information for the "web_app_ac_ls" table.
	WebAppAcLsTable = &schema.Table{
		Name:       "web_app_ac_ls",
		Columns:    WebAppAcLsColumns,
		PrimaryKey: []*schema.Column{WebAppAcLsColumns[0]},
	}
	// WebAppSSOUserTokensColumns holds the columns for the "web_app_sso_user_tokens" table.
	WebAppSSOUserTokensColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "tenant_id", Type: field.TypeUUID},
		{Name: "app_id", Type: field.TypeUUID},
		{Name: "end_user_id", Type: field.TypeUUID},
		{Name: "idp_ref", Type: field.TypeString},
		{Name: "subject", Type: field.TypeString, Nullable: true},
		{Name: "account_id", Type: field.TypeUUID, Nullable: true},
		{Name: "encrypted_refresh_token", Type: field.TypeString, Size: 2147483647},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// WebAppSSOUserTokensTable holds the schema information for the "web_app_sso_user_tokens" table.
	WebAppSSOUserTokensTable = &schema.Table{
		Name:       "web_app_sso_user_tokens",
		Columns:    WebAppSSOUserTokensColumns,
		PrimaryKey: []*schema.Column{WebAppSSOUserTokensColumns[0]},
		Indexes: []*schema.Index{
			{
				Name:    "webappssousertoken_tenant_id_app_id_end_user_id",
				Unique:  true,
				Columns: []*schema.Column{WebAppSSOUserTokensColumns[1], WebAppSSOUserTokensColumns[2], WebAppSSOUserTokensColumns[3]},
			},
		},
	}
	// WebAppSettingsColumns holds the columns for the "web_app_settings" table.
	WebAppSettingsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "app_id", Type: field.TypeUUID, Unique: true},
		{Name: "app_code", Type: field.TypeString},
		{Name: "access_mode", Type: field.TypeEnum, Enums: []string{"public", "private", "private_all", "sso_verified"}},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// WebAppSettingsTable holds the schema information for the "web_app_settings" table.
	WebAppSettingsTable = &schema.Table{
		Name:       "web_app_settings",
		Columns:    WebAppSettingsColumns,
		PrimaryKey: []*schema.Column{WebAppSettingsColumns[0]},
	}
	// WorkspacePermissionsColumns holds the columns for the "workspace_permissions" table.
	WorkspacePermissionsColumns = []*schema.Column{
		{Name: "id", Type: field.TypeUUID, Unique: true},
		{Name: "workspace_id", Type: field.TypeUUID, Unique: true},
		{Name: "allow_member_invite", Type: field.TypeBool, Default: true},
		{Name: "allow_owner_transfer", Type: field.TypeBool, Default: true},
		{Name: "created_at", Type: field.TypeTime},
		{Name: "updated_at", Type: field.TypeTime},
	}
	// WorkspacePermissionsTable holds the schema information for the "workspace_permissions" table.
	WorkspacePermissionsTable = &schema.Table{
		Name:       "workspace_permissions",
		Columns:    WorkspacePermissionsColumns,
		PrimaryKey: []*schema.Column{WorkspacePermissionsColumns[0]},
	}
	// Tables holds all the tables in the schema.
	Tables = []*schema.Table{
		AppDeployAPIKeysTable,
		AppDeployRunnerLogsTable,
		AppSSOSettingsTable,
		MfaBackupCodesTable,
		EnterpriseBucketsTable,
		AppDeployChatMessagesTable,
		AppDeployConversationsTable,
		AppDeployConversationVariablesTable,
		CredentialsTable,
		CredentialPoliciesTable,
		CredentialTenantJoinsTable,
		AppDeployDeploymentsTable,
		AppDeployArtifactsTable,
		AppDeployOperationsTable,
		AppDeployRevisionsTable,
		LicensesTable,
		AppDeployEnvironmentsTable,
		AppDeployEnvironmentAPISettingsTable,
		AppDeployEnvironmentMutationGuardsTable,
		EnvironmentWebAppAclsTable,
		AppDeployEnvironmentWebAppSettingsTable,
		MemberGroupsTable,
		MemberGroupClosuresTable,
		MemberGroupJoinsTable,
		ModelCredentialJobsTable,
		ModelCredentialJobItemsTable,
		EnterpriseObjectsTable,
		EnterpriseObjectContentsTable,
		AppDeployPinnedConversationsTable,
		PluginAllWorkspacePoliciesTable,
		PluginGlobalReferencesTable,
		PluginInstanceConfigsTable,
		ResourceGroupsTable,
		ResourceGroupAppsTable,
		ResourceGroupTokenUsageTable,
		AppDeployRevisionCredentialRefsTable,
		AppDeployRevisionEnvValuesTable,
		AppDeployRevisionRetirementsTable,
		AppDeployRunnersTable,
		SSOUserTokensTable,
		SecretKeysTable,
		SysSettingsTable,
		MfaTotpsTable,
		SysUsersTable,
		UserMfaSettingsTable,
		WebAppAcLsTable,
		WebAppSSOUserTokensTable,
		WebAppSettingsTable,
		WorkspacePermissionsTable,
	}
)

func init() {
	AppDeployAPIKeysTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_api_keys",
	}
	AppDeployRunnerLogsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_runner_logs",
	}
	AppDeployRunnerLogsTable.Annotation.Checks = map[string]string{
		"app_runner_logs_created_at_not_null": "created_at IS NOT NULL",
	}
	AppSSOSettingsTable.Annotation = &entsql.Annotation{
		Table: "app_sso_settings",
	}
	MfaBackupCodesTable.Annotation = &entsql.Annotation{
		Table: "mfa_backup_codes",
	}
	EnterpriseBucketsTable.Annotation = &entsql.Annotation{
		Table: "enterprise_buckets",
	}
	AppDeployChatMessagesTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_chat_messages",
	}
	AppDeployConversationsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_conversations",
	}
	AppDeployConversationVariablesTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_conversation_variables",
	}
	CredentialTenantJoinsTable.ForeignKeys[0].RefTable = CredentialsTable
	AppDeployDeploymentsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_deployments",
	}
	AppDeployArtifactsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_artifacts",
	}
	AppDeployOperationsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_operations",
	}
	AppDeployRevisionsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_revisions",
	}
	LicensesTable.Annotation = &entsql.Annotation{
		Table: "licenses",
	}
	AppDeployEnvironmentsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_environments",
	}
	AppDeployEnvironmentAPISettingsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_environment_api_settings",
	}
	AppDeployEnvironmentMutationGuardsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_environment_mutation_guards",
	}
	EnvironmentWebAppAclsTable.Annotation = &entsql.Annotation{
		Table: "environment_web_app_acls",
	}
	AppDeployEnvironmentWebAppSettingsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_environment_web_app_settings",
	}
	MemberGroupsTable.Annotation = &entsql.Annotation{
		Table: "member_groups",
	}
	MemberGroupClosuresTable.Annotation = &entsql.Annotation{
		Table: "member_group_closures",
	}
	MemberGroupJoinsTable.Annotation = &entsql.Annotation{
		Table: "member_group_joins",
	}
	EnterpriseObjectsTable.Annotation = &entsql.Annotation{
		Table: "enterprise_objects",
	}
	EnterpriseObjectContentsTable.Annotation = &entsql.Annotation{
		Table: "enterprise_object_contents",
	}
	AppDeployPinnedConversationsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_pinned_conversations",
	}
	PluginAllWorkspacePoliciesTable.Annotation = &entsql.Annotation{
		Table: "plugin_all_workspace_policies",
	}
	PluginGlobalReferencesTable.Annotation = &entsql.Annotation{
		Table: "plugin_global_references",
	}
	PluginInstanceConfigsTable.Annotation = &entsql.Annotation{
		Table: "plugin_instance_configs",
	}
	ResourceGroupsTable.Annotation = &entsql.Annotation{
		Table: "resource_groups",
	}
	ResourceGroupAppsTable.Annotation = &entsql.Annotation{
		Table: "resource_group_apps",
	}
	ResourceGroupTokenUsageTable.Annotation = &entsql.Annotation{
		Table: "resource_group_token_usage",
	}
	AppDeployRevisionCredentialRefsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_revision_credential_refs",
	}
	AppDeployRevisionEnvValuesTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_revision_env_values",
	}
	AppDeployRevisionRetirementsTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_revision_retirements",
	}
	AppDeployRunnersTable.Annotation = &entsql.Annotation{
		Table: "app_deploy_runners",
	}
	SecretKeysTable.Annotation = &entsql.Annotation{
		Table: "secret_keys",
	}
	SysSettingsTable.Annotation = &entsql.Annotation{
		Table: "sys_settings",
	}
	MfaTotpsTable.Annotation = &entsql.Annotation{
		Table: "mfa_totps",
	}
	SysUsersTable.Annotation = &entsql.Annotation{
		Table: "sys_users",
	}
	UserMfaSettingsTable.Annotation = &entsql.Annotation{
		Table: "user_mfa_settings",
	}
	WebAppAcLsTable.Annotation = &entsql.Annotation{
		Table: "web_app_ac_ls",
	}
	WebAppSettingsTable.Annotation = &entsql.Annotation{
		Table: "web_app_settings",
	}
	WorkspacePermissionsTable.Annotation = &entsql.Annotation{
		Table: "workspace_permissions",
	}
}

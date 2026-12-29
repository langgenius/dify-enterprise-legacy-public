package data

import (
	"fmt"
	"testing"

	"entgo.io/ent"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	entschema "github.com/langgenius/dify-enterprise/pkg/data/enterprise/schema"
)

func newArtifact(t *testing.T) *appdeploy.Artifact {
	t.Helper()
	artifact := &appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL:  []byte("app:\n  name: demo\n"),
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	return artifact
}

func TestArtifactRepoPersistsContentOnlyColumns(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewArtifactRepo(data.EnterpriseClient())
	tenantID, appID := uuid.New(), uuid.New()
	artifact := newArtifact(t)

	id, err := createArtifactInTx(t.Context(), repo, tenantID, appID, artifact)
	require.NoError(t, err)
	got, err := repo.Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, artifact, got)

	rows, err := data.sqlDB.QueryContext(t.Context(), "PRAGMA table_info(app_deploy_artifacts)")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, rows.Close()) })
	var columns []string
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		require.NoError(t, rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey))
		columns = append(columns, name)
	}
	require.NoError(t, rows.Err())
	require.Subset(t, columns, []string{"id", "tenant_id", "app_id", "kind", "dsl", "dsl_hash", "env_vars", "credentials", "digest", "created_at"})
	require.NotContains(t, columns, "source_version_id")
	require.NotContains(t, columns, "metadata")
	require.NotContains(t, columns, "schema_version")
}

func TestArtifactRepoDeduplicatesByDigest(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewArtifactRepo(data.EnterpriseClient())
	tenantID, appID := uuid.New(), uuid.New()
	firstBuild, secondBuild := newArtifact(t), newArtifact(t)

	firstID, err := createArtifactInTx(t.Context(), repo, tenantID, appID, firstBuild)
	require.NoError(t, err)
	secondID, err := createArtifactInTx(t.Context(), repo, tenantID, appID, secondBuild)
	require.NoError(t, err)
	require.Equal(t, firstID, secondID, "identical content must dedup regardless of which source version produced it")
}

func TestArtifactRepoRefreshesWorkflowTemplateDisplayMetadata(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewArtifactRepo(data.EnterpriseClient())
	tenantID, appID := uuid.New(), uuid.New()
	firstBuild, secondBuild := newArtifact(t), newArtifact(t)
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      uuid.NewString(),
		SourceWorkflowID: uuid.NewString(),
		SourceVersion:    "2026-08-29",
		DSL:              []byte("app:\n  name: child\n"),
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	firstBuild.WorkflowTemplates = []appdeploy.WorkflowTemplate{template}
	firstBuild.Digest = firstBuild.ComputeDigest()
	template.SourceAppName = "Child App"
	secondBuild.WorkflowTemplates = []appdeploy.WorkflowTemplate{template}
	secondBuild.Digest = secondBuild.ComputeDigest()
	require.Equal(t, firstBuild.Digest, secondBuild.Digest)

	firstID, err := createArtifactInTx(t.Context(), repo, tenantID, appID, firstBuild)
	require.NoError(t, err)
	secondID, err := createArtifactInTx(t.Context(), repo, tenantID, appID, secondBuild)
	require.NoError(t, err)
	got, err := repo.Get(t.Context(), secondID)
	require.NoError(t, err)

	require.Equal(t, firstID, secondID)
	require.Equal(t, "Child App", got.WorkflowTemplates[0].SourceAppName)
}

func TestArtifactRepoPersistsDSLAbovePreviousLimit(t *testing.T) {
	data, _ := newTestData(t)
	artifact := newArtifact(t)
	artifact.DSL = make([]byte, (10<<20)+1)
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()

	id, err := createArtifactInTx(t.Context(), NewArtifactRepo(data.EnterpriseClient()), uuid.New(), uuid.New(), artifact)
	require.NoError(t, err)
	got, err := NewArtifactRepo(data.EnterpriseClient()).Get(t.Context(), id)
	require.NoError(t, err)
	require.Equal(t, artifact.DSLHash, got.DSLHash)
}

func TestAppDeployTablesHaveNoForeignKeys(t *testing.T) {
	data, _ := newTestData(t)
	tables := []string{
		"app_deploy_deployments",
		"app_deploy_revisions",
		"app_deploy_artifacts",
		"app_deploy_environment_mutation_guards",
		"app_deploy_revision_env_values",
		"app_deploy_revision_credential_refs",
		"app_deploy_runners",
		"app_deploy_runner_logs",
		"app_deploy_conversations",
		"app_deploy_chat_messages",
		"app_deploy_conversation_variables",
	}
	for _, table := range tables {
		t.Run(table, func(t *testing.T) {
			rows, err := data.sqlDB.QueryContext(t.Context(), fmt.Sprintf("PRAGMA foreign_key_list(%s)", table))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, rows.Close()) })
			require.False(t, rows.Next())
			require.NoError(t, rows.Err())
		})
	}
}

func TestAppDeploySchemasDeclareNoEdges(t *testing.T) {
	schemas := []interface{ Edges() []ent.Edge }{
		entschema.Deployment{},
		entschema.DeploymentRevision{},
		entschema.DeploymentArtifact{},
		entschema.EnvironmentMutationGuard{},
		entschema.RevisionEnvValue{},
		entschema.RevisionCredentialRef{},
		entschema.Runner{},
		entschema.AppRunnerLog{},
		entschema.Conversation{},
		entschema.ChatMessage{},
		entschema.ConversationVariable{},
	}
	for _, schema := range schemas {
		require.Empty(t, schema.Edges())
	}
}

func TestArtifactRepoRoundTripsWorkflowDependencies(t *testing.T) {
	data, _ := newTestData(t)
	repo := NewArtifactRepo(data.EnterpriseClient())
	artifact := newArtifact(t)
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      uuid.NewString(),
		SourceWorkflowID: uuid.NewString(),
		SourceVersion:    "2026-08-01",
		DSL:              []byte("app:\n  name: order\n"),
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	artifact.WorkflowTemplates = []appdeploy.WorkflowTemplate{template}
	artifact.WorkflowToolBindings = []appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-1", CalleeTemplateID: template.ID}}
	artifact.EnvVars = []appdeploy.EnvVarDeclaration{
		{Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: template.ID, Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString},
	}
	artifact.Digest = artifact.ComputeDigest()

	id, err := createArtifactInTx(t.Context(), repo, uuid.New(), uuid.New(), artifact)
	require.NoError(t, err)
	got, err := repo.Get(t.Context(), id)

	require.NoError(t, err)
	require.Equal(t, artifact, got)
}

func TestArtifactRepoRejectsAToolBindingWithNoTemplate(t *testing.T) {
	data, _ := newTestData(t)
	artifact := newArtifact(t)
	artifact.WorkflowToolBindings = []appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-1", CalleeTemplateID: "missing"}}
	artifact.Digest = artifact.ComputeDigest()

	_, err := createArtifactInTx(t.Context(), NewArtifactRepo(data.EnterpriseClient()), uuid.New(), uuid.New(), artifact)

	require.ErrorIs(t, err, biz.ErrArtifactCorrupted)
}

package biz_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

var (
	optionsTemplateAppID      = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	optionsTemplateWorkflowID = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	optionsTemplate           = newOptionsTemplate()
	optionsTemplateID         = optionsTemplate.ID
)

func newOptionsTemplate() appdeploy.WorkflowTemplate {
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      optionsTemplateAppID.String(),
		SourceWorkflowID: optionsTemplateWorkflowID.String(),
		SourceVersion:    "v1",
		DSL:              []byte("app:\n  name: order\n"),
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	return template
}

type deploymentOptionsWorkflowAppMetadataRepo struct{}

func (deploymentOptionsWorkflowAppMetadataRepo) Get(context.Context, uuid.UUID, uuid.UUID) (*biz.WorkflowAppMetadata, error) {
	return &biz.WorkflowAppMetadata{Name: "options", Mode: workflow.TypeWorkflow}, nil
}

type deploymentOptionsPublishedWorkflowSource struct{ workflow.PublishedReader }

func (deploymentOptionsPublishedWorkflowSource) GetPublished(_ context.Context, _, _, id uuid.UUID) (*workflow.DifyWorkflow, error) {
	return &workflow.DifyWorkflow{ID: id.String(), AppType: workflow.TypeWorkflow, Version: "v1"}, nil
}

type deploymentOptionsExporter struct{}

func (deploymentOptionsExporter) ExportApp(context.Context, dsl.ExportAppCmd) (*dsl.ExportedApp, error) {
	return &dsl.ExportedApp{DSL: []byte(`app:
  name: options
workflow:
  environment_variables:
    - name: TOKEN
      value_type: secret
    - name: REGION
      value_type: string
    - name: LEGACY
      value_type: secret
  graph:
    nodes:
      - id: tool-1
        data:
          type: tool
          provider_id: langgenius/google/google
          provider_type: plugin
`)}, nil
}

type deploymentOptionsDeclarations struct{}

func (deploymentOptionsDeclarations) Tool(context.Context, uuid.UUID, dsl.ProviderIdentity) (*biz.ToolDeclaration, error) {
	return &biz.ToolDeclaration{ProviderID: "langgenius/google/google", HasCredentialsSchema: true}, nil
}

func (deploymentOptionsDeclarations) Model(context.Context, uuid.UUID, dsl.ProviderIdentity) (*biz.ModelDeclaration, error) {
	return nil, nil
}

type deploymentOptionsCredentials struct {
	credentialID uuid.UUID
}

func (c deploymentOptionsCredentials) ListResolvable(context.Context, uuid.UUID, appdeploy.CredentialSlot) ([]biz.VisibleCredential, error) {
	return []biz.VisibleCredential{{ID: c.credentialID, ProviderID: "langgenius/google/google", Category: appdeploy.PluginCategoryTool}}, nil
}

func (deploymentOptionsCredentials) CustomCredentialAllowed(context.Context, appdeploy.CredentialSlot) (bool, error) {
	return true, nil
}

func TestDeploymentOptionsUsesLatestSucceededRevisionFromScopedRepositories(t *testing.T) {
	td := newTestData(t)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	tenantID, appID, environmentID := uuid.New(), uuid.New(), uuid.New()
	credentialID := uuid.New()
	deployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: environmentID,
	})

	createdAt := time.Date(2026, time.August, 1, 12, 0, 0, 0, time.UTC)
	seedSucceededOptionsRevision(t, td.enterprise, artifacts, revisions, tenantID, appID, deployment.ID, createdAt, "old", uuid.New())
	latestID := seedSucceededOptionsRevision(t, td.enterprise, artifacts, revisions, tenantID, appID, deployment.ID, createdAt.Add(time.Minute), "us-east-1", credentialID)
	foreignTenantID := uuid.New()
	foreignDeployment := createDeployment(t, deployments, biz.DeploymentRef{
		TenantID: foreignTenantID, AppID: appID, EnvironmentID: environmentID,
	})
	seedSucceededOptionsRevision(t, td.enterprise, artifacts, revisions, foreignTenantID, appID, foreignDeployment.ID, createdAt.Add(time.Hour), "foreign", uuid.New())

	builder := biz.NewWorkflowBuilder(
		deploymentOptionsPublishedWorkflowSource{},
		deploymentOptionsExporter{},
		biz.NewRuntimeRequirementsBuilder(deploymentOptionsDeclarations{}),
		nil,
		deploymentOptionsWorkflowAppMetadataRepo{},
	)
	uc := biz.NewDeploymentOptionsUsecase(deployments, revisions, artifacts, builder, deploymentOptionsCredentials{credentialID: credentialID})
	options, err := uc.Options(t.Context(), biz.OptionsQuery{
		TenantID: tenantID, AppID: appID, SourceVersionID: uuid.New(), EnvironmentID: environmentID,
	})
	require.NoError(t, err)
	require.Len(t, options.EnvironmentVariableGroups, 1)
	require.Len(t, options.EnvironmentVariableGroups[0].Slots, 3)
	require.Equal(t, "sk-123************bc", options.EnvironmentVariableGroups[0].Slots[0].LastDeployedValue)
	require.Equal(t, "us-east-1", options.EnvironmentVariableGroups[0].Slots[1].LastDeployedValue,
		"a template value must not shadow the root value of the same name")
	require.Equal(t, "********************", options.EnvironmentVariableGroups[0].Slots[2].LastDeployedValue)
	require.Equal(t, credentialID, *options.CredentialSlots[0].LastDeployedCredentialID)

	last, err := revisions.LastSucceededSource(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, latestID, last.ID)
	envValues, err := revisions.ListEnvValues(t.Context(), latestID)
	require.NoError(t, err)
	require.Equal(t, []string{"LEGACY", "REGION", "TOKEN"}, []string{envValues[0].Key, envValues[1].Key, envValues[2].Key})
	require.Equal(t, optionsTemplateID, envValues[3].TemplateID)
	refs, err := revisions.ListCredentialRefs(t.Context(), latestID)
	require.NoError(t, err)
	require.Equal(t, []string{
		string(appdeploy.PluginCategoryTool) + ":langgenius/google/google",
		"zzz:unused",
	}, []string{refs[0].SlotKey, refs[1].SlotKey})
}

func seedSucceededOptionsRevision(
	t *testing.T,
	enterprise basedata.EnterpriseClient,
	artifacts biz.ArtifactRepo,
	revisions biz.DeploymentRevisionRepo,
	tenantID, appID, deploymentID uuid.UUID,
	createdAt time.Time,
	region string,
	credentialID uuid.UUID,
) uuid.UUID {
	t.Helper()
	artifact := &appdeploy.Artifact{
		Kind:              appdeploy.KindWorkflow,
		DSL:               []byte("app:\n  name: options\n"),
		WorkflowTemplates: []appdeploy.WorkflowTemplate{optionsTemplate},
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	artifactID := createArtifactInTx(t, artifacts, tenantID, appID, artifact)
	revisionID := uuid.New()
	envValues := []*biz.RevisionEnvValue{
		{ID: uuid.New(), RevisionID: revisionID, Key: "TOKEN", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceCustom, EncryptedValue: []byte("ciphertext"), MaskedValue: "sk-123************bc", CreatedAt: createdAt},
		{ID: uuid.New(), RevisionID: revisionID, Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: region, CreatedAt: createdAt},
		{ID: uuid.New(), RevisionID: revisionID, Key: "LEGACY", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceCustom, EncryptedValue: []byte("ciphertext"), CreatedAt: createdAt},
		{ID: uuid.New(), RevisionID: revisionID, TemplateID: optionsTemplateID, Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceConfigured, PlaintextValue: "template-" + region, CreatedAt: createdAt},
	}
	providerID := "langgenius/google/google"
	refs := []*biz.RevisionCredential{
		{
			ID: uuid.New(), RevisionID: revisionID,
			SlotKey:    string(appdeploy.PluginCategoryTool) + ":" + providerID,
			ProviderID: providerID, Category: appdeploy.PluginCategoryTool,
			CredentialID: credentialID, CreatedAt: createdAt,
		},
		{
			ID: uuid.New(), RevisionID: revisionID, SlotKey: "zzz:unused",
			ProviderID: "unused", Category: appdeploy.PluginCategoryTool,
			CredentialID: uuid.New(), CreatedAt: createdAt,
		},
	}
	revision := &biz.DeploymentRevision{
		ID: revisionID, DeploymentID: deploymentID, OperationID: uuid.New(), Status: appdeploy.RevisionStatusPreparing,
		Target: &biz.DeploymentTarget{ArtifactID: artifactID, SourceVersionID: uuid.New(), Kind: appdeploy.KindWorkflow}, CreatedAt: createdAt,
	}
	require.NoError(t, basedata.WithTx(t.Context(), revisions, func(ctx context.Context, tx biz.DeploymentRevisionTxRepo) error {
		return tx.Create(ctx, revision, envValues, refs)
	}))
	forceRevisionReady(t, enterprise, revisionID)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID: revisionID, ServingAssignmentGeneration: 1, FinalizedAt: createdAt,
	}))
	return revisionID
}

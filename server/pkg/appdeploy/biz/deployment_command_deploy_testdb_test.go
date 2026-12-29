package biz_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entartifact "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentartifact"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

const (
	deployTestGoogleProvider    = "langgenius/google/google"
	deployTestOpenAIProvider    = "langgenius/openai/openai"
	deployTestAnthropicProvider = "langgenius/anthropic/anthropic"
	deployTestOpenAIPlugin      = "langgenius/openai:1.0.0@11111111111111111111111111111111"
	deployTestAnthropicPlugin   = "langgenius/anthropic:1.0.0@22222222222222222222222222222222"
	deployTestAnthropicModel    = `{"provider":"langgenius/anthropic/anthropic","name":"claude-3","mode":"chat"}`
)

const deployTestDSL = `app:
  name: deploy
  mode: workflow
workflow:
  environment_variables:
    - name: API_KEY
      value_type: secret
    - name: MODEL
      value: '{"provider":"langgenius/openai/openai","name":"gpt-4o","mode":"chat"}'
      value_type: llm
    - name: REGION
      value: us
      value_type: string
  graph:
    nodes:
      - id: start-1
        data:
          type: start
      - id: llm-1
        data:
          type: llm
          model_selector: [env, MODEL]
          model: {provider: langgenius/openai/openai, name: gpt-4o, mode: chat, model_type: llm}
      - id: tool-1
        data:
          type: tool
          provider_id: langgenius/google/google
          provider_type: plugin
          tool_name: search
`

type deployTestPublishedReader struct {
	workflow.PublishedReader
	byID map[uuid.UUID]*workflow.DifyWorkflow
}

func (r deployTestPublishedReader) GetPublished(_ context.Context, _, _, workflowID uuid.UUID) (*workflow.DifyWorkflow, error) {
	wf, ok := r.byID[workflowID]
	if !ok {
		return nil, workflow.ErrWorkflowNotFound
	}
	return wf, nil
}

type deployTestExporter struct{ dsl []byte }

func (e deployTestExporter) ExportApp(context.Context, dsl.ExportAppCmd) (*dsl.ExportedApp, error) {
	return &dsl.ExportedApp{DSL: e.dsl}, nil
}

type deployTestDeclarations struct{}

func (deployTestDeclarations) Tool(_ context.Context, _ uuid.UUID, provider dsl.ProviderIdentity) (*biz.ToolDeclaration, error) {
	return &biz.ToolDeclaration{ProviderID: provider.FullID, HasCredentialsSchema: true}, nil
}

func (deployTestDeclarations) Model(_ context.Context, _ uuid.UUID, provider dsl.ProviderIdentity) (*biz.ModelDeclaration, error) {
	plugins := map[string]string{
		deployTestOpenAIProvider:    deployTestOpenAIPlugin,
		deployTestAnthropicProvider: deployTestAnthropicPlugin,
	}
	plugin, ok := plugins[provider.FullID]
	if !ok {
		return nil, nil
	}
	return &biz.ModelDeclaration{
		ProviderID:             provider.FullID,
		PluginUniqueIdentifier: plugin,
		SupportedModelTypes:    []string{"llm"},
	}, nil
}

type deployTestAppMetadataRepo struct{}

func (deployTestAppMetadataRepo) Get(context.Context, uuid.UUID, uuid.UUID) (*biz.WorkflowAppMetadata, error) {
	return &biz.WorkflowAppMetadata{Name: "deploy", Mode: workflow.TypeWorkflow}, nil
}

type deployTestCredentialCatalog struct {
	credentials []biz.VisibleCredential
}

func (r deployTestCredentialCatalog) ListResolvable(context.Context, uuid.UUID, appdeploy.CredentialSlot) ([]biz.VisibleCredential, error) {
	return r.credentials, nil
}

func (deployTestCredentialCatalog) CustomCredentialAllowed(context.Context, appdeploy.CredentialSlot) (bool, error) {
	return true, nil
}

type deployWorkflowFixture struct {
	repos           deploymentCommandTestRepos
	builder         *biz.WorkflowBuilder
	lifecycle       *biz.DeploymentLifecycle
	commands        *biz.DeploymentCommandUsecase
	tenantID        uuid.UUID
	appID           uuid.UUID
	sourceVersionID uuid.UUID
	environment     *biz.Environment
	credentialID    uuid.UUID
	converge        *recordingConvergeRequester
}

func newDeployWorkflowFixture(t *testing.T, mode appdeploy.EnvironmentMode) *deployWorkflowFixture {
	t.Helper()
	repos := newDeploymentCommandTestRepos(t)
	environment := newTestEnvironment(uuid.New(), "production", appdeploy.EnvironmentStatusReady)
	environment.Mode = mode
	createEnvironmentInTx(t, repos.environments, environment, seedCPUQuota)
	sourceVersionID := uuid.New()
	credentialID := uuid.New()
	versionNumber := int32(7)
	builder := biz.NewWorkflowBuilder(
		deployTestPublishedReader{byID: map[uuid.UUID]*workflow.DifyWorkflow{
			sourceVersionID: {
				ID:            sourceVersionID.String(),
				AppType:       workflow.TypeWorkflow,
				Version:       "v1",
				MarkedName:    "first",
				VersionNumber: &versionNumber,
			},
		}},
		deployTestExporter{dsl: []byte(deployTestDSL)},
		biz.NewRuntimeRequirementsBuilder(deployTestDeclarations{}),
		nil,
		deployTestAppMetadataRepo{},
	)
	routes, _, _ := newRecordingRouteUsecase(t)
	lifecycle := newTestDeploymentLifecycle(
		repos.deployments, repos.revisions, repos.operations, repos.artifacts, repos.runners, routes)
	drafts := biz.NewDeploymentDraftBuilder(biz.DeploymentDraftBuilderParams{
		RuntimeRequirements: biz.NewRuntimeRequirementsBuilder(deployTestDeclarations{}),
		Credentials: deployTestCredentialCatalog{credentials: []biz.VisibleCredential{
			{ID: credentialID, ProviderID: deployTestGoogleProvider, Category: appdeploy.PluginCategoryTool},
		}},
		Revisions: repos.revisions,
		Artifacts: repos.artifacts,
		Cipher:    materializerCipher{},
	})
	converge := &recordingConvergeRequester{}
	commands := biz.NewDeploymentCommandUsecase(biz.DeploymentCommandUsecaseParams{
		Deployments:  repos.deployments,
		Revisions:    repos.revisions,
		Operations:   repos.operations,
		Lifecycle:    lifecycle,
		Environments: repos.environments,
		Builder:      builder,
		Drafts:       drafts,
		Converge:     converge,
		CPULimiter:   fakeAppRunnerCPULimiter{limit: seedCPUQuota},
		Logger:       discardLogger(),
	})
	return &deployWorkflowFixture{
		repos:           repos,
		builder:         builder,
		lifecycle:       lifecycle,
		commands:        commands,
		tenantID:        uuid.New(),
		appID:           uuid.New(),
		sourceVersionID: sourceVersionID,
		environment:     environment,
		credentialID:    credentialID,
		converge:        converge,
	}
}

func (f *deployWorkflowFixture) ref() biz.DeploymentRef {
	return biz.DeploymentRef{TenantID: f.tenantID, AppID: f.appID, EnvironmentID: f.environment.ID}
}

func (f *deployWorkflowFixture) googleSelection() []biz.CredentialSelection {
	return []biz.CredentialSelection{{
		ProviderID: deployTestGoogleProvider, Category: appdeploy.PluginCategoryTool, CredentialID: f.credentialID,
	}}
}

func (f *deployWorkflowFixture) deploy(
	t *testing.T,
	envVars []biz.EnvVarInput,
	credentials []biz.CredentialSelection,
) (*biz.DeploymentRevision, error) {
	t.Helper()
	return f.commands.DeployWorkflow(t.Context(), biz.DeployWorkflowCmd{
		TenantID: f.tenantID, TenantName: "Workspace",
		OperatorID: uuid.New(), OperatorType: biz.DeploymentOperatorTypeAccount, OperatorName: "Ming",
		AppID: f.appID, AppName: "App", EnvironmentID: f.environment.ID, SourceVersionID: f.sourceVersionID,
		EnvVarGroups: []biz.WorkflowEnvVarInputGroup{{WorkflowID: f.sourceVersionID, EnvVars: envVars}},
		Credentials:  credentials,
	})
}

func (f *deployWorkflowFixture) cutOver(t *testing.T, revision *biz.DeploymentRevision) {
	t.Helper()
	result, err := applyPreparationReport(t, f.lifecycle, f.repos.deployments, biz.PreparationReceipt{
		DeploymentID:         revision.DeploymentID,
		RevisionID:           revision.ID,
		AssignmentGeneration: currentGeneration(t, f.repos.deployments, revision.DeploymentID),
	})
	require.NoError(t, err)
	require.Equal(t, biz.LifecycleDispositionChanged, result.Disposition)
}

func (f *deployWorkflowFixture) storedRevision(t *testing.T, id uuid.UUID) *biz.DeploymentRevision {
	t.Helper()
	revision, err := f.repos.revisions.Get(t.Context(), id)
	require.NoError(t, err)
	return revision
}

func (f *deployWorkflowFixture) storedOperation(t *testing.T, id uuid.UUID) *biz.DeploymentOperation {
	t.Helper()
	operation, err := f.repos.operations.Get(t.Context(), id)
	require.NoError(t, err)
	return operation
}

func (f *deployWorkflowFixture) storedDeployment(t *testing.T) *biz.Deployment {
	t.Helper()
	deployment, err := f.repos.deployments.GetByRef(t.Context(), f.ref())
	require.NoError(t, err)
	return deployment
}

func (f *deployWorkflowFixture) envValues(t *testing.T, revisionID uuid.UUID) []*biz.RevisionEnvValue {
	t.Helper()
	values, err := f.repos.revisions.ListEnvValues(t.Context(), revisionID)
	require.NoError(t, err)
	require.Len(t, values, 3)
	require.Equal(t, []string{"API_KEY", "MODEL", "REGION"}, []string{values[0].Key, values[1].Key, values[2].Key})
	return values
}

func (f *deployWorkflowFixture) artifactCount(t *testing.T) int {
	t.Helper()
	count, err := (*enterpriseent.Client)(f.repos.enterprise).DeploymentArtifact.Query().
		Where(entartifact.AppID(f.appID)).
		Count(t.Context())
	require.NoError(t, err)
	return count
}

func customInput(key, rawJSON string) biz.EnvVarInput {
	return biz.EnvVarInput{Key: key, Value: json.RawMessage(rawJSON), ValueSource: appdeploy.EnvVarValueSourceCustom}
}

func lastDeployedInput(key string) biz.EnvVarInput {
	return biz.EnvVarInput{Key: key, ValueSource: appdeploy.EnvVarValueSourceLastDeployed}
}

func requireVersionSnapshot(t *testing.T, operation *biz.DeploymentOperation, environmentName, dslHash string) {
	t.Helper()
	require.Equal(t, environmentName, *operation.EnvironmentName)
	require.Equal(t, "v1", *operation.SourceVersion)
	require.Equal(t, "first", *operation.SourceVersionName)
	require.Equal(t, int32(7), *operation.SourceVersionNumber)
	require.Equal(t, dslHash, *operation.SourceDSLHash)
}

func TestDeployWorkflowStagesTheDraftAndReusesTheArtifact(t *testing.T) {
	f := newDeployWorkflowFixture(t, appdeploy.EnvironmentModeShared)

	revision, err := f.deploy(t, []biz.EnvVarInput{
		customInput("API_KEY", `"sk-live-1234567890"`),
		customInput("MODEL", deployTestAnthropicModel),
		customInput("REGION", `"eu"`),
	}, f.googleSelection())
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusPreparing, revision.Status)

	stored := f.storedRevision(t, revision.ID)
	require.Equal(t, f.sourceVersionID, stored.Target.SourceVersionID)
	require.Equal(t, appdeploy.KindWorkflow, stored.Target.Kind)
	require.NotNil(t, stored.Target.MemoryMessageLimit)
	require.NotNil(t, stored.Target.FilePolicy)
	artifact, err := f.repos.artifacts.Get(t.Context(), stored.Target.ArtifactID)
	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: deployTestGoogleProvider, Category: appdeploy.PluginCategoryTool,
	}}, artifact.CredentialSlots)
	require.Equal(t, artifact.ComputeDigest(), artifact.Digest)

	operation := f.storedOperation(t, revision.OperationID)
	require.Equal(t, biz.DeploymentOperationStatusDeploying, operation.Status)
	requireVersionSnapshot(t, operation, f.environment.Name, artifact.DSLHash)

	values := f.envValues(t, revision.ID)
	require.Equal(t, appdeploy.EnvVarValueSourceCustom, values[0].ValueSource)
	require.Empty(t, values[0].PlaintextValue)
	require.Equal(t, []byte("sk-live-1234567890"), values[0].EncryptedValue)
	require.Equal(t, "sk-liv************90", values[0].MaskedValue)
	require.JSONEq(t,
		`{"provider":"langgenius/anthropic/anthropic","name":"claude-3","mode":"chat","completion_params":null}`,
		values[1].PlaintextValue)
	require.Equal(t, deployTestAnthropicPlugin, values[1].PluginUniqueIdentifier)
	require.Equal(t, "eu", values[2].PlaintextValue)
	require.Empty(t, values[2].PluginUniqueIdentifier)

	refs, err := f.repos.revisions.ListCredentialRefs(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, "tool:"+deployTestGoogleProvider, refs[0].SlotKey)
	require.Equal(t, f.credentialID, refs[0].CredentialID)

	deployment := f.storedDeployment(t)
	require.Equal(t, revision.ID, *deployment.CandidateRevisionID)
	require.Nil(t, deployment.ServingRevisionID)

	f.cutOver(t, revision)
	redeployed, err := f.deploy(t, []biz.EnvVarInput{
		lastDeployedInput("API_KEY"),
		customInput("MODEL", deployTestAnthropicModel),
		lastDeployedInput("REGION"),
	}, f.googleSelection())
	require.NoError(t, err)
	require.NotEqual(t, revision.ID, redeployed.ID)

	require.Equal(t, stored.Target.ArtifactID, f.storedRevision(t, redeployed.ID).Target.ArtifactID)
	require.Equal(t, 1, f.artifactCount(t))
	requireVersionSnapshot(t, f.storedOperation(t, redeployed.OperationID), f.environment.Name, artifact.DSLHash)
	reused := f.envValues(t, redeployed.ID)
	require.Equal(t, appdeploy.EnvVarValueSourceLastDeployed, reused[0].ValueSource)
	require.Equal(t, values[0].EncryptedValue, reused[0].EncryptedValue)
	require.Equal(t, values[0].MaskedValue, reused[0].MaskedValue)
	require.Equal(t, deployTestAnthropicPlugin, reused[1].PluginUniqueIdentifier)
	require.Equal(t, appdeploy.EnvVarValueSourceLastDeployed, reused[2].ValueSource)
	require.Equal(t, "eu", reused[2].PlaintextValue)
	deployment = f.storedDeployment(t)
	require.Equal(t, revision.ID, *deployment.ServingRevisionID)
	require.Equal(t, redeployed.ID, *deployment.CandidateRevisionID)
}

func TestDeployWorkflowRequestsIsolatedConvergenceAfterStaging(t *testing.T) {
	f := newDeployWorkflowFixture(t, appdeploy.EnvironmentModeIsolated)

	_, err := f.deploy(t, []biz.EnvVarInput{
		customInput("API_KEY", `"sk-live-1234567890"`),
		customInput("MODEL", deployTestAnthropicModel),
		customInput("REGION", `"eu"`),
	}, f.googleSelection())

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{f.environment.ID}, f.converge.pokes)
}

// A deploy that fails after the build still records the version it tried to
// deploy, so the failed operation names it in the console history.
func TestDeployWorkflowRecordsTheVersionOnAFailedOperation(t *testing.T) {
	f := newDeployWorkflowFixture(t, appdeploy.EnvironmentModeIsolated)
	build, err := f.builder.Build(t.Context(), f.tenantID, f.appID, f.sourceVersionID)
	require.NoError(t, err)

	_, err = f.deploy(t, []biz.EnvVarInput{
		customInput("API_KEY", `"sk-live-1234567890"`),
		customInput("MODEL", deployTestAnthropicModel),
		customInput("REGION", `"eu"`),
	}, nil)

	require.ErrorIs(t, err, biz.ErrSlotUnsatisfied)
	failure, ok := biz.AsDeploymentFailure(err)
	require.True(t, ok)
	require.Equal(t, biz.DeploymentOperationFailureCodeRequiredConfigurationMissing, failure.Code())
	operation := latestDeploymentCommandOperation(t, f.repos.operations, f.environment.ID)
	require.Equal(t, biz.DeploymentOperationStatusFailed, operation.Status)
	require.Equal(t, biz.DeploymentOperationFailureCodeRequiredConfigurationMissing, *operation.FailureCode)
	requireVersionSnapshot(t, operation, f.environment.Name, build.Artifact.DSLHash)
	_, err = f.repos.deployments.GetByRef(t.Context(), f.ref())
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
	require.Zero(t, f.artifactCount(t))
	require.Empty(t, f.converge.pokes)
}

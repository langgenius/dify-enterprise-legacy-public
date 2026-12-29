package biz

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type deploymentModelDeclarations struct {
	models map[string]*ModelDeclaration
}

func (deploymentModelDeclarations) Tool(context.Context, uuid.UUID, dsl.ProviderIdentity) (*ToolDeclaration, error) {
	return nil, nil
}

func (d deploymentModelDeclarations) Model(_ context.Context, _ uuid.UUID, provider dsl.ProviderIdentity) (*ModelDeclaration, error) {
	return d.models[provider.FullID], nil
}

func draftBuilderWithModels(models map[string]*ModelDeclaration) *DeploymentDraftBuilder {
	return &DeploymentDraftBuilder{
		requirements: NewRuntimeRequirementsBuilder(deploymentModelDeclarations{models: models}),
	}
}

func TestScopedEnvVarInputsRejectsUnknownAndDuplicateWorkflowGroups(t *testing.T) {
	workflowID := uuid.New()
	scopes := map[string]WorkflowScope{"child": {WorkflowID: workflowID}}

	_, err := scopedEnvVarInputs([]WorkflowEnvVarInputGroup{{WorkflowID: uuid.New()}}, scopes)
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = scopedEnvVarInputs([]WorkflowEnvVarInputGroup{
		{WorkflowID: workflowID},
		{WorkflowID: workflowID},
	}, scopes)
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestScopedEnvVarInputsMapsWorkflowIDToTemplateScope(t *testing.T) {
	rootID := uuid.New()
	childID := uuid.New()
	inputs, err := scopedEnvVarInputs([]WorkflowEnvVarInputGroup{
		{WorkflowID: rootID, EnvVars: []EnvVarInput{{Key: "REGION"}}},
		{WorkflowID: childID, EnvVars: []EnvVarInput{{Key: "REGION"}}},
	}, map[string]WorkflowScope{
		rootTemplateID: {WorkflowID: rootID, Root: true},
		"child":        {WorkflowID: childID},
	})

	require.NoError(t, err)
	require.Equal(t, rootTemplateID, inputs[0].templateID)
	require.Equal(t, "child", inputs[1].templateID)
}

func resolveTestModelBindings(
	t *testing.T,
	command *DeploymentDraftBuilder,
	artifact *appdeploy.Artifact,
	values []*RevisionEnvValue,
) (modelBindings, error) {
	t.Helper()
	selections, err := llmSelections(values)
	if err != nil {
		return modelBindings{}, err
	}
	return command.resolveModelBindings(t.Context(), uuid.New(), parsedBuild(t, artifact), selections)
}

func parsedBuild(t *testing.T, artifact *appdeploy.Artifact) *WorkflowBuild {
	t.Helper()
	modelRefs := make(map[string][]dsl.ModelRef)
	parsed, err := dsl.ParseApp(artifact.DSL)
	require.NoError(t, err)
	modelRefs[rootTemplateID] = parsed.Models
	for _, template := range artifact.WorkflowTemplates {
		parsed, err := dsl.ParseApp(template.DSL)
		require.NoError(t, err)
		modelRefs[template.ID] = parsed.Models
	}
	return &WorkflowBuild{Artifact: artifact, ModelRefs: modelRefs}
}

func TestResolveModelBindingsMergesDynamicLLMProviders(t *testing.T) {
	openAI := appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}
	tool := appdeploy.CredentialSlot{ProviderID: "langgenius/github/github", Category: appdeploy.PluginCategoryTool}
	artifact := &appdeploy.Artifact{
		CredentialSlots: []appdeploy.CredentialSlot{tool, openAI},
		DSL: []byte(`workflow:
  graph:
    nodes:
      - id: llm-root
        data:
          type: llm
          model_selector: [env, ROOT_MODEL]
          model: {provider: langgenius/openai/openai, name: gpt, mode: chat, model_type: llm}
`),
		WorkflowTemplates: []appdeploy.WorkflowTemplate{{
			ID: "child",
			DSL: []byte(`workflow:
  graph:
    nodes:
      - id: llm-child
        data:
          type: llm
          model_selector: [env, CHILD_MODEL]
          model: {provider: langgenius/openai/openai, name: gpt, mode: chat, model_type: llm}
`),
		}},
	}
	values := []*RevisionEnvValue{
		{Key: "ROOT_MODEL", ValueType: appdeploy.EnvVarValueTypeLLM, PlaintextValue: `{"provider":"langgenius/openai/openai","name":"gpt-5.4","mode":"chat","completion_params":null}`},
		{TemplateID: "child", Key: "CHILD_MODEL", ValueType: appdeploy.EnvVarValueTypeLLM, PlaintextValue: `{"provider":"langgenius/anthropic/anthropic","name":"claude","mode":"chat","completion_params":{}}`},
	}

	command := draftBuilderWithModels(map[string]*ModelDeclaration{
		"langgenius/openai/openai": {
			PluginUniqueIdentifier:      "langgenius/openai:1.0.0@11111111111111111111111111111111",
			SupportedModelTypes:         []string{"llm"},
			HasProviderCredentialSchema: true,
		},
		"langgenius/anthropic/anthropic": {
			PluginUniqueIdentifier:      "langgenius/anthropic:1.0.0@22222222222222222222222222222222",
			SupportedModelTypes:         []string{"llm"},
			HasProviderCredentialSchema: true,
		},
	})
	bindings, err := resolveTestModelBindings(t, command, artifact, values)

	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{
		tool,
		openAI,
		{ProviderID: "langgenius/anthropic/anthropic", Category: appdeploy.PluginCategoryModel},
	}, bindings.slots)
	require.Equal(t, "langgenius/openai:1.0.0@11111111111111111111111111111111", bindings.plugins[envValueKey{Key: "ROOT_MODEL"}])
	require.Equal(t, "langgenius/anthropic:1.0.0@22222222222222222222222222222222", bindings.plugins[envValueKey{TemplateID: "child", Key: "CHILD_MODEL"}])
}

func TestResolveModelBindingsReplacesConfiguredLLMProvider(t *testing.T) {
	openAI := appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}
	artifact := &appdeploy.Artifact{
		CredentialSlots: []appdeploy.CredentialSlot{openAI},
		DSL: []byte(`workflow:
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: [env, MODEL]
          model: {provider: langgenius/openai/openai, name: gpt, mode: chat, model_type: llm}
`),
	}
	values := []*RevisionEnvValue{{
		Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM,
		PlaintextValue: `{"provider":"langgenius/anthropic/anthropic","name":"claude","mode":"chat","completion_params":null}`,
	}}

	command := draftBuilderWithModels(map[string]*ModelDeclaration{
		"langgenius/anthropic/anthropic": {
			PluginUniqueIdentifier:      "langgenius/anthropic:1.0.0@22222222222222222222222222222222",
			SupportedModelTypes:         []string{"llm"},
			HasProviderCredentialSchema: true,
		},
	})
	bindings, err := resolveTestModelBindings(t, command, artifact, values)

	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: "langgenius/anthropic/anthropic", Category: appdeploy.PluginCategoryModel,
	}}, bindings.slots)
}

func TestValidateLLMModelSelectorsChecksDeclarationAndModePerScope(t *testing.T) {
	artifact := &appdeploy.Artifact{DSL: []byte(`workflow:
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: [env, MODEL]
          model:
            provider: langgenius/openai/openai
            name: gpt
            mode: chat
            model_type: llm
`)}
	value := &RevisionEnvValue{
		Key:            "MODEL",
		ValueType:      appdeploy.EnvVarValueTypeLLM,
		PlaintextValue: `{"provider":"langgenius/anthropic/anthropic","name":"claude","mode":"chat","completion_params":null}`,
	}

	command := draftBuilderWithModels(map[string]*ModelDeclaration{
		"langgenius/anthropic/anthropic": {
			PluginUniqueIdentifier: "langgenius/anthropic:1.0.0@22222222222222222222222222222222",
			SupportedModelTypes:    []string{"llm"},
		},
	})
	_, err := resolveTestModelBindings(t, command, artifact, []*RevisionEnvValue{value})
	require.NoError(t, err)
	value.PlaintextValue = `{"provider":"langgenius/anthropic/anthropic","name":"claude","mode":"completion","completion_params":null}`
	_, err = resolveTestModelBindings(t, command, artifact, []*RevisionEnvValue{value})
	require.ErrorIs(t, err, ErrInvalidArgument)
	value.ValueType = appdeploy.EnvVarValueTypeString
	_, err = resolveTestModelBindings(t, command, artifact, []*RevisionEnvValue{value})
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestResolveModelBindingsOmitsCredentiallessProviderAndIgnoresUnusedLLMValue(t *testing.T) {
	artifact := &appdeploy.Artifact{DSL: []byte(`workflow:
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: [env, MODEL]
          model: {provider: langgenius/openai/openai, name: gpt, mode: chat, model_type: llm}
`)}
	values := []*RevisionEnvValue{
		{
			Key:            "MODEL",
			ValueType:      appdeploy.EnvVarValueTypeLLM,
			PlaintextValue: `{"provider":"langgenius/anthropic/anthropic","name":"claude","mode":"chat","completion_params":null}`,
		},
		{
			Key:            "UNUSED_MODEL",
			ValueType:      appdeploy.EnvVarValueTypeLLM,
			PlaintextValue: `{"provider":"langgenius/anthropic/anthropic","name":"claude","mode":"chat","completion_params":null}`,
		},
	}
	const pluginUniqueIdentifier = "langgenius/anthropic:1.0.0@22222222222222222222222222222222"
	command := draftBuilderWithModels(map[string]*ModelDeclaration{
		"langgenius/anthropic/anthropic": {
			PluginUniqueIdentifier: pluginUniqueIdentifier,
			SupportedModelTypes:    []string{"llm"},
		},
	})

	bindings, err := resolveTestModelBindings(t, command, artifact, values)

	require.NoError(t, err)
	require.Empty(t, bindings.slots)
	require.Equal(t, pluginUniqueIdentifier, bindings.plugins[envValueKey{Key: "MODEL"}])
	require.NotContains(t, bindings.plugins, envValueKey{Key: "UNUSED_MODEL"})
}

type envArtifactRepo struct {
	ArtifactRepo
	artifact *appdeploy.Artifact
}

func (r envArtifactRepo) Get(context.Context, uuid.UUID) (*appdeploy.Artifact, error) {
	return r.artifact, nil
}

func TestMatchLastEnvValuesUsesLogicalWorkflowIdentityWithoutKeyFallback(t *testing.T) {
	appID := uuid.New()
	oldWorkflowID := uuid.New()
	newWorkflowID := uuid.New()
	oldTemplateID := "old-template"
	newTemplateID := "new-template"
	previous := &appdeploy.Artifact{WorkflowTemplates: []appdeploy.WorkflowTemplate{{
		ID: oldTemplateID, SourceAppID: appID.String(), SourceWorkflowID: oldWorkflowID.String(),
	}}}
	row := &RevisionEnvValue{TemplateID: oldTemplateID, Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM}
	build := &WorkflowBuild{
		Artifact: &appdeploy.Artifact{EnvVars: []appdeploy.EnvVarDeclaration{{TemplateID: newTemplateID, Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM}}},
		WorkflowScopes: map[string]WorkflowScope{
			newTemplateID: {AppID: appID, WorkflowID: newWorkflowID},
		},
	}
	revision := &DeploymentRevision{Target: &DeploymentTarget{ArtifactID: uuid.New(), SourceVersionID: uuid.New()}}

	matched, err := matchLastEnvValues(t.Context(), envArtifactRepo{artifact: previous}, uuid.New(), revision, build, []*RevisionEnvValue{row})
	require.NoError(t, err)
	require.Same(t, row, matched[envValueKey{TemplateID: newTemplateID, Key: "MODEL"}])

	build.WorkflowScopes[newTemplateID] = WorkflowScope{AppID: uuid.New(), WorkflowID: newWorkflowID}
	matched, err = matchLastEnvValues(t.Context(), envArtifactRepo{artifact: previous}, uuid.New(), revision, build, []*RevisionEnvValue{row})
	require.NoError(t, err)
	require.Empty(t, matched, "a different workflow app must not match by key alone")
}

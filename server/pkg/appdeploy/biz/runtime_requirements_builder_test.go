package biz_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type fakeDeclarations struct {
	tool  *biz.ToolDeclaration
	model *biz.ModelDeclaration
}

func (f fakeDeclarations) Tool(context.Context, uuid.UUID, dsl.ProviderIdentity) (*biz.ToolDeclaration, error) {
	return f.tool, nil
}

func (f fakeDeclarations) Model(context.Context, uuid.UUID, dsl.ProviderIdentity) (*biz.ModelDeclaration, error) {
	return f.model, nil
}

const dslWithModelToolAndEnv = `
app:
  name: demo
workflow:
  environment_variables:
    - name: API_HOST
      value_type: string
      value: https://example.com
    - name: API_KEY
      value_type: secret
  graph:
    nodes:
      - id: n1
        data:
          type: llm
          model:
            provider: langgenius/openai/openai
            model_type: llm
      - id: n2
        data:
          type: tool
          provider_id: langgenius/google/google
          provider_type: plugin
`

const dslWithPluginBackedBuiltinTool = `
app:
  name: legacy-plugin-tool
workflow:
  graph:
    nodes:
      - id: n1
        data:
          type: tool
          plugin_id: zhangyu/si_wei_dao_tu_sheng_cheng_qi
          provider_id: zhangyu/si_wei_dao_tu_sheng_cheng_qi/si_wei_dao_tu_sheng_cheng_qi
          provider_type: builtin
`

func TestRuntimeRequirementsBuilder_BuildsCredentialSlotsAndPreservesEnvironmentVariables(t *testing.T) {
	builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
		tool: &biz.ToolDeclaration{
			ProviderID:           "langgenius/google/google",
			HasCredentialsSchema: true,
			Icon:                 "google.svg",
			IconDark:             "google-dark.svg",
		},
		model: &biz.ModelDeclaration{
			ProviderID:                  "langgenius/openai/openai",
			HasProviderCredentialSchema: true,
			SupportedModelTypes:         []string{"llm"},
			Icon:                        "openai.svg",
			IconDark:                    "openai-dark.svg",
		},
	})
	parsed, err := dsl.ParseApp([]byte(dslWithModelToolAndEnv))
	require.NoError(t, err)

	requirements, err := builder.Build(context.Background(), uuid.New(), parsed)
	require.NoError(t, err)

	var envKeys, credProviders []string
	var secretType bool
	for _, e := range requirements.EnvVars {
		envKeys = append(envKeys, e.Name)
		if e.Name == "API_KEY" {
			secretType = appdeploy.NormalizeEnvVarValueType(e.ValueType) == appdeploy.EnvVarValueTypeSecret
		}
	}
	for _, c := range requirements.Credentials {
		credProviders = append(credProviders, c.ProviderID)
	}
	require.ElementsMatch(t, []string{"API_HOST", "API_KEY"}, envKeys)
	require.ElementsMatch(t, []string{"langgenius/openai/openai", "langgenius/google/google"}, credProviders)
	require.Equal(t, biz.CredentialSlotIcons{Icon: "google.svg", IconDark: "google-dark.svg"},
		requirements.CredentialIcons[appdeploy.CredentialSlot{
			ProviderID: "langgenius/google/google",
			Category:   appdeploy.PluginCategoryTool,
		}])
	require.Equal(t, biz.CredentialSlotIcons{Icon: "openai.svg", IconDark: "openai-dark.svg"},
		requirements.CredentialIcons[appdeploy.CredentialSlot{
			ProviderID: "langgenius/openai/openai",
			Category:   appdeploy.PluginCategoryModel,
		}])
	require.True(t, secretType, "secret env value type must be preserved")
}

func TestRuntimeRequirementsBuilder_BuildsCredentialSlotsForModelNodes(t *testing.T) {
	builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
		model: &biz.ModelDeclaration{
			ProviderID:                  "langgenius/openai/openai",
			HasProviderCredentialSchema: true,
			SupportedModelTypes:         []string{"llm"},
		},
	})
	parsed, err := dsl.ParseApp([]byte(`
app:
  name: model-nodes
workflow:
  graph:
    nodes:
      - id: classifier-1
        data:
          type: question-classifier
          model:
            provider: langgenius/openai/openai
            model_type: llm
      - id: extractor-1
        data:
          type: parameter-extractor
          model:
            provider: langgenius/openai/openai
            model_type: llm
`))
	require.NoError(t, err)

	requirements, err := builder.Build(context.Background(), uuid.New(), parsed)
	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}}, requirements.Credentials)
}

func TestRuntimeRequirementsBuilder_UsesConfiguredLLMEnvironmentProvider(t *testing.T) {
	builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
		model: &biz.ModelDeclaration{
			HasProviderCredentialSchema: true,
			SupportedModelTypes:         []string{"llm"},
		},
	})
	parsed, err := dsl.ParseApp([]byte(`
app:
  name: selected-model
workflow:
  environment_variables:
    - name: MODEL
      value_type: llm
      value:
        provider: langgenius/anthropic/anthropic
        name: claude-sonnet
        mode: chat
        completion_params: {}
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: [env, MODEL]
          model:
            provider: langgenius/openai/openai
            name: gpt-static
            mode: chat
            model_type: llm
`))
	require.NoError(t, err)

	requirements, err := builder.Build(t.Context(), uuid.New(), parsed)

	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: "langgenius/anthropic/anthropic",
		Category:   appdeploy.PluginCategoryModel,
	}}, requirements.Credentials)
}

func TestRuntimeRequirementsBuilder_RejectsInvalidLLMEnvironmentSelectors(t *testing.T) {
	for name, fixture := range map[string]struct {
		environmentVariables string
		selector             string
		mode                 string
	}{
		"malformed selector": {
			environmentVariables: "    - name: MODEL\n      value_type: llm\n      value: '{\"provider\":\"langgenius/openai/openai\",\"name\":\"gpt\",\"mode\":\"chat\"}'\n",
			selector:             "[env]",
			mode:                 "chat",
		},
		"missing declaration": {
			environmentVariables: "    []",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
		"wrong declaration type": {
			environmentVariables: "    - name: MODEL\n      value_type: string\n      value: model\n",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
		"missing configured value": {
			environmentVariables: "    - name: MODEL\n      value_type: llm\n",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
		"invalid configured shape": {
			environmentVariables: "    - name: MODEL\n      value_type: llm\n      value: not-json\n",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
		"missing configured provider": {
			environmentVariables: "    - name: MODEL\n      value_type: llm\n      value: '{\"name\":\"gpt\",\"mode\":\"chat\"}'\n",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
		"invalid completion parameters": {
			environmentVariables: "    - name: MODEL\n      value_type: llm\n      value: '{\"provider\":\"langgenius/openai/openai\",\"name\":\"gpt\",\"mode\":\"chat\",\"completion_params\":[]}'\n",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
		"mode mismatch": {
			environmentVariables: "    - name: MODEL\n      value_type: llm\n      value: '{\"provider\":\"langgenius/openai/openai\",\"name\":\"gpt\",\"mode\":\"completion\"}'\n",
			selector:             "[env, MODEL]",
			mode:                 "chat",
		},
	} {
		t.Run(name, func(t *testing.T) {
			parsed, err := dsl.ParseApp([]byte(fmt.Sprintf(`
app:
  name: invalid-selector
workflow:
  environment_variables:
%s
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: %s
          model:
            provider: langgenius/openai/openai
            name: gpt-static
            mode: %s
            model_type: llm
`, fixture.environmentVariables, fixture.selector, fixture.mode)))
			require.NoError(t, err)

			_, err = biz.NewRuntimeRequirementsBuilder(fakeDeclarations{}).Build(t.Context(), uuid.New(), parsed)

			require.ErrorIs(t, err, biz.ErrInvalidArgument)
		})
	}
}

func TestRuntimeRequirementsBuilder_IgnoresNonEnvironmentModelSelector(t *testing.T) {
	parsed, err := dsl.ParseApp([]byte(`
app:
  name: static-model
workflow:
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: [literal, MODEL]
          model:
            provider: langgenius/openai/openai
            name: gpt-static
            mode: chat
            model_type: llm
`))
	require.NoError(t, err)

	requirements, err := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
		model: &biz.ModelDeclaration{
			HasProviderCredentialSchema: true,
			SupportedModelTypes:         []string{"llm"},
		},
	}).Build(t.Context(), uuid.New(), parsed)

	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}}, requirements.Credentials)
}

func TestRuntimeRequirementsBuilder_BuildsCredentialSlotForPluginBackedBuiltinTool(t *testing.T) {
	builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
		tool: &biz.ToolDeclaration{
			ProviderID:           "zhangyu/si_wei_dao_tu_sheng_cheng_qi/si_wei_dao_tu_sheng_cheng_qi",
			HasCredentialsSchema: true,
		},
	})
	parsed, err := dsl.ParseApp([]byte(dslWithPluginBackedBuiltinTool))
	require.NoError(t, err)

	requirements, err := builder.Build(t.Context(), uuid.New(), parsed)

	require.NoError(t, err)
	require.Equal(t, []appdeploy.CredentialSlot{{
		ProviderID: "zhangyu/si_wei_dao_tu_sheng_cheng_qi/si_wei_dao_tu_sheng_cheng_qi",
		Category:   appdeploy.PluginCategoryTool,
	}}, requirements.Credentials)
}

func TestRuntimeRequirementsBuilder_DeduplicatesAndTrimsEnvironmentVariables(t *testing.T) {
	builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{})
	parsed, err := dsl.ParseApp([]byte(`
app:
  name: demo
workflow:
  environment_variables:
    - name: "  API_HOST  "
      value_type: string
    - name: API_HOST
      value_type: string
    - name: ""
      value_type: string
    - name: "   "
      value_type: secret
  graph:
    nodes: []
`))
	require.NoError(t, err)

	requirements, err := builder.Build(context.Background(), uuid.New(), parsed)
	require.NoError(t, err)
	require.Empty(t, requirements.Credentials)
	require.Len(t, requirements.EnvVars, 1)
	require.Equal(t, "API_HOST", requirements.EnvVars[0].Name)
}

func TestRuntimeRequirementsBuilder_RejectsUninstalledToolProvider(t *testing.T) {
	for name, raw := range map[string]string{
		"plugin":                dslWithModelToolAndEnv,
		"plugin-backed builtin": dslWithPluginBackedBuiltinTool,
	} {
		t.Run(name, func(t *testing.T) {
			builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
				model: &biz.ModelDeclaration{ProviderID: "langgenius/openai/openai", SupportedModelTypes: []string{"llm"}},
			})
			parsed, err := dsl.ParseApp([]byte(raw))
			require.NoError(t, err)

			_, err = builder.Build(t.Context(), uuid.New(), parsed)

			require.ErrorIs(t, err, biz.ErrToolDeclarationNotFound)
		})
	}
}

func TestRuntimeRequirementsBuilder_RejectsMismatchedPluginIdentity(t *testing.T) {
	parsed, err := dsl.ParseApp([]byte(`
app:
  name: mismatched-plugin
workflow:
  graph:
    nodes:
      - id: n1
        data:
          type: tool
          plugin_id: langgenius/tavily
          provider_id: langgenius/google/google
          provider_type: plugin
`))
	require.NoError(t, err)

	_, err = biz.NewRuntimeRequirementsBuilder(fakeDeclarations{}).Build(t.Context(), uuid.New(), parsed)

	require.ErrorIs(t, err, dsl.ErrProviderIDInvalid)
}

func TestRuntimeRequirementsBuilder_OmitsSlotsWithoutCredentialSchema(t *testing.T) {
	builder := biz.NewRuntimeRequirementsBuilder(fakeDeclarations{
		tool:  &biz.ToolDeclaration{ProviderID: "langgenius/google/google"},
		model: &biz.ModelDeclaration{ProviderID: "langgenius/openai/openai", SupportedModelTypes: []string{"llm"}},
	})
	parsed, err := dsl.ParseApp([]byte(dslWithModelToolAndEnv))
	require.NoError(t, err)

	requirements, err := builder.Build(context.Background(), uuid.New(), parsed)
	require.NoError(t, err)
	require.Empty(t, requirements.Credentials, "providers without a credential schema require no slot")
}

package dsl_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func TestParseApp_MalformedYAML(t *testing.T) {
	app, err := dsl.ParseApp([]byte("{{{not yaml"))
	require.Error(t, err)
	requireInvalidDSLWithParserCause(t, err, "dsl: parse dsl")
	assert.Nil(t, app)
}

func TestParseApp_Fixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "tool-model-env.yml"))
	require.NoError(t, err)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)
	require.NotNil(t, app)

	assert.Equal(t, "tool-model-env-sample", app.AppName)
	assert.Empty(t, app.AppDescription)
	assert.Equal(t, []string{"llm", "tool"}, nodeTypes(app))

	require.Len(t, app.Models, 1)
	assert.Equal(t, "langgenius/openai/openai", app.Models[0].ProviderID)
	require.Len(t, app.Tools, 1)
	assert.Equal(t, "langgenius/tavily/tavily", app.Tools[0].ProviderID)
	require.Len(t, app.EnvVars, 2)
	assert.Equal(t, "secret", app.EnvVars[1].ValueType)
}

func TestParseApp_ExtractsConversationVariables(t *testing.T) {
	app, err := dsl.ParseApp([]byte(`workflow:
  conversation_variables:
    - id: 00000000-0000-0000-0000-000000000001
      name: customer
      description: Current customer
      value_type: object
      value:
        name: Alice
        score: 10
      selector: [conversation, customer]
`))
	require.NoError(t, err)
	require.Equal(t, []dsl.ConversationVariableRef{{
		ID:          "00000000-0000-0000-0000-000000000001",
		Name:        "customer",
		Description: "Current customer",
		ValueType:   "object",
		Value:       map[string]any{"name": "Alice", "score": float64(10)},
	}}, app.ConversationVariables)
}

func TestParseApp_ExtractsOpeningStatement(t *testing.T) {
	app, err := dsl.ParseApp([]byte(`workflow:
  features:
    opening_statement: Welcome to support.
`))
	require.NoError(t, err)
	require.Equal(t, "Welcome to support.", app.OpeningStatement)
}

func TestParseApp_RejectsMalformedConversationVariables(t *testing.T) {
	tests := map[string]string{
		"invalid id": `
    - id: not-a-uuid
      name: topic
      value_type: string
      value: billing
      selector: [conversation, topic]`,
		"invalid selector": `
    - id: 00000000-0000-0000-0000-000000000001
      name: topic
      value_type: string
      value: billing
      selector: [conversation, other]`,
		"duplicate name": `
    - id: 00000000-0000-0000-0000-000000000001
      name: topic
      value_type: string
      value: billing
      selector: [conversation, topic]
    - id: 00000000-0000-0000-0000-000000000002
      name: topic
      value_type: string
      value: support
      selector: [conversation, topic]`,
	}

	for name, variables := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := dsl.ParseApp([]byte("workflow:\n  conversation_variables:" + variables + "\n"))
			require.ErrorIs(t, err, dsl.ErrInvalidDSL)
		})
	}
}

func TestParseApp_ExtractsModelReferencesForClassifierAndExtractor(t *testing.T) {
	raw := []byte(`app:
  name: model-nodes
workflow:
  graph:
    nodes:
      - id: classifier-1
        data:
          type: question-classifier
          model:
            provider: langgenius/anthropic/anthropic
            name: claude-3-5-haiku
            model_type: llm
      - id: extractor-1
        data:
          type: parameter-extractor
          model:
            provider: langgenius/openai/openai
            name: gpt-4.1
            model_type: llm
      - id: classifier-without-provider
        data:
          type: question-classifier
          model:
            name: gpt-4.1-mini
`)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)

	assert.Equal(t, []dsl.ModelRef{
		{
			NodeID:     "classifier-1",
			NodeType:   "question-classifier",
			ProviderID: "langgenius/anthropic/anthropic",
			ModelName:  "claude-3-5-haiku",
			ModelType:  "llm",
		},
		{
			NodeID:     "extractor-1",
			NodeType:   "parameter-extractor",
			ProviderID: "langgenius/openai/openai",
			ModelName:  "gpt-4.1",
			ModelType:  "llm",
		},
	}, app.Models)
}

func TestParseApp_KeepsUnsupportedNodesVerbatim(t *testing.T) {
	raw := []byte(`app:
  name: unsupported
workflow:
  graph:
    nodes:
      - id: knowledge-1
        data:
          type: knowledge-retrieval
      - id: answer-1
        data:
          type: answer
`)
	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)
	assert.Equal(t, []string{"knowledge-retrieval", "answer"}, nodeTypes(app))
	assert.Equal(t, "knowledge-1", app.Nodes[0].ID)
}

func TestParseApp_ExtractsNodeTitles(t *testing.T) {
	raw := []byte(`app:
  name: titled-nodes
workflow:
  graph:
    nodes:
      - id: knowledge-1
        data:
          type: knowledge-retrieval
          title: "  查产品知识库  "
      - id: tool-1
        data:
          type: tool
          title: 搜索 Notion 页面
          provider_id: notion-mcp
          provider_name: Notion MCP
          provider_type: mcp
      - id: answer-1
        data:
          type: answer
`)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)

	assert.Equal(t, "查产品知识库", app.Nodes[0].Title)
	assert.Equal(t, "搜索 Notion 页面", app.Nodes[1].Title)
	assert.Empty(t, app.Nodes[2].Title)
}

func TestParseApp_ExtractsToolProviderIdentity(t *testing.T) {
	raw := []byte(`app:
  name: tool-identity
workflow:
  graph:
    nodes:
      - id: tool-1
        data:
          type: tool
          title: 搜索网页
          plugin_id: langgenius/tavily
          provider_id: langgenius/tavily/tavily
          provider_name: tavily
          provider_type: builtin
`)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)

	assert.Equal(t, []dsl.ToolRef{{
		NodeID:       "tool-1",
		PluginID:     "langgenius/tavily",
		ProviderID:   "langgenius/tavily/tavily",
		ProviderType: "builtin",
		ProviderName: "tavily",
	}}, app.Tools)
}

func TestParseApp_ExtractsPluginTriggerProviders(t *testing.T) {
	raw := []byte(`app:
  name: triggered
workflow:
  graph:
    nodes:
      - id: trigger-1
        data:
          type: trigger-plugin
          title: 收到 Slack 消息
          plugin_id: langgenius/slack
          provider_id: slack
          provider_name: slack
          provider_type: trigger
      - id: schedule-1
        data:
          type: trigger-schedule
          title: 每天早上
`)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)

	assert.Equal(t, []dsl.TriggerRef{{
		NodeID:       "trigger-1",
		PluginID:     "langgenius/slack",
		ProviderID:   "slack",
		ProviderType: "trigger",
		ProviderName: "slack",
	}}, app.Triggers)
	assert.Equal(t, []string{"trigger-plugin", "trigger-schedule"}, nodeTypes(app))
}

func TestParseApp_AcceptsHeterogeneousNodeData(t *testing.T) {
	app, err := dsl.ParseApp(heterogeneousNodeDataDSL)
	require.NoError(t, err)

	assert.Equal(t, []string{"start", "variable-aggregator", "unknown-node"}, nodeTypes(app))
}

func TestParseApp_RejectsMalformedKnownNodeData(t *testing.T) {
	raw := []byte(`app:
  name: malformed-model
workflow:
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model: invalid
`)

	app, err := dsl.ParseApp(raw)
	require.Error(t, err)
	assert.ErrorIs(t, err, dsl.ErrInvalidDSL)
	assert.ErrorContains(t, err, `node "llm-1"`)
	assert.Nil(t, app)
}

func TestParseApp_AppMetadataTrimmed(t *testing.T) {
	raw := []byte(`app:
  name: "  customer support bot  "
  description: "Routes support requests"
workflow:
  graph:
    nodes: []
`)
	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)
	assert.Equal(t, "customer support bot", app.AppName)
	assert.Equal(t, "Routes support requests", app.AppDescription)
	assert.Empty(t, app.Nodes)
}

func TestParseApp_EnvVarDefaultValuePresence(t *testing.T) {
	raw := []byte(`app:
  name: default-env
workflow:
  environment_variables:
    - name: env1
      value: secret-value
    - name: env2
      value: ""
    - name: env3
`)
	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)
	require.Len(t, app.EnvVars, 3)

	require.NotNil(t, app.EnvVars[0].DefaultValue)
	assert.Equal(t, "secret-value", *app.EnvVars[0].DefaultValue)
	require.NotNil(t, app.EnvVars[1].DefaultValue)
	assert.Equal(t, "", *app.EnvVars[1].DefaultValue)
	assert.Nil(t, app.EnvVars[2].DefaultValue)
}

func TestParseApp_CanonicalizesLLMEnvironmentValueAndModelSelector(t *testing.T) {
	app, err := dsl.ParseApp([]byte(`app:
  name: llm-env
workflow:
  environment_variables:
    - name: MODEL
      value_type: llm
      value:
        name: gpt-5.4
        completion_params:
          temperature: 0.5
        provider: langgenius/openai/openai
        mode: chat
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          model_selector: [env, MODEL]
          model:
            provider: langgenius/openai/openai
            name: gpt-5.4
            mode: chat
            model_type: llm
`))

	require.NoError(t, err)
	require.Len(t, app.EnvVars, 1)
	require.NotNil(t, app.EnvVars[0].DefaultValue)
	assert.Equal(t, `{"completion_params":{"temperature":0.5},"mode":"chat","name":"gpt-5.4","provider":"langgenius/openai/openai"}`, *app.EnvVars[0].DefaultValue)
	require.Len(t, app.Models, 1)
	assert.Equal(t, "chat", app.Models[0].Mode)
	assert.Equal(t, []string{"env", "MODEL"}, app.Models[0].ModelSelector)
}

func TestParseApp_RejectsSequenceEnvironmentValue(t *testing.T) {
	_, err := dsl.ParseApp([]byte(`workflow:
  environment_variables:
    - name: MODEL
      value_type: llm
      value: [invalid]
`))

	require.ErrorIs(t, err, dsl.ErrInvalidDSL)
}

func TestParseWebAppParameters_ExtractsFeaturesAndStartVariables(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "webapp-parameters.yml"))
	require.NoError(t, err)

	parameters, err := dsl.ParseWebAppParameters(raw)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"enabled":            true,
		"allowed_file_types": []any{"image"},
	}, parameters.Features["file_upload"])
	assert.Equal(t, map[string]any{"enabled": false}, parameters.Features["retriever_resource"])
	assert.Equal(t, []map[string]any{
		{
			"text-input": map[string]any{
				"variable":   "customer_name",
				"label":      "Customer name",
				"required":   true,
				"max_length": float64(48),
				"default":    "",
			},
		},
		{
			"select": map[string]any{
				"variable": "priority",
				"label":    "Priority",
				"required": false,
				"options":  []any{"normal", "urgent"},
				"default":  "normal",
			},
		},
	}, parameters.UserInputForm)
}

func TestParseWebAppParameters_ReadsChatflowFeaturesAndStartVariables(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "chatflow-parameters.yml"))
	require.NoError(t, err)

	parameters, err := dsl.ParseWebAppParameters(raw)
	require.NoError(t, err)

	assert.Equal(t, "How can I help?", parameters.Features["opening_statement"])
	assert.Equal(t, []any{"Where is my order?", "How do I cancel?"}, parameters.Features["suggested_questions"])
	assert.Equal(t, map[string]any{"enabled": true}, parameters.Features["retriever_resource"])
	assert.Equal(t, map[string]any{"enabled": true}, parameters.Features["suggested_questions_after_answer"])
	assert.Equal(t, []map[string]any{
		{
			"text-input": map[string]any{
				"variable":   "customer_name",
				"label":      "Customer name",
				"required":   true,
				"max_length": float64(48),
				"default":    "",
			},
		},
	}, parameters.UserInputForm)
}

func TestParseWebAppParameters_OnlyDecodesStartVariables(t *testing.T) {
	parameters, err := dsl.ParseWebAppParameters(heterogeneousNodeDataDSL)
	require.NoError(t, err)

	assert.Equal(t, []map[string]any{
		{
			"text-input": map[string]any{
				"variable": "query",
				"label":    "Query",
			},
		},
	}, parameters.UserInputForm)
}

func TestParseWebAppParameters_RejectsMalformedStartVariables(t *testing.T) {
	raw := []byte(`app:
  name: malformed-start
workflow:
  graph:
    nodes:
      - id: start-1
        data:
          type: start
          variables:
            - [query, value]
`)

	parameters, err := dsl.ParseWebAppParameters(raw)
	require.Error(t, err)
	assert.ErrorIs(t, err, dsl.ErrInvalidDSL)
	assert.ErrorContains(t, err, `node "start-1"`)
	assert.Nil(t, parameters)
}

var heterogeneousNodeDataDSL = []byte(`app:
  name: heterogeneous-node-data
workflow:
  graph:
    nodes:
      - id: start-1
        data:
          type: start
          variables:
            - type: text-input
              variable: query
              label: Query
      - id: aggregator-1
        data:
          type: variable-aggregator
          variables:
            - [template-product, output]
            - [template-support, output]
      - id: unknown-1
        data:
          type: unknown-node
          variables:
            nested: value
`)

func nodeTypes(app *dsl.ParsedApp) []string {
	out := make([]string, 0, len(app.Nodes))
	for _, n := range app.Nodes {
		out = append(out, n.Type)
	}
	return out
}

func requireInvalidDSLWithParserCause(t *testing.T, err error, operation string) {
	t.Helper()

	assert.ErrorIs(t, err, dsl.ErrInvalidDSL)
	var wrapped interface{ Unwrap() []error }
	require.ErrorAs(t, err, &wrapped)
	causes := wrapped.Unwrap()
	require.Len(t, causes, 2)
	assert.ErrorIs(t, causes[0], dsl.ErrInvalidDSL)
	assert.ErrorIs(t, err, causes[1])
	assert.Equal(t, operation+": "+dsl.ErrInvalidDSL.Error()+" ("+causes[1].Error()+")", err.Error())
}

func TestParseApp_ExtractsNodeMemoryWindows(t *testing.T) {
	raw := []byte(`app:
  name: memory-nodes
workflow:
  graph:
    nodes:
      - id: llm-1
        data:
          type: llm
          memory:
            window:
              enabled: true
              size: 30
      - id: classifier-1
        data:
          type: question-classifier
          memory:
            window:
              enabled: false
      - id: extractor-1
        data:
          type: parameter-extractor
          memory: {}
      - id: llm-2
        data:
          type: llm
      - id: answer-1
        data:
          type: answer
`)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)

	require.NotNil(t, app.Nodes[0].Memory)
	assert.True(t, app.Nodes[0].Memory.WindowEnabled)
	require.NotNil(t, app.Nodes[0].Memory.WindowSize)
	assert.Equal(t, 30, *app.Nodes[0].Memory.WindowSize)

	require.NotNil(t, app.Nodes[1].Memory)
	assert.False(t, app.Nodes[1].Memory.WindowEnabled)
	assert.Nil(t, app.Nodes[1].Memory.WindowSize)

	require.NotNil(t, app.Nodes[2].Memory, "a memory block without a window is still a memory block")
	assert.Nil(t, app.Nodes[2].Memory.WindowSize)

	assert.Nil(t, app.Nodes[3].Memory)
	assert.Nil(t, app.Nodes[4].Memory)
}

// A container's children are not nested under it: dify writes them into the
// same flat node list, tagged with the container they belong to.
func TestParseApp_ReportsIterationChildrenInTheFlatNodeList(t *testing.T) {
	raw := []byte(`app:
  name: iteration-children
workflow:
  graph:
    nodes:
      - id: iteration-1
        data:
          type: iteration
      - id: llm-1
        parentId: iteration-1
        data:
          type: llm
          iteration_id: iteration-1
          memory:
            window:
              enabled: true
              size: 64
`)

	app, err := dsl.ParseApp(raw)
	require.NoError(t, err)

	assert.Equal(t, []string{"iteration", "llm"}, nodeTypes(app))
	require.NotNil(t, app.Nodes[1].Memory)
	require.NotNil(t, app.Nodes[1].Memory.WindowSize)
	assert.Equal(t, 64, *app.Nodes[1].Memory.WindowSize)
}

func TestParseApp_ExposesFileUploadAndInputVariables(t *testing.T) {
	raw := []byte(`app:
  name: file-inputs
workflow:
  features:
    file_upload:
      enabled: true
      number_limits: 4
      allowed_file_types:
        - image
        - custom
      allowed_file_extensions:
        - .zip
      allowed_file_upload_methods:
        - local_file
        - remote_url
  graph:
    nodes:
      - id: start-1
        data:
          type: start
          variables:
            - variable: topic
              type: text-input
              max_length: 48
            - variable: attachments
              type: file-list
              max_length: 3
              allowed_file_types:
                - document
              allowed_file_upload_methods:
                - local_file
`)

	app, err := dsl.ParseApp(raw)

	require.NoError(t, err)
	require.NotNil(t, app.FileUpload)
	assert.True(t, app.FileUpload.Enabled)
	require.NotNil(t, app.FileUpload.NumberLimits)
	assert.Equal(t, 4, *app.FileUpload.NumberLimits)
	assert.Equal(t, []string{"image", "custom"}, app.FileUpload.AllowedTypes)
	assert.Equal(t, []string{".zip"}, app.FileUpload.AllowedExtensions)
	assert.Equal(t, []string{"local_file", "remote_url"}, app.FileUpload.AllowedMethods)

	require.Len(t, app.InputVariables, 2)
	assert.Equal(t, "topic", app.InputVariables[0].Name)
	assert.Equal(t, "text-input", app.InputVariables[0].Type)
	assert.Equal(t, "attachments", app.InputVariables[1].Name)
	assert.Equal(t, "file-list", app.InputVariables[1].Type)
	require.NotNil(t, app.InputVariables[1].MaxLength)
	assert.Equal(t, 3, *app.InputVariables[1].MaxLength)
	assert.Equal(t, []string{"document"}, app.InputVariables[1].AllowedTypes)
	assert.Equal(t, []string{"local_file"}, app.InputVariables[1].AllowedMethods)
}

func TestParseApp_LeavesFileUploadUnsetWithoutTheSection(t *testing.T) {
	app, err := dsl.ParseApp([]byte(`app:
  name: no-features
workflow:
  graph:
    nodes:
      - id: start-1
        data:
          type: start
`))

	require.NoError(t, err)
	assert.Nil(t, app.FileUpload)
	assert.Empty(t, app.InputVariables)
}

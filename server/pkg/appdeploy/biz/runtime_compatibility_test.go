package biz

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func TestValidateRuntimeCompatibilityAcceptsSupportedAndIgnoredNodes(t *testing.T) {
	parsed := &dsl.ParsedApp{Nodes: []dsl.NodeRef{
		{ID: "start-1", Type: "start"},
		{ID: "end-1", Type: "end"},
		{ID: "answer-1", Type: "answer"},
		{ID: "if-else-1", Type: "if-else"},
		{ID: "template-1", Type: "template-transform"},
		{ID: "code-1", Type: "code"},
		{ID: "http-1", Type: "http-request"},
		{ID: "llm-1", Type: "llm"},
		{ID: "question-classifier-1", Type: "question-classifier"},
		{ID: "parameter-extractor-1", Type: "parameter-extractor"},
		{ID: "tool-1", Type: "tool"},
		{ID: "variable-aggregator-1", Type: "variable-aggregator"},
		{ID: "assigner-1", Type: "assigner"},
		{ID: "document-extractor-1", Type: "document-extractor"},
		{ID: "list-operator-1", Type: "list-operator"},
		{ID: "iteration-1", Type: "iteration"},
		{ID: "iteration-start-1", Type: "iteration-start"},
		{ID: "loop-1", Type: "loop"},
		{ID: "loop-start-1", Type: "loop-start"},
		{ID: "loop-end-1", Type: "loop-end"},
		{ID: "note-1", Type: "custom-note"},
	}}

	require.NoError(t, validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID))
}

func TestValidateRuntimeCompatibilityReportsNodesAndToolProviders(t *testing.T) {
	parsed := &dsl.ParsedApp{
		Nodes: []dsl.NodeRef{
			{ID: "knowledge-1", Type: "knowledge-retrieval", Title: "查产品知识库"},
			{ID: "tool-1", Type: "tool", Title: "搜索 Notion 页面"},
		},
		Tools: []dsl.ToolRef{{
			NodeID:       "tool-1",
			ProviderID:   "modelcontextprotocol/server",
			ProviderType: "mcp",
			ProviderName: "MCP Server",
		}},
	}

	err := validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID)
	require.ErrorIs(t, err, ErrUnsupportedNodeType)
	require.ErrorIs(t, err, ErrUnsupportedToolProviderType)
	var compatibilityErr *RuntimeCompatibilityError
	require.True(t, errors.As(err, &compatibilityErr))
	require.Equal(t, []UnsupportedNode{
		{ID: "knowledge-1", Type: "knowledge-retrieval", Title: "查产品知识库"},
	}, compatibilityErr.UnsupportedNodes)
	require.Equal(t, []UnsupportedNode{{
		ID:    "tool-1",
		Type:  "tool",
		Title: "搜索 Notion 页面",
		Provider: &NodeProvider{
			ProviderID:   "modelcontextprotocol/server",
			ProviderType: "mcp",
			ProviderName: "MCP Server",
		},
	}}, compatibilityErr.UnsupportedToolProviders)
}

func TestValidateRuntimeCompatibilityAcceptsPluginBackedTools(t *testing.T) {
	for name, tool := range map[string]dsl.ToolRef{
		"plugin": {
			NodeID:       "tool-1",
			ProviderType: "plugin",
		},
		"legacy builtin with plugin id": {
			NodeID:       "tool-1",
			PluginID:     "zhangyu/si_wei_dao_tu_sheng_cheng_qi",
			ProviderType: "builtin",
		},
	} {
		t.Run(name, func(t *testing.T) {
			parsed := &dsl.ParsedApp{
				Nodes: []dsl.NodeRef{{ID: "tool-1", Type: "tool"}},
				Tools: []dsl.ToolRef{tool},
			}

			require.NoError(t, validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID))
		})
	}
}

func TestValidateRuntimeCompatibilityReportsProvidersWithoutRuntime(t *testing.T) {
	for name, tool := range map[string]dsl.ToolRef{
		"dify builtin": {
			ProviderID:   "time",
			ProviderType: "builtin",
			ProviderName: "time",
		},
		"api": {
			ProviderID:   "custom-api",
			ProviderType: "api",
			ProviderName: "Custom API",
		},
		"mcp": {
			ProviderID:   "modelcontextprotocol/server",
			ProviderType: "mcp",
			ProviderName: "MCP Server",
		},
		"unknown": {
			ProviderID:   "unknown",
			ProviderType: "unknown",
			ProviderName: "Unknown",
		},
	} {
		t.Run(name, func(t *testing.T) {
			tool.NodeID = "tool-1"
			parsed := &dsl.ParsedApp{
				Nodes: []dsl.NodeRef{{ID: "tool-1", Type: "tool", Title: "Unsupported tool"}},
				Tools: []dsl.ToolRef{tool},
			}

			err := validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID)

			require.ErrorIs(t, err, ErrUnsupportedToolProviderType)
			var compatibilityErr *RuntimeCompatibilityError
			require.ErrorAs(t, err, &compatibilityErr)
			require.Equal(t, []UnsupportedNode{{
				ID:    "tool-1",
				Type:  "tool",
				Title: "Unsupported tool",
				Provider: &NodeProvider{
					ProviderID:   tool.ProviderID,
					ProviderType: tool.ProviderType,
					ProviderName: tool.ProviderName,
				},
			}}, compatibilityErr.UnsupportedToolProviders)
		})
	}
}

func TestValidateRuntimeCompatibilityRejectsMissingProviderType(t *testing.T) {
	parsed := &dsl.ParsedApp{
		Nodes: []dsl.NodeRef{{ID: "tool-1", Type: "tool"}},
		Tools: []dsl.ToolRef{{NodeID: "tool-1", ProviderID: "time"}},
	}

	err := validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID)

	require.ErrorIs(t, err, ErrToolProviderTypeInvalid)
	require.NotErrorIs(t, err, ErrUnsupportedToolProviderType)
}

func TestValidateRuntimeCompatibilityAttachesPluginTriggerProvider(t *testing.T) {
	parsed := &dsl.ParsedApp{
		Nodes: []dsl.NodeRef{
			{ID: "trigger-1", Type: "trigger-plugin", Title: "收到 Slack 消息"},
			{ID: "human-1", Type: "human-input", Title: "人工确认"},
		},
		Triggers: []dsl.TriggerRef{{
			NodeID:       "trigger-1",
			PluginID:     "langgenius/slack",
			ProviderID:   "slack",
			ProviderType: "trigger",
			ProviderName: "slack",
		}},
	}

	err := validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID)

	var compatibilityErr *RuntimeCompatibilityError
	require.ErrorAs(t, err, &compatibilityErr)
	require.Equal(t, []UnsupportedNode{
		{
			ID:    "trigger-1",
			Type:  "trigger-plugin",
			Title: "收到 Slack 消息",
			Provider: &NodeProvider{
				PluginID:     "langgenius/slack",
				ProviderID:   "slack",
				ProviderType: "trigger",
				ProviderName: "slack",
			},
		},
		{ID: "human-1", Type: "human-input", Title: "人工确认"},
	}, compatibilityErr.UnsupportedNodes)
}

func TestValidateRuntimeCompatibilityRefusesNodesTheRuntimeCannotServe(t *testing.T) {
	for _, nodeType := range []string{
		"human-input",
		"agent",
		// The legacy assigner type string: graphon parses it as the legacy
		// variable aggregator but registers no builder for it, so accepting it
		// at deploy would only move the failure to worker load.
		"variable-assigner",
		"unknown-node",
	} {
		t.Run(nodeType, func(t *testing.T) {
			parsed := &dsl.ParsedApp{Nodes: []dsl.NodeRef{
				{ID: "start-1", Type: "start"},
				{ID: "node-1", Type: nodeType},
			}}

			err := validateRuntimeCompatibilityForTemplate(parsed, rootTemplateID)

			require.Error(t, err)
			var compatibilityErr *RuntimeCompatibilityError
			require.ErrorAs(t, err, &compatibilityErr)
			require.Equal(t,
				[]UnsupportedNode{{ID: "node-1", Type: nodeType}},
				compatibilityErr.UnsupportedNodes)
		})
	}
}

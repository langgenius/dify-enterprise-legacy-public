package biz

import (
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type UnsupportedNode struct {
	ID         string
	Type       string
	Title      string
	Provider   *NodeProvider
	TemplateID string
	Paths      []WorkflowPath
}

// NodeProvider identifies the provider behind a node whose icon is not static
// for its type, so the console can resolve it the way the editor does.
type NodeProvider struct {
	PluginID     string
	ProviderID   string
	ProviderType string
	ProviderName string
}

// RuntimeCompatibilityError separates the two reasons a node cannot deploy: its
// type has no runtime, or its provider kind has none. Callers branch on the
// sentinels; the console reports both as one list of nodes.
type RuntimeCompatibilityError struct {
	UnsupportedNodes         []UnsupportedNode
	UnsupportedToolProviders []UnsupportedNode
}

func (e *RuntimeCompatibilityError) attachWorkflowPaths(paths map[string][]WorkflowPath) {
	attach := func(nodes []UnsupportedNode) {
		for i := range nodes {
			if nodes[i].TemplateID == rootTemplateID {
				continue
			}
			nodes[i].Paths = paths[nodes[i].TemplateID]
		}
	}
	attach(e.UnsupportedNodes)
	attach(e.UnsupportedToolProviders)
}

func (e *RuntimeCompatibilityError) Error() string {
	return "workflow is not supported by the deployment runtime"
}

func (e *RuntimeCompatibilityError) Unwrap() []error {
	errs := make([]error, 0, 2)
	if len(e.UnsupportedNodes) > 0 {
		errs = append(errs, ErrUnsupportedNodeType)
	}
	if len(e.UnsupportedToolProviders) > 0 {
		errs = append(errs, ErrUnsupportedToolProviderType)
	}
	return errs
}

type toolProviderKind int

const (
	toolProviderKindInvalid toolProviderKind = iota
	toolProviderKindPlugin
	toolProviderKindBuiltin
	toolProviderKindWorkflow
	toolProviderKindUnsupported
)

func classifyToolProvider(tool dsl.ToolRef) toolProviderKind {
	switch strings.TrimSpace(tool.ProviderType) {
	case "plugin":
		return toolProviderKindPlugin
	case "builtin":
		if strings.TrimSpace(tool.PluginID) != "" {
			return toolProviderKindPlugin
		}
		return toolProviderKindBuiltin
	case "workflow":
		return toolProviderKindWorkflow
	case "":
		return toolProviderKindInvalid
	default:
		return toolProviderKindUnsupported
	}
}

func hasInvalidToolProvider(tools []dsl.ToolRef) bool {
	for _, tool := range tools {
		if classifyToolProvider(tool) == toolProviderKindInvalid {
			return true
		}
	}
	return false
}

func unsupportedToolProviderNodes(parsed *dsl.ParsedApp) []UnsupportedNode {
	nodes := nodesByID(parsed.Nodes)
	var matched []UnsupportedNode
	for _, tool := range parsed.Tools {
		kind := classifyToolProvider(tool)
		if kind != toolProviderKindBuiltin && kind != toolProviderKindUnsupported {
			continue
		}
		node := nodes[tool.NodeID]
		matched = append(matched, UnsupportedNode{
			ID:    tool.NodeID,
			Type:  node.Type,
			Title: node.Title,
			Provider: &NodeProvider{
				PluginID:     tool.PluginID,
				ProviderID:   tool.ProviderID,
				ProviderType: tool.ProviderType,
				ProviderName: tool.ProviderName,
			},
		})
	}
	return matched
}

func nodesByID(nodes []dsl.NodeRef) map[string]dsl.NodeRef {
	byID := make(map[string]dsl.NodeRef, len(nodes))
	for _, node := range nodes {
		byID[node.ID] = node
	}
	return byID
}

var supportedRuntimeNodeTypes = map[string]struct{}{
	"start":               {},
	"end":                 {},
	"answer":              {},
	"if-else":             {},
	"template-transform":  {},
	"code":                {},
	"http-request":        {},
	"llm":                 {},
	"question-classifier": {},
	"parameter-extractor": {},
	"tool":                {},
	"variable-aggregator": {},
	"assigner":            {},
	"document-extractor":  {},
	"list-operator":       {},
	"iteration":           {},
	"iteration-start":     {},
	"loop":                {},
	"loop-start":          {},
	"loop-end":            {},
}

var ignoredRuntimeNodeTypes = map[string]struct{}{
	"custom-note": {},
}

func unsupportedRuntimeNodes(parsed *dsl.ParsedApp) []UnsupportedNode {
	providers := nodeProvidersByNodeID(parsed.Triggers)
	var unsupported []UnsupportedNode
	for _, node := range parsed.Nodes {
		if _, ok := ignoredRuntimeNodeTypes[node.Type]; ok {
			continue
		}
		if _, ok := supportedRuntimeNodeTypes[node.Type]; ok {
			continue
		}
		unsupported = append(unsupported, UnsupportedNode{
			ID:       node.ID,
			Type:     node.Type,
			Title:    node.Title,
			Provider: providers[node.ID],
		})
	}
	return unsupported
}

func nodeProvidersByNodeID(triggers []dsl.TriggerRef) map[string]*NodeProvider {
	providers := make(map[string]*NodeProvider, len(triggers))
	for _, trigger := range triggers {
		providers[trigger.NodeID] = &NodeProvider{
			PluginID:     trigger.PluginID,
			ProviderID:   trigger.ProviderID,
			ProviderType: trigger.ProviderType,
			ProviderName: trigger.ProviderName,
		}
	}
	return providers
}

func validateRuntimeCompatibilityForTemplate(parsed *dsl.ParsedApp, templateID string) error {
	if hasInvalidToolProvider(parsed.Tools) {
		return ErrToolProviderTypeInvalid
	}
	unsupportedNodes := unsupportedRuntimeNodes(parsed)
	unsupportedProviders := unsupportedToolProviderNodes(parsed)
	if len(unsupportedNodes) == 0 && len(unsupportedProviders) == 0 {
		return nil
	}
	for i := range unsupportedNodes {
		unsupportedNodes[i].TemplateID = templateID
	}
	for i := range unsupportedProviders {
		unsupportedProviders[i].TemplateID = templateID
	}
	return &RuntimeCompatibilityError{
		UnsupportedNodes:         unsupportedNodes,
		UnsupportedToolProviders: unsupportedProviders,
	}
}

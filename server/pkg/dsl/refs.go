package dsl

import "strings"

// NodeRef is a workflow graph node reduced to the fields deploy checks care
// about. Callers gate unsupported node types against the runtime themselves;
// the kernel reports every node verbatim.
type NodeRef struct {
	ID     string
	Type   string
	Title  string
	Memory *NodeMemory
}

// NodeMemory is the conversation-memory block a node declares. A declared
// block with no window reads as a window that is off and unsized, and an
// unsized window stays nil rather than becoming zero: dify resolves an unset
// size to its own ceiling, not to no history.
type NodeMemory struct {
	WindowEnabled bool
	WindowSize    *int
}

// FileUploadFeature is the app-level file upload section of workflow.features.
// NumberLimits stays nil when the DSL omits it, because dify resolves a
// missing total limit differently from a missing image limit.
type FileUploadFeature struct {
	Enabled           bool
	NumberLimits      *int
	AllowedTypes      []string
	AllowedExtensions []string
	AllowedMethods    []string
}

// InputVariableRef is one start-node input variable. The allow lists and
// MaxLength only carry meaning for the file and file-list types; every other
// type is reported too, so a consumer can tell an undeclared variable from one
// declared to hold something that is not a file.
type InputVariableRef struct {
	Name              string
	Type              string
	MaxLength         *int
	AllowedTypes      []string
	AllowedExtensions []string
	AllowedMethods    []string
}

// EnvVarRef is a workflow environment variable declared in the DSL. ValueType
// is the raw DSL value (e.g. "string", "secret"); normalization to a domain
// enum belongs to the consumer.
type EnvVarRef struct {
	Name         string
	DefaultValue *string
	ValueType    string
	Description  string
}

type ConversationVariableRef struct {
	ID          string
	Name        string
	Description string
	ValueType   string
	Value       any
}

// ToolRef is a tool node's provider reference extracted from the DSL.
type ToolRef struct {
	NodeID       string
	PluginID     string
	ProviderID   string
	ProviderType string
	ProviderName string
}

// TriggerRef is a plugin trigger node's provider reference extracted from the
// DSL. Consumers resolve the installed plugin by any of the identifiers.
type TriggerRef struct {
	NodeID       string
	PluginID     string
	ProviderID   string
	ProviderType string
	ProviderName string
}

// ModelRef is an LLM node's model reference extracted from the DSL.
type ModelRef struct {
	NodeID        string
	NodeType      string
	ProviderID    string
	ModelName     string
	ModelType     string
	Mode          string
	ModelSelector []string
}

// ProviderIdentity is a parsed plugin/provider identifier in its several forms.
type ProviderIdentity struct {
	Original     string
	FullID       string
	PluginID     string
	ProviderName string
}

// ParseProviderIdentity splits a langgenius/plugin/provider three-segment id
// into its plugin id and provider name, rejecting any other shape.
func ParseProviderIdentity(raw string) (ProviderIdentity, error) {
	trimmed := strings.TrimSpace(raw)
	parts := strings.Split(trimmed, "/")
	if len(parts) != 3 {
		return ProviderIdentity{}, &ProviderIDInvalidError{ProviderID: raw}
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return ProviderIdentity{}, &ProviderIDInvalidError{ProviderID: raw}
		}
	}
	return ProviderIdentity{
		Original:     raw,
		FullID:       trimmed,
		PluginID:     parts[0] + "/" + parts[1],
		ProviderName: parts[2],
	}, nil
}

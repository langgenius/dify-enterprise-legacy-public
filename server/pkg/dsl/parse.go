package dsl

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
)

type dslDocument struct {
	App      dslApp      `yaml:"app"`
	Workflow dslWorkflow `yaml:"workflow"`
}

type dslApp struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

type dslWorkflow struct {
	ConversationVariables []dslConversationVariable `yaml:"conversation_variables"`
	EnvironmentVariables  []dslEnvVar               `yaml:"environment_variables"`
	Features              yaml.Node                 `yaml:"features"`
	Graph                 dslGraph                  `yaml:"graph"`
}

type dslConversationVariable struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	ValueType   string   `yaml:"value_type"`
	Value       any      `yaml:"value"`
	Selector    []string `yaml:"selector"`
}

type dslFeatures struct {
	OpeningStatement string         `yaml:"opening_statement"`
	FileUpload       *dslFileUpload `yaml:"file_upload"`
}

type dslFileUpload struct {
	Enabled           bool     `yaml:"enabled"`
	NumberLimits      *int     `yaml:"number_limits"`
	AllowedTypes      []string `yaml:"allowed_file_types"`
	AllowedExtensions []string `yaml:"allowed_file_extensions"`
	AllowedMethods    []string `yaml:"allowed_file_upload_methods"`
}

type dslEnvVar struct {
	Name        string      `yaml:"name"`
	Value       dslEnvValue `yaml:"value"`
	ValueType   string      `yaml:"value_type"`
	Description string      `yaml:"description"`
}

type dslEnvValue struct {
	value *string
}

func (v *dslEnvValue) UnmarshalYAML(node *yaml.Node) error {
	if node.Tag == "!!null" {
		return nil
	}
	switch node.Kind {
	case yaml.ScalarNode:
		var value string
		if err := node.Decode(&value); err != nil {
			return err
		}
		v.value = &value
		return nil
	case yaml.MappingNode:
		var value map[string]any
		if err := node.Decode(&value); err != nil {
			return err
		}
		canonical, err := json.Marshal(value)
		if err != nil {
			return err
		}
		encoded := string(canonical)
		v.value = &encoded
		return nil
	default:
		return fmt.Errorf("dsl: environment variable value must be a scalar or mapping: %w", ErrInvalidDSL)
	}
}

type dslGraph struct {
	Nodes []dslNode `yaml:"nodes"`
}

type dslNode struct {
	ID   string    `yaml:"id"`
	Data yaml.Node `yaml:"data"`
}

type dslNodeEnvelope struct {
	Type  string `yaml:"type"`
	Title string `yaml:"title"`
}

type dslModelNodeData struct {
	Model         dslModel `yaml:"model"`
	ModelSelector []string `yaml:"model_selector"`
}

type dslMemoryNodeData struct {
	Memory *dslNodeMemory `yaml:"memory"`
}

type dslNodeMemory struct {
	Window *dslMemoryWindow `yaml:"window"`
}

type dslMemoryWindow struct {
	Enabled bool `yaml:"enabled"`
	Size    *int `yaml:"size"`
}

type dslToolNodeData struct {
	PluginID     string `yaml:"plugin_id"`
	ProviderID   string `yaml:"provider_id"`
	ProviderName string `yaml:"provider_name"`
	ProviderType string `yaml:"provider_type"`
}

type dslTriggerNodeData struct {
	PluginID     string `yaml:"plugin_id"`
	ProviderID   string `yaml:"provider_id"`
	ProviderName string `yaml:"provider_name"`
	ProviderType string `yaml:"provider_type"`
}

type dslStartNodeData struct {
	Variables []map[string]any `yaml:"variables"`
}

type dslStartVariables struct {
	Variables []dslStartVariable `yaml:"variables"`
}

type dslStartVariable struct {
	Variable          string   `yaml:"variable"`
	Type              string   `yaml:"type"`
	MaxLength         *int     `yaml:"max_length"`
	AllowedTypes      []string `yaml:"allowed_file_types"`
	AllowedExtensions []string `yaml:"allowed_file_extensions"`
	AllowedMethods    []string `yaml:"allowed_file_upload_methods"`
}

type dslModel struct {
	Provider  string `yaml:"provider"`
	Name      string `yaml:"name"`
	Mode      string `yaml:"mode"`
	ModelType string `yaml:"model_type"`
}

type WebAppParameters struct {
	Features      map[string]any
	UserInputForm []map[string]any
}

var webAppControlTypes = map[string]struct{}{
	"text-input": {},
	"paragraph":  {},
	"select":     {},
	"number":     {},
	"checkbox":   {},
	"file":       {},
	"file-list":  {},
}

// ParsedApp is a Dify App DSL parsed into the node, tool, model and env-var
// references deploy reasons about. It is a lenient view: unsupported node types
// are reported in Nodes, not rejected — runtime-compatibility gating is the
// consumer's job.
type ParsedApp struct {
	raw []byte

	AppName               string
	AppDescription        string
	Nodes                 []NodeRef
	Tools                 []ToolRef
	Triggers              []TriggerRef
	Models                []ModelRef
	EnvVars               []EnvVarRef
	ConversationVariables []ConversationVariableRef
	OpeningStatement      string
	FileUpload            *FileUploadFeature
	InputVariables        []InputVariableRef
}

// Raw returns the DSL bytes the app was parsed from.
func (a *ParsedApp) Raw() []byte { return a.raw }

// ParseApp parses a Dify App DSL into a ParsedApp. Unknown or unsupported
// nodes are preserved verbatim; malformed known sections fail with ErrInvalidDSL.
func ParseApp(raw []byte) (*ParsedApp, error) {
	var doc dslDocument
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("dsl: parse dsl: %w (%w)", ErrInvalidDSL, err)
	}

	features, err := decodeFeatures(doc.Workflow.Features)
	if err != nil {
		return nil, err
	}
	app := &ParsedApp{
		raw:                   raw,
		AppName:               strings.TrimSpace(doc.App.Name),
		AppDescription:        doc.App.Description,
		Nodes:                 make([]NodeRef, 0, len(doc.Workflow.Graph.Nodes)),
		Tools:                 make([]ToolRef, 0),
		Triggers:              make([]TriggerRef, 0),
		Models:                make([]ModelRef, 0),
		EnvVars:               make([]EnvVarRef, 0, len(doc.Workflow.EnvironmentVariables)),
		ConversationVariables: make([]ConversationVariableRef, 0, len(doc.Workflow.ConversationVariables)),
		OpeningStatement:      features.OpeningStatement,
		FileUpload:            fileUploadFeature(features.FileUpload),
		InputVariables:        make([]InputVariableRef, 0),
	}

	for _, node := range doc.Workflow.Graph.Nodes {
		id := strings.TrimSpace(node.ID)
		var envelope dslNodeEnvelope
		if err := decodeNodeData(node, &envelope); err != nil {
			return nil, err
		}
		nodeType := strings.TrimSpace(envelope.Type)
		nodeTitle := strings.TrimSpace(envelope.Title)
		memory, err := decodeNodeMemory(node, nodeType)
		if err != nil {
			return nil, err
		}
		app.Nodes = append(app.Nodes, NodeRef{ID: id, Type: nodeType, Title: nodeTitle, Memory: memory})
		switch nodeType {
		case "llm", "question-classifier", "parameter-extractor":
			var data dslModelNodeData
			if err := decodeNodeData(node, &data); err != nil {
				return nil, err
			}
			if strings.TrimSpace(data.Model.Provider) == "" && len(data.ModelSelector) == 0 {
				continue
			}
			app.Models = append(app.Models, ModelRef{
				NodeID:        id,
				NodeType:      nodeType,
				ProviderID:    strings.TrimSpace(data.Model.Provider),
				ModelName:     strings.TrimSpace(data.Model.Name),
				ModelType:     strings.TrimSpace(data.Model.ModelType),
				Mode:          strings.TrimSpace(data.Model.Mode),
				ModelSelector: slices.Clone(data.ModelSelector),
			})
		case "start":
			var data dslStartVariables
			if err := decodeNodeData(node, &data); err != nil {
				return nil, err
			}
			for _, variable := range data.Variables {
				app.InputVariables = append(app.InputVariables, InputVariableRef{
					Name:              strings.TrimSpace(variable.Variable),
					Type:              strings.TrimSpace(variable.Type),
					MaxLength:         variable.MaxLength,
					AllowedTypes:      variable.AllowedTypes,
					AllowedExtensions: variable.AllowedExtensions,
					AllowedMethods:    variable.AllowedMethods,
				})
			}
		case "tool":
			var data dslToolNodeData
			if err := decodeNodeData(node, &data); err != nil {
				return nil, err
			}
			if strings.TrimSpace(data.ProviderID) == "" {
				continue
			}
			app.Tools = append(app.Tools, ToolRef{
				NodeID:       id,
				PluginID:     strings.TrimSpace(data.PluginID),
				ProviderID:   strings.TrimSpace(data.ProviderID),
				ProviderType: strings.TrimSpace(data.ProviderType),
				ProviderName: strings.TrimSpace(data.ProviderName),
			})
		case "trigger-plugin":
			var data dslTriggerNodeData
			if err := decodeNodeData(node, &data); err != nil {
				return nil, err
			}
			app.Triggers = append(app.Triggers, TriggerRef{
				NodeID:       id,
				PluginID:     strings.TrimSpace(data.PluginID),
				ProviderID:   strings.TrimSpace(data.ProviderID),
				ProviderType: strings.TrimSpace(data.ProviderType),
				ProviderName: strings.TrimSpace(data.ProviderName),
			})
		}
	}

	for _, env := range doc.Workflow.EnvironmentVariables {
		app.EnvVars = append(app.EnvVars, EnvVarRef{
			Name:         strings.TrimSpace(env.Name),
			DefaultValue: env.Value.value,
			ValueType:    strings.TrimSpace(env.ValueType),
			Description:  env.Description,
		})
	}

	conversationVariables, err := conversationVariableRefs(doc.Workflow.ConversationVariables)
	if err != nil {
		return nil, err
	}
	app.ConversationVariables = conversationVariables

	return app, nil
}

const maxConversationVariableNameBytes = 255

func conversationVariableRefs(variables []dslConversationVariable) ([]ConversationVariableRef, error) {
	refs := make([]ConversationVariableRef, 0, len(variables))
	ids := make(map[string]struct{}, len(variables))
	names := make(map[string]struct{}, len(variables))
	for _, variable := range variables {
		id := strings.TrimSpace(variable.ID)
		name := strings.TrimSpace(variable.Name)
		valueType := strings.TrimSpace(variable.ValueType)
		if _, err := uuid.Parse(id); err != nil {
			return nil, fmt.Errorf("dsl: invalid conversation variable id %q: %w", id, ErrInvalidDSL)
		}
		if name == "" || len(name) > maxConversationVariableNameBytes || valueType == "" ||
			len(variable.Selector) != 2 || variable.Selector[0] != "conversation" || variable.Selector[1] != name {
			return nil, fmt.Errorf("dsl: invalid conversation variable %q: %w", name, ErrInvalidDSL)
		}
		if _, exists := ids[id]; exists {
			return nil, fmt.Errorf("dsl: duplicate conversation variable id %q: %w", id, ErrInvalidDSL)
		}
		if _, exists := names[name]; exists {
			return nil, fmt.Errorf("dsl: duplicate conversation variable name %q: %w", name, ErrInvalidDSL)
		}
		ids[id] = struct{}{}
		names[name] = struct{}{}
		refs = append(refs, ConversationVariableRef{
			ID:          id,
			Name:        name,
			Description: variable.Description,
			ValueType:   valueType,
			Value:       normalizeWebAppValue(variable.Value),
		})
	}
	return refs, nil
}

func ParseWebAppParameters(raw []byte) (*WebAppParameters, error) {
	var doc dslDocument
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("dsl: parse webapp parameters: %w (%w)", ErrInvalidDSL, err)
	}

	features := make(map[string]any)
	if !doc.Workflow.Features.IsZero() {
		var decoded map[string]any
		if err := doc.Workflow.Features.Decode(&decoded); err != nil {
			return nil, fmt.Errorf("dsl: parse workflow features: %w (%w)", ErrInvalidDSL, err)
		}
		if decoded != nil {
			features = normalizeWebAppValue(decoded).(map[string]any)
		}
	}
	parameters := &WebAppParameters{
		Features:      features,
		UserInputForm: make([]map[string]any, 0),
	}

	for _, node := range doc.Workflow.Graph.Nodes {
		var envelope dslNodeEnvelope
		if err := decodeNodeData(node, &envelope); err != nil {
			return nil, err
		}
		if strings.TrimSpace(envelope.Type) != "start" {
			continue
		}
		var data dslStartNodeData
		if err := decodeNodeData(node, &data); err != nil {
			return nil, err
		}
		parameters.UserInputForm = make([]map[string]any, 0, len(data.Variables))
		for _, variable := range data.Variables {
			controlType, _ := variable["type"].(string)
			controlType = strings.TrimSpace(controlType)
			if _, ok := webAppControlTypes[controlType]; !ok {
				continue
			}
			fields := make(map[string]any, len(variable))
			for key, value := range variable {
				if key != "type" {
					fields[key] = normalizeWebAppValue(value)
				}
			}
			parameters.UserInputForm = append(parameters.UserInputForm, map[string]any{
				controlType: fields,
			})
		}
		break
	}

	return parameters, nil
}

func decodeFeatures(features yaml.Node) (dslFeatures, error) {
	if features.IsZero() {
		return dslFeatures{}, nil
	}
	var decoded dslFeatures
	if err := features.Decode(&decoded); err != nil {
		return dslFeatures{}, fmt.Errorf("dsl: parse workflow features: %w (%w)", ErrInvalidDSL, err)
	}
	return decoded, nil
}

func fileUploadFeature(fileUpload *dslFileUpload) *FileUploadFeature {
	if fileUpload == nil {
		return nil
	}
	return &FileUploadFeature{
		Enabled:           fileUpload.Enabled,
		NumberLimits:      fileUpload.NumberLimits,
		AllowedTypes:      fileUpload.AllowedTypes,
		AllowedExtensions: fileUpload.AllowedExtensions,
		AllowedMethods:    fileUpload.AllowedMethods,
	}
}

// decodeNodeMemory reads the memory block of the node types that consume
// conversation history. Other types are left alone: only these three carry a
// memory block whose shape is known, and a stray key of the same name
// elsewhere must not fail the parse.
func decodeNodeMemory(node dslNode, nodeType string) (*NodeMemory, error) {
	switch nodeType {
	case "llm", "question-classifier", "parameter-extractor":
	default:
		return nil, nil
	}
	var data dslMemoryNodeData
	if err := decodeNodeData(node, &data); err != nil {
		return nil, err
	}
	if data.Memory == nil {
		return nil, nil
	}
	memory := &NodeMemory{}
	if data.Memory.Window != nil {
		memory.WindowEnabled = data.Memory.Window.Enabled
		memory.WindowSize = data.Memory.Window.Size
	}
	return memory, nil
}

func decodeNodeData(node dslNode, target any) error {
	if err := node.Data.Decode(target); err != nil {
		return fmt.Errorf("dsl: parse node %q data: %w (%w)", strings.TrimSpace(node.ID), ErrInvalidDSL, err)
	}
	return nil
}

func normalizeWebAppValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		normalized := make(map[string]any, len(value))
		for key, item := range value {
			normalized[key] = normalizeWebAppValue(item)
		}
		return normalized
	case []any:
		normalized := make([]any, len(value))
		for i, item := range value {
			normalized[i] = normalizeWebAppValue(item)
		}
		return normalized
	case int:
		return float64(value)
	case int8:
		return float64(value)
	case int16:
		return float64(value)
	case int32:
		return float64(value)
	case int64:
		return float64(value)
	case uint:
		return float64(value)
	case uint8:
		return float64(value)
	case uint16:
		return float64(value)
	case uint32:
		return float64(value)
	case uint64:
		return float64(value)
	case float32:
		return float64(value)
	default:
		return value
	}
}

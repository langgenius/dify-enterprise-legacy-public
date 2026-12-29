package biz

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type ModelTypeUnsupportedError struct{ ProviderID string }

func (e *ModelTypeUnsupportedError) Error() string { return ErrModelTypeUnsupported.Error() }
func (e *ModelTypeUnsupportedError) Unwrap() error { return ErrModelTypeUnsupported }

type ToolDeclaration struct {
	ProviderID                string
	HasCredentialsSchema      bool
	HasOAuthCredentialsSchema bool
	ProviderName              string
	Icon                      string
	IconDark                  string
}

type ModelDeclaration struct {
	PluginUniqueIdentifier      string
	ProviderID                  string
	ProviderName                string
	SupportedModelTypes         []string
	HasProviderCredentialSchema bool
	HasModelCredentialSchema    bool
	Icon                        string
	IconDark                    string
}

type PluginDeclarations interface {
	Tool(ctx context.Context, tenantID uuid.UUID, provider dsl.ProviderIdentity) (*ToolDeclaration, error)
	Model(ctx context.Context, tenantID uuid.UUID, provider dsl.ProviderIdentity) (*ModelDeclaration, error)
}

type requirementDecision struct {
	Required               bool
	Category               appdeploy.PluginCategory
	ProviderID             string
	PluginUniqueIdentifier string
	Icons                  CredentialSlotIcons
}

type CredentialSlotIcons struct {
	Icon     string
	IconDark string
}

type RuntimeRequirements struct {
	EnvVars         []dsl.EnvVarRef
	Credentials     []appdeploy.CredentialSlot
	CredentialIcons map[appdeploy.CredentialSlot]CredentialSlotIcons
}

type RuntimeRequirementsBuilder struct {
	plugins PluginDeclarations
}

func NewRuntimeRequirementsBuilder(plugins PluginDeclarations) *RuntimeRequirementsBuilder {
	return &RuntimeRequirementsBuilder{plugins: plugins}
}

func (b *RuntimeRequirementsBuilder) Build(ctx context.Context, tenantID uuid.UUID, parsed *dsl.ParsedApp) (*RuntimeRequirements, error) {
	credentials := make([]appdeploy.CredentialSlot, 0, len(parsed.Tools)+len(parsed.Models))
	icons := make(map[appdeploy.CredentialSlot]CredentialSlotIcons)
	seen := make(map[appdeploy.CredentialSlot]struct{})
	appendCredentialOnce := func(slot appdeploy.CredentialSlot, decision requirementDecision) {
		if _, ok := seen[slot]; ok {
			return
		}
		seen[slot] = struct{}{}
		credentials = append(credentials, slot)
		icons[slot] = decision.Icons
	}

	for _, tool := range parsed.Tools {
		decision, err := b.buildToolRequirement(ctx, tenantID, tool)
		if err != nil {
			return nil, err
		}
		if decision.Required {
			appendCredentialOnce(appdeploy.CredentialSlot{ProviderID: decision.ProviderID, Category: decision.Category}, decision)
		}
	}
	envVars := make([]dsl.EnvVarRef, 0, len(parsed.EnvVars))
	envByName := make(map[string]dsl.EnvVarRef, len(parsed.EnvVars))
	for _, env := range parsed.EnvVars {
		name := strings.TrimSpace(env.Name)
		if name == "" {
			continue
		}
		if _, ok := envByName[name]; ok {
			continue
		}
		env.Name = name
		envByName[name] = env
		envVars = append(envVars, env)
	}
	for _, model := range parsed.Models {
		resolved, err := configuredModelRequirement(model, envByName)
		if err != nil {
			return nil, err
		}
		decision, err := b.buildModelRequirement(ctx, tenantID, resolved)
		if err != nil {
			return nil, err
		}
		if decision.Required {
			appendCredentialOnce(appdeploy.CredentialSlot{ProviderID: decision.ProviderID, Category: decision.Category}, decision)
		}
	}
	return &RuntimeRequirements{
		EnvVars:         envVars,
		Credentials:     credentials,
		CredentialIcons: icons,
	}, nil
}

func configuredModelRequirement(ref dsl.ModelRef, envByName map[string]dsl.EnvVarRef) (dsl.ModelRef, error) {
	if ref.NodeType != "llm" || len(ref.ModelSelector) == 0 {
		return ref, nil
	}
	if ref.ModelSelector[0] != "env" {
		return ref, nil
	}
	if len(ref.ModelSelector) != 2 {
		return dsl.ModelRef{}, fmt.Errorf("llm node %q has invalid environment model selector: %w", ref.NodeID, ErrInvalidArgument)
	}
	key := strings.TrimSpace(ref.ModelSelector[1])
	if key == "" {
		return dsl.ModelRef{}, fmt.Errorf("llm node %q has empty environment model selector key: %w", ref.NodeID, ErrInvalidArgument)
	}
	env, ok := envByName[key]
	if !ok || appdeploy.NormalizeEnvVarValueType(env.ValueType) != appdeploy.EnvVarValueTypeLLM {
		return dsl.ModelRef{}, fmt.Errorf("llm node %q references undeclared llm environment variable %q: %w", ref.NodeID, key, ErrInvalidArgument)
	}
	if env.DefaultValue == nil {
		return dsl.ModelRef{}, fmt.Errorf("llm environment variable %q has no configured value: %w", key, ErrInvalidArgument)
	}
	selected, err := parseLLMValue(*env.DefaultValue)
	if err != nil {
		return dsl.ModelRef{}, fmt.Errorf("llm environment variable %q: %w", key, err)
	}
	if strings.TrimSpace(ref.Mode) != selected.Mode {
		return dsl.ModelRef{}, fmt.Errorf(
			"llm node %q mode %q does not match environment model mode %q: %w",
			ref.NodeID,
			ref.Mode,
			selected.Mode,
			ErrInvalidArgument,
		)
	}
	ref.ProviderID = selected.Provider
	ref.ModelName = selected.Name
	return ref, nil
}

func (b *RuntimeRequirementsBuilder) buildToolRequirement(
	ctx context.Context,
	tenantID uuid.UUID,
	ref dsl.ToolRef,
) (requirementDecision, error) {
	switch classifyToolProvider(ref) {
	case toolProviderKindPlugin:
	case toolProviderKindWorkflow:
		// A workflow tool holds no credential of its own: the workflow it
		// calls contributes its own slots as a template of the same artifact.
		return requirementDecision{}, nil
	case toolProviderKindBuiltin, toolProviderKindUnsupported:
		return requirementDecision{}, nil
	default:
		return requirementDecision{}, ErrToolProviderTypeInvalid
	}
	provider, err := dsl.ParseProviderIdentity(ref.ProviderID)
	if err != nil {
		return requirementDecision{}, err
	}
	if pluginID := strings.TrimSpace(ref.PluginID); pluginID != "" && pluginID != provider.PluginID {
		return requirementDecision{}, fmt.Errorf(
			"tool plugin id %q does not match provider id %q: %w",
			pluginID,
			provider.FullID,
			dsl.ErrProviderIDInvalid,
		)
	}
	decl, err := b.plugins.Tool(ctx, tenantID, provider)
	if err != nil {
		return requirementDecision{}, err
	}
	if decl == nil {
		return requirementDecision{}, ErrToolDeclarationNotFound
	}
	required := decl.HasCredentialsSchema || decl.HasOAuthCredentialsSchema
	return requirementDecision{
		Required:   required,
		Category:   appdeploy.PluginCategoryTool,
		ProviderID: provider.FullID,
		Icons:      CredentialSlotIcons{Icon: decl.Icon, IconDark: decl.IconDark},
	}, nil
}

func (b *RuntimeRequirementsBuilder) buildModelRequirement(
	ctx context.Context,
	tenantID uuid.UUID,
	ref dsl.ModelRef,
) (requirementDecision, error) {
	provider, err := dsl.ParseProviderIdentity(ref.ProviderID)
	if err != nil {
		return requirementDecision{}, err
	}
	decl, err := b.plugins.Model(ctx, tenantID, provider)
	if err != nil {
		return requirementDecision{}, err
	}
	if decl == nil {
		return requirementDecision{}, ErrModelDeclarationNotFound
	}
	if !modelTypeSupported(ref.ModelType, decl.SupportedModelTypes) {
		return requirementDecision{}, &ModelTypeUnsupportedError{ProviderID: provider.FullID}
	}
	required := decl.HasProviderCredentialSchema || decl.HasModelCredentialSchema
	return requirementDecision{
		Required:               required,
		Category:               appdeploy.PluginCategoryModel,
		ProviderID:             provider.FullID,
		PluginUniqueIdentifier: decl.PluginUniqueIdentifier,
		Icons:                  CredentialSlotIcons{Icon: decl.Icon, IconDark: decl.IconDark},
	}, nil
}

func modelTypeSupported(modelType string, supported []string) bool {
	if strings.TrimSpace(modelType) == "" || len(supported) == 0 {
		return true
	}
	for _, item := range supported {
		if strings.TrimSpace(item) == strings.TrimSpace(modelType) {
			return true
		}
	}
	return false
}

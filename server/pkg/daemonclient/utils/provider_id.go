package utils

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
)

// GenericProviderID represents a provider identifier with organization, plugin name, and provider name.
type GenericProviderID struct {
	Organization string
	PluginName   string
	ProviderName string
	IsHardcoded  bool
}

// String returns the full provider ID string in format: organization/plugin_name/provider_name
func (p *GenericProviderID) String() string {
	return fmt.Sprintf("%s/%s/%s", p.Organization, p.PluginName, p.ProviderName)
}

// PluginID returns the plugin ID in format: organization/plugin_name
func (p *GenericProviderID) PluginID() string {
	return fmt.Sprintf("%s/%s", p.Organization, p.PluginName)
}

// IsLanggenius checks if the provider belongs to the langgenius organization
func (p *GenericProviderID) IsLanggenius() bool {
	return p.Organization == "langgenius"
}

// NewGenericProviderID parses a provider string and returns a GenericProviderID.
// Supports formats:
// - "organization/plugin_name/provider_name" (full format)
// - "provider_name" (shorthand, expands to "langgenius/provider_name/provider_name")
func NewGenericProviderID(value string, isHardcoded bool) (*GenericProviderID, error) {
	if value == "" {
		return nil, errors.NewNotFound("provider id cannot be empty")
	}

	// Check if the value is a valid plugin id with format: organization/plugin_name/provider_name
	fullFormatRegex := regexp.MustCompile(`^[a-z0-9_-]+/[a-z0-9_-]+/[a-z0-9_-]+$`)
	if fullFormatRegex.MatchString(value) {
		parts := strings.Split(value, "/")
		return &GenericProviderID{
			Organization: parts[0],
			PluginName:   parts[1],
			ProviderName: parts[2],
			IsHardcoded:  isHardcoded,
		}, nil
	}

	// Check if matches single provider name format [a-z0-9_-]+
	shortFormatRegex := regexp.MustCompile(`^[a-z0-9_-]+$`)
	if shortFormatRegex.MatchString(value) {
		// Expand to langgenius/value/value
		return &GenericProviderID{
			Organization: "langgenius",
			PluginName:   value,
			ProviderName: value,
			IsHardcoded:  isHardcoded,
		}, nil
	}

	return nil, errors.NewInvalid(fmt.Sprintf("invalid format for provider id: %q", value))
}

// ModelProviderID extends GenericProviderID with model-specific logic
type ModelProviderID struct {
	*GenericProviderID
}

// NewModelProviderID creates a new ModelProviderID with model-specific mappings
func NewModelProviderID(value string, isHardcoded bool) (*ModelProviderID, error) {
	genericID, err := NewGenericProviderID(value, isHardcoded)
	if err != nil {
		return nil, err
	}

	// Apply model-specific mappings
	if genericID.Organization == "langgenius" && genericID.ProviderName == "google" {
		genericID.PluginName = "gemini"
	}

	return &ModelProviderID{GenericProviderID: genericID}, nil
}

// ToolProviderID extends GenericProviderID with tool-specific logic
type ToolProviderID struct {
	*GenericProviderID
}

// NewToolProviderID creates a new ToolProviderID with tool-specific mappings
func NewToolProviderID(value string, isHardcoded bool) (*ToolProviderID, error) {
	genericID, err := NewGenericProviderID(value, isHardcoded)
	if err != nil {
		return nil, err
	}

	// Apply tool-specific mappings
	if genericID.Organization == "langgenius" {
		specialToolProviders := []string{"jina", "siliconflow", "stepfun", "gitee_ai", "openai"}
		for _, provider := range specialToolProviders {
			if genericID.ProviderName == provider {
				genericID.PluginName = provider + "_tool"
				break
			}
		}
	}

	return &ToolProviderID{GenericProviderID: genericID}, nil
}

// PluginProviderID is a helper type for backward compatibility
type PluginProviderID struct {
	PluginID     string
	ProviderName string
}

// NewPluginProviderID parses a provider string and returns a PluginProviderID.
// This function is kept for backward compatibility but internally uses the new logic.
func NewPluginProviderID(provider string) *PluginProviderID {
	genericID, err := NewGenericProviderID(provider, false)
	if err != nil {
		// Fallback to old behavior for invalid inputs
		return &PluginProviderID{
			PluginID:     provider,
			ProviderName: provider,
		}
	}

	return &PluginProviderID{
		PluginID:     genericID.PluginID(),
		ProviderName: genericID.ProviderName,
	}
}

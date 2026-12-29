package utils

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/langgenius/dify-enterprise/pkg/util/redact"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"github.com/mohae/deepcopy"
)

// I18nObject represents internationalization object
type I18nObject struct {
	En   string `json:"en,omitempty"`
	ZhCN string `json:"zh_Hans,omitempty"`
	// Add other languages as needed
}

// AppSelectorScope represents app selector scope
type AppSelectorScope struct {
	// Define fields as needed
}

// ModelSelectorScope represents model selector scope
type ModelSelectorScope struct {
	// Define fields as needed
}

// ToolSelectorScope represents tool selector scope
type ToolSelectorScope struct {
	// Define fields as needed
}

// BasicProviderConfig represents the basic provider configuration
type BasicProviderConfig struct {
	Type plugin_entities.ConfigType `json:"type"`
	Name string                     `json:"name"`
}

// ProviderConfigOption represents an option in provider configuration
type ProviderConfigOption struct {
	Value string     `json:"value"`
	Label I18nObject `json:"label"`
}

// ProviderConfig represents the extended provider configuration
type ProviderConfig struct {
	BasicProviderConfig
	Scope       any                     `json:"scope,omitempty"` // Can be AppSelectorScope, ModelSelectorScope, or ToolSelectorScope
	Required    bool                    `json:"required,omitempty"`
	Default     any                     `json:"default,omitempty"` // Can be int or string
	Options     []*ProviderConfigOption `json:"options,omitempty"`
	Label       *I18nObject             `json:"label,omitempty"`
	Help        *I18nObject             `json:"help,omitempty"`
	URL         string                  `json:"url,omitempty"`
	Placeholder *I18nObject             `json:"placeholder,omitempty"`
}

// ToBasicProviderConfig converts ProviderConfig to BasicProviderConfig
func (pc *ProviderConfig) ToBasicProviderConfig() *BasicProviderConfig {
	return &BasicProviderConfig{
		Type: pc.Type,
		Name: pc.Name,
	}
}

// ProviderConfigCache interface for caching provider configurations
type ProviderConfigCache interface {
	Get() map[string]any
	Set(data map[string]any)
}

// MemoryProviderConfigCache is a simple in-memory implementation of ProviderConfigCache
type MemoryProviderConfigCache struct {
	cache map[string]any
}

// NewMemoryProviderConfigCache creates a new memory-based cache
func NewMemoryProviderConfigCache() *MemoryProviderConfigCache {
	return &MemoryProviderConfigCache{}
}

// Get retrieves cached data
func (m *MemoryProviderConfigCache) Get() map[string]any {
	if m.cache == nil || len(m.cache) == 0 {
		return nil
	}
	// Return a copy to avoid external modifications
	result := make(map[string]any)
	maps.Copy(result, m.cache)
	return result
}

// Set stores data in cache
func (m *MemoryProviderConfigCache) Set(data map[string]any) {
	if m.cache == nil {
		m.cache = make(map[string]any)
	}
	// Store a copy to avoid external modifications
	maps.Copy(m.cache, data)
}

// ProviderConfigEncrypter handles encryption/decryption of provider configurations
type ProviderConfigEncrypter struct {
	TenantID            string
	Config              []*BasicProviderConfig
	ProviderConfigCache ProviderConfigCache
	KeyProvider         kms.KeyProvider
}

// NewProviderConfigEncrypter creates a new provider config encrypter
func NewProviderConfigEncrypter(
	tenantID string,
	config []*BasicProviderConfig,
	providerConfigCache ProviderConfigCache,
	keyProvider kms.KeyProvider,
) *ProviderConfigEncrypter {
	if providerConfigCache == nil {
		providerConfigCache = NewMemoryProviderConfigCache()
	}

	return &ProviderConfigEncrypter{
		TenantID:            tenantID,
		Config:              config,
		ProviderConfigCache: providerConfigCache,
		KeyProvider:         keyProvider,
	}
}

// deepCopy creates a deep copy of the data map
func (pce *ProviderConfigEncrypter) deepCopy(data map[string]string) map[string]string {
	result := make(map[string]string)
	maps.Copy(result, data)
	return result
}

// deepCopyInterface creates a deep copy of the data map with interface{} values.
func (pce *ProviderConfigEncrypter) deepCopyInterface(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	copied := deepcopy.Copy(data)
	return copied.(map[string]any)
}

// Encrypt encrypts tool credentials with tenant id
// Returns a deep copy of credentials with encrypted values
func (pce *ProviderConfigEncrypter) Encrypt(ctx context.Context, data map[string]string) (map[string]string, error) {
	data = pce.deepCopy(data)

	// Get fields that need to be encrypted
	fields := make(map[string]*BasicProviderConfig)
	for _, credential := range pce.Config {
		fields[credential.Name] = credential
	}

	for fieldName, field := range fields {
		if field.Type == plugin_entities.CONFIG_TYPE_SECRET_INPUT {
			if value, exists := data[fieldName]; exists {
				if value == redact.RedactedDynamic {
					continue
				}
				encrypted, err := pce.KeyProvider.Encrypt(ctx, pce.TenantID, value)
				if err != nil {
					return nil, fmt.Errorf("failed to encrypt field %s: %w", fieldName, err)
				}
				data[fieldName] = encrypted
			}
		}
	}

	return data, nil
}

// MaskToolCredentials masks tool credentials
// Returns a deep copy of credentials with masked values
func (pce *ProviderConfigEncrypter) MaskToolCredentials(data map[string]any) map[string]any {
	data = pce.deepCopyInterface(data)

	// Get fields that need to be masked
	fields := make(map[string]*BasicProviderConfig)
	for _, credential := range pce.Config {
		fields[credential.Name] = credential
	}

	for fieldName, field := range fields {
		if field.Type == plugin_entities.CONFIG_TYPE_SECRET_INPUT {
			if value, exists := data[fieldName]; exists {
				if strValue, ok := value.(string); ok && strValue != "" {
					if len(strValue) > 6 {
						masked := strValue[:2] + strings.Repeat("*", len(strValue)-4) + strValue[len(strValue)-2:]
						data[fieldName] = masked
					} else {
						data[fieldName] = strings.Repeat("*", len(strValue))
					}
				}
			}
		}
	}

	return data
}

// Decrypt decrypts tool credentials with tenant id
// Returns a deep copy of credentials with decrypted values
func (pce *ProviderConfigEncrypter) Decrypt(ctx context.Context, data map[string]string) (map[string]any, error) {
	// Check cache first
	if cached := pce.ProviderConfigCache.Get(); cached != nil {
		return cached, nil
	}

	dataCopy := pce.deepCopy(data)
	result := make(map[string]any)

	// Convert string map to interface map
	for k, v := range dataCopy {
		result[k] = v
	}

	// Get fields that need to be decrypted
	fields := make(map[string]*BasicProviderConfig)
	for _, credential := range pce.Config {
		fields[credential.Name] = credential
	}

	for fieldName, field := range fields {
		if field.Type == plugin_entities.CONFIG_TYPE_SECRET_INPUT {
			if value, exists := result[fieldName]; exists {
				if strValue, ok := value.(string); ok && strValue != "" {
					decrypted, err := pce.KeyProvider.Decrypt(ctx, pce.TenantID, strValue)
					if err != nil {
						return nil, fmt.Errorf("failed to decrypt field %s: %w", fieldName, err)
					}
					result[fieldName] = decrypted
				}
			}
		}
	}

	// Cache the result
	pce.ProviderConfigCache.Set(result)
	return result, nil
}

// Example usage functions

// CreateBasicProviderConfigs creates a slice of basic provider configurations
func CreateBasicProviderConfigs(configs []map[string]any) []*BasicProviderConfig {
	var result []*BasicProviderConfig

	for _, config := range configs {
		if typeStr, ok := config["type"].(string); ok {
			if name, ok := config["name"].(string); ok {
				configType := plugin_entities.ConfigType(typeStr)
				result = append(result, &BasicProviderConfig{
					Type: configType,
					Name: name,
				})
			}
		}
	}

	return result
}

func (pce *ProviderConfigEncrypter) GetHidden(data map[string]string) (map[string]string, error) {
	data = pce.deepCopy(data)

	// Get fields that need to be hidden
	fields := make(map[string]*BasicProviderConfig)
	for _, credential := range pce.Config {
		fields[credential.Name] = credential
	}

	for fieldName, field := range fields {
		if field.Type == plugin_entities.CONFIG_TYPE_SECRET_INPUT {
			if _, exists := data[fieldName]; exists {
				data[fieldName] = redact.RedactedDynamic
			}
		}
	}

	return data, nil
}

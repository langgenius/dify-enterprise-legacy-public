package plugincredential

import (
	"context"
	"fmt"
	"maps"

	"github.com/langgenius/dify-enterprise/pkg/kms"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/utils"
	"github.com/langgenius/dify-enterprise/pkg/util/redact"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

// EncryptionHelper provides encryption and decryption operations for credentials
type EncryptionHelper struct {
	globalKeyProvider kms.KeyProvider
	tenantKeyProvider kms.KeyProvider
}

// NewEncryptionHelper creates a new EncryptionHelper
func NewEncryptionHelper(
	globalKeyProvider kms.KeyProvider,
	tenantKeyProvider kms.KeyProvider,
) *EncryptionHelper {
	return &EncryptionHelper{
		globalKeyProvider: globalKeyProvider,
		tenantKeyProvider: tenantKeyProvider,
	}
}

// EncryptArgs encrypts secret fields in args and returns a new map.
// If tenantID is empty, uses the global key provider.
func (h *EncryptionHelper) EncryptArgs(ctx context.Context, args map[string]any, secretFields []string, tenantID string) (map[string]any, error) {
	basicConfigs := h.buildBasicConfigs(secretFields)
	keyProvider := h.selectKeyProvider(tenantID)

	encrypter := utils.NewProviderConfigEncrypter(
		tenantID,
		basicConfigs,
		utils.NewMemoryProviderConfigCache(),
		keyProvider,
	)

	secretValues, err := extractSecretStrings(args, secretFields)
	if err != nil {
		return nil, err
	}

	encrypted, err := encrypter.Encrypt(ctx, secretValues)
	if err != nil {
		return nil, err
	}

	return mergeSecretStrings(args, encrypted), nil
}

// DecryptArgs decrypts secret fields in args and returns a new map.
// If tenantID is empty, uses the global key provider.
func (h *EncryptionHelper) DecryptArgs(ctx context.Context, args map[string]any, secretFields []string, tenantID string) (map[string]any, error) {
	basicConfigs := h.buildBasicConfigs(secretFields)
	keyProvider := h.selectKeyProvider(tenantID)

	encrypter := utils.NewProviderConfigEncrypter(
		tenantID,
		basicConfigs,
		utils.NewMemoryProviderConfigCache(),
		keyProvider,
	)

	secretValues, err := extractSecretStrings(args, secretFields)
	if err != nil {
		return nil, err
	}

	decrypted, err := encrypter.Decrypt(ctx, secretValues)
	if err != nil {
		return nil, err
	}

	return mergeSecretInterfaces(args, decrypted), nil
}

// GetHiddenArgs replaces secret fields with HIDDEN_TOKEN and returns a new map.
func (h *EncryptionHelper) GetHiddenArgs(args map[string]any, secretFields []string) (map[string]any, error) {
	basicConfigs := h.buildBasicConfigs(secretFields)
	encrypter := utils.NewProviderConfigEncrypter(
		"",
		basicConfigs,
		utils.NewMemoryProviderConfigCache(),
		h.globalKeyProvider,
	)

	secretValues, err := extractSecretStrings(args, secretFields)
	if err != nil {
		return nil, err
	}

	hidden, err := encrypter.GetHidden(secretValues)
	if err != nil {
		return nil, err
	}

	return mergeSecretStrings(args, hidden), nil
}

// EncryptForTenantArgs encrypts secret fields with tenant key and returns a new map.
func (h *EncryptionHelper) EncryptForTenantArgs(ctx context.Context, args map[string]any, secretFields []string, tenantID string) (map[string]any, error) {
	basicConfigs := h.buildBasicConfigs(secretFields)
	encrypter := utils.NewProviderConfigEncrypter(
		tenantID,
		basicConfigs,
		utils.NewMemoryProviderConfigCache(),
		h.tenantKeyProvider,
	)

	secretValues, err := extractSecretStrings(args, secretFields)
	if err != nil {
		return nil, err
	}

	encrypted, err := encrypter.Encrypt(ctx, secretValues)
	if err != nil {
		return nil, err
	}

	return mergeSecretStrings(args, encrypted), nil
}

// Encrypt encrypts the sensitive fields in the credential
// If tenantID is empty, uses the global key provider
func (h *EncryptionHelper) Encrypt(ctx context.Context, credential *Credential, secretFields []string, tenantID string) error {
	encrypted, err := h.EncryptArgs(ctx, credential.PluginArgs, secretFields, tenantID)
	if err != nil {
		return err
	}

	credential.PluginArgs = encrypted
	return nil
}

// Decrypt decrypts the sensitive fields in the credential
// If tenantID is empty, uses the global key provider
func (h *EncryptionHelper) Decrypt(ctx context.Context, credential *Credential, secretFields []string, tenantID string) error {
	decrypted, err := h.DecryptArgs(ctx, credential.PluginArgs, secretFields, tenantID)
	if err != nil {
		return err
	}

	credential.PluginArgs = decrypted
	return nil
}

// GetHidden replaces sensitive field values with HIDDEN_TOKEN for display
func (h *EncryptionHelper) GetHidden(credential *Credential, secretFields []string) error {
	hidden, err := h.GetHiddenArgs(credential.PluginArgs, secretFields)
	if err != nil {
		return err
	}

	credential.PluginArgs = hidden
	return nil
}

// EncryptForTenant encrypts credential for a specific tenant and returns the map
// Used when syncing credentials to workspace-specific Dify DB entries
func (h *EncryptionHelper) EncryptForTenant(ctx context.Context, credential *Credential, secretFields []string, tenantID string) (map[string]any, error) {
	return h.EncryptForTenantArgs(ctx, credential.PluginArgs, secretFields, tenantID)
}

// ReplaceHiddenTokens replaces HIDDEN_TOKEN values with actual decrypted values from existing credential
// Returns true if any non-hidden changes were detected (added, removed, or modified fields)
func (h *EncryptionHelper) ReplaceHiddenTokens(newCredential *Credential, existingDecrypted *Credential, secretFields []string) bool {
	hasChanges := false

	for _, fieldName := range secretFields {
		newValue, newExists := newCredential.PluginArgs[fieldName]
		existingValue, existingExists := existingDecrypted.PluginArgs[fieldName]

		if !newExists && !existingExists {
			// Both don't exist, no change
			continue
		}

		if !newExists || !existingExists {
			// One exists, one doesn't, there's a change (field added or removed)
			hasChanges = true
			continue
		}

		// If frontend sends HIDDEN_TOKEN, replace it with decrypted existing value
		if newValue == redact.RedactedDynamic {
			newCredential.PluginArgs[fieldName] = existingValue
			// No change since we're using the existing value
			continue
		}

		// Compare actual values for changes
		if newValue != existingValue {
			hasChanges = true
		}
	}

	return hasChanges
}

// buildBasicConfigs creates BasicProviderConfig slice from secret field names
func (h *EncryptionHelper) buildBasicConfigs(secretFields []string) []*utils.BasicProviderConfig {
	configs := make([]*utils.BasicProviderConfig, 0, len(secretFields))
	for _, fieldName := range secretFields {
		configs = append(configs, &utils.BasicProviderConfig{
			Type: plugin_entities.CONFIG_TYPE_SECRET_INPUT,
			Name: fieldName,
		})
	}
	return configs
}

// selectKeyProvider returns the appropriate key provider based on tenantID
func (h *EncryptionHelper) selectKeyProvider(tenantID string) kms.KeyProvider {
	if tenantID == "" {
		return h.globalKeyProvider
	}
	return h.tenantKeyProvider
}

func copyArgs(args map[string]any) map[string]any {
	if args == nil {
		return map[string]any{}
	}
	copied := make(map[string]any, len(args))
	maps.Copy(copied, args)
	return copied
}

func extractSecretStrings(args map[string]any, secretFields []string) (map[string]string, error) {
	if args == nil {
		return map[string]string{}, nil
	}

	result := make(map[string]string, len(secretFields))
	for _, field := range secretFields {
		value, ok := args[field]
		if !ok || value == nil {
			continue
		}
		strValue, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("secret field %s must be string, got %T", field, value)
		}
		result[field] = strValue
	}
	return result, nil
}

func mergeSecretStrings(args map[string]any, secretValues map[string]string) map[string]any {
	merged := copyArgs(args)
	for k, v := range secretValues {
		merged[k] = v
	}
	return merged
}

func mergeSecretInterfaces(args map[string]any, secretValues map[string]any) map[string]any {
	merged := copyArgs(args)
	maps.Copy(merged, secretValues)
	return merged
}

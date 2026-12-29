package credentialregistry

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/redis/go-redis/v9"
)

type CredentialPolicy struct {
	PatternType            PatternType
	GlobalAllowCustomToken bool
	ExceptPlugins          []string
}

func (cp *CredentialPolicy) IsPluginAllowedToUseCustomToken(pluginFullName string) bool {
	pluginName, err := extractPluginNameFromFullName(pluginFullName)
	if err != nil {
		return false
	}
	if cp.GlobalAllowCustomToken {
		if slices.Contains(cp.ExceptPlugins, pluginName) {
			return false
		}
		return true
	}
	return slices.Contains(cp.ExceptPlugins, pluginName)
}

func (cm *CredentialManager) getCredentialPolicyKey(patternType PatternType) string {
	return fmt.Sprintf("%s:%s", CREDENTIAL_SET_KEY, patternType.String())
}

func (cm *CredentialManager) GetCredentialPolicy(ctx context.Context, patternType PatternType) (*CredentialPolicy, error) {
	val, err := cm.redis.Client().Get(ctx, cm.getCredentialPolicyKey(patternType)).Result()
	if err != nil {
		if err == redis.Nil {
			return &CredentialPolicy{
				PatternType:            patternType,
				GlobalAllowCustomToken: true,
				ExceptPlugins:          []string{},
			}, nil
		}
		return nil, fmt.Errorf("failed to get credential policy: %v", err)
	}

	if val == "" || val == "null" || val == "{}" {
		return &CredentialPolicy{
			PatternType:            patternType,
			GlobalAllowCustomToken: true,
			ExceptPlugins:          []string{},
		}, nil
	}

	var cp CredentialPolicy
	if err := json.Unmarshal([]byte(val), &cp); err != nil {
		return &CredentialPolicy{
			PatternType:            patternType,
			GlobalAllowCustomToken: true,
			ExceptPlugins:          []string{},
		}, nil
	}

	cp.PatternType = patternType
	return &cp, nil
}

func (cm *CredentialManager) UpdateCredentialPolicy(ctx context.Context, patternType PatternType, cp *CredentialPolicy) error {
	payload, err := json.Marshal(cp)
	if err != nil {
		return fmt.Errorf("failed to marshal credential policy: %v", err)
	}
	_, err = cm.redis.Set(ctx, cm.getCredentialPolicyKey(patternType), string(payload), 0)
	return err
}

func extractPluginNameFromFullName(fullName string) (string, error) {
	if fullName == "" {
		return "", fmt.Errorf("empty full name")
	}

	parts := strings.Split(fullName, "/")
	if len(parts) < 2 {
		return "", fmt.Errorf("invalid full name format: %s (expected at least 2 parts)", fullName)
	}
	if len(parts) >= 3 {
		parts = parts[:len(parts)-1]
	}

	return strings.Join(parts, "/"), nil
}

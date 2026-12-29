package apprunner

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"gopkg.in/yaml.v3"
)

type debugLoadSpec struct {
	bundle  enterpriseclient.RevisionBundle
	secrets enterpriseclient.RunSecrets
	reason  string
}

func parseDebugLoadRequest(req DebugLoadRequest) (debugLoadSpec, error) {
	rawYAML := strings.TrimSpace(req.YAML)
	if rawYAML == "" {
		return debugLoadSpec{}, newRunError(RunFailureInvalidRequest, "yaml is required", nil)
	}
	appName, err := debugDSLAppName(rawYAML)
	if err != nil {
		return debugLoadSpec{}, newRunError(RunFailureInvalidRequest, "debug workflow yaml is invalid", err)
	}
	idSegment := debugIDSegment(appName)
	if !isDebugIDSegment(idSegment) {
		yamlSum := sha256.Sum256([]byte(rawYAML))
		idSegment = hex.EncodeToString(yamlSum[:])[:12]
	}

	deploymentID, err := debugDeploymentID(req.DeploymentID, idSegment)
	if err != nil {
		return debugLoadSpec{}, err
	}
	revisionSum := sha256.Sum256([]byte(deploymentID + "\x00" + rawYAML))
	revisionID := cmp.Or(strings.TrimSpace(req.RevisionID), "debug-revision-"+hex.EncodeToString(revisionSum[:])[:12])
	if !isDebugIDSegment(revisionID) {
		return debugLoadSpec{}, newRunError(RunFailureInvalidRequest, "revision_id must be a safe id segment", nil)
	}
	credentialSlots, secrets, err := debugRevisionSecrets(req.Credentials)
	if err != nil {
		return debugLoadSpec{}, newRunError(RunFailureInvalidRequest, "debug credentials are invalid", err)
	}
	return debugLoadSpec{
		bundle: enterpriseclient.RevisionBundle{
			TenantID:        cmp.Or(strings.TrimSpace(req.TenantID), "debug-tenant"),
			AppID:           cmp.Or(strings.TrimSpace(req.AppID), "debug-app-"+idSegment),
			EnvironmentID:   cmp.Or(strings.TrimSpace(req.EnvironmentID), "debug-env"),
			DeploymentID:    deploymentID,
			RevisionID:      revisionID,
			SourceVersionID: cmp.Or(strings.TrimSpace(req.WorkflowID), "debug-workflow-"+idSegment),
			Kind:            appdeploy.KindWorkflow,
			DSL:             []byte(rawYAML),
			CredentialSlots: credentialSlots,
		},
		secrets: secrets,
		reason:  strings.TrimSpace(req.Reason),
	}, nil
}

func debugRevisionSecrets(
	credentials map[string]any,
) ([]enterpriseclient.CredentialSlot, enterpriseclient.RunSecrets, error) {
	slots := []enterpriseclient.CredentialSlot{}
	secrets := enterpriseclient.RunSecrets{
		SecretEnv:   map[string]string{},
		Credentials: []enterpriseclient.Credential{},
	}
	for key := range credentials {
		if key != "model_credentials" && key != "tool_credentials" {
			return nil, enterpriseclient.RunSecrets{}, fmt.Errorf("unsupported debug credential group %q", key)
		}
	}

	type modelCredential struct {
		Provider string         `json:"provider"`
		Vendor   string         `json:"vendor"`
		Values   map[string]any `json:"values"`
	}
	models, err := decodeDebugCredentialList[modelCredential](credentials["model_credentials"])
	if err != nil {
		return nil, enterpriseclient.RunSecrets{}, fmt.Errorf("model_credentials: %w", err)
	}
	for _, credential := range models {
		if strings.TrimSpace(credential.Provider) == "" || credential.Values == nil {
			return nil, enterpriseclient.RunSecrets{}, errors.New("model_credentials: provider and values are required")
		}
		payload, err := json.Marshal(credential.Values)
		if err != nil {
			return nil, enterpriseclient.RunSecrets{}, fmt.Errorf("model_credentials: encode values: %w", err)
		}
		slots = append(slots, enterpriseclient.CredentialSlot{
			ProviderID: credential.Provider,
			Category:   appdeploy.PluginCategoryModel,
		})
		secrets.Credentials = append(secrets.Credentials, enterpriseclient.Credential{
			ProviderID: credential.Provider,
			Category:   appdeploy.PluginCategoryModel,
			Payload:    payload,
		})
	}

	type toolCredential struct {
		ProviderID string         `json:"provider_id"`
		Values     map[string]any `json:"values"`
	}
	tools, err := decodeDebugCredentialList[toolCredential](credentials["tool_credentials"])
	if err != nil {
		return nil, enterpriseclient.RunSecrets{}, fmt.Errorf("tool_credentials: %w", err)
	}
	for _, credential := range tools {
		if strings.TrimSpace(credential.ProviderID) == "" || credential.Values == nil {
			return nil, enterpriseclient.RunSecrets{}, errors.New("tool_credentials: provider_id and values are required")
		}
		payload, err := json.Marshal(credential.Values)
		if err != nil {
			return nil, enterpriseclient.RunSecrets{}, fmt.Errorf("tool_credentials: encode values: %w", err)
		}
		slots = append(slots, enterpriseclient.CredentialSlot{
			ProviderID: credential.ProviderID,
			Category:   appdeploy.PluginCategoryTool,
		})
		secrets.Credentials = append(secrets.Credentials, enterpriseclient.Credential{
			ProviderID: credential.ProviderID,
			Category:   appdeploy.PluginCategoryTool,
			Payload:    payload,
		})
	}
	return slots, secrets, nil
}

func decodeDebugCredentialList[T any](value any) ([]T, error) {
	if value == nil {
		return []T{}, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var credentials []T
	if err := decoder.Decode(&credentials); err != nil {
		return nil, err
	}
	if credentials == nil {
		return nil, errors.New("must be an array")
	}
	return credentials, nil
}

func debugDSLAppName(rawYAML string) (string, error) {
	var doc struct {
		App struct {
			Name string `yaml:"name"`
		} `yaml:"app"`
	}
	if err := yaml.Unmarshal([]byte(rawYAML), &doc); err != nil {
		return "", fmt.Errorf("parse yaml: %w", err)
	}
	appName := strings.TrimSpace(doc.App.Name)
	if appName == "" {
		return "", fmt.Errorf("yaml app.name is required")
	}
	return appName, nil
}

func debugIDSegment(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	var b strings.Builder
	prevDash := false
	for _, r := range value {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		case r == '-', r == '_', r == '.', unicode.IsSpace(r):
			if prevDash {
				continue
			}
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func debugDeploymentID(raw, idSegment string) (string, error) {
	if raw == "" {
		return "debug-" + idSegment, nil
	}
	if raw != strings.TrimSpace(raw) {
		return "", newRunError(RunFailureInvalidRequest, "deployment_id must be a safe id segment", nil)
	}
	if !isDebugIDSegment(raw) {
		return "", newRunError(RunFailureInvalidRequest, "deployment_id must be a safe id segment", nil)
	}
	return raw, nil
}

func isDebugIDSegment(value string) bool {
	if value == "" || value == "." || strings.Contains(value, "..") {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

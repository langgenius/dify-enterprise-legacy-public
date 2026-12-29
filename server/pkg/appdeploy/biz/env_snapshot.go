package biz

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type EnvVarInput struct {
	Key         string
	Value       json.RawMessage
	ValueSource appdeploy.EnvVarValueSource
	templateID  string
}

type envSlot struct {
	TemplateID string
	Key        string
	ValueType  appdeploy.EnvVarValueType
}

type envValueKey struct {
	TemplateID string
	Key        string
}

func compareEnvValueKeys(a, b envValueKey) int {
	if c := cmp.Compare(a.TemplateID, b.TemplateID); c != 0 {
		return c
	}
	return cmp.Compare(a.Key, b.Key)
}

// Decrypt is confined to runtime materialization.
type Cipher interface {
	Encrypt(ctx context.Context, plaintext []byte) ([]byte, error)
	Decrypt(ctx context.Context, ciphertext []byte) ([]byte, error)
}

type envSnapshotBuilder struct {
	cipher Cipher
	now    func() time.Time
}

// Rows are sorted by key so a revision's snapshot has a stable order.
func (b envSnapshotBuilder) build(
	ctx context.Context,
	revisionID uuid.UUID,
	slots []envSlot,
	inputs []EnvVarInput,
	configured map[envValueKey]string,
	lastDeployed map[envValueKey]*RevisionEnvValue,
) ([]*RevisionEnvValue, error) {
	types := make(map[envValueKey]appdeploy.EnvVarValueType, len(slots))
	for _, s := range slots {
		key := envValueKey{TemplateID: s.TemplateID, Key: s.Key}
		if _, duplicate := types[key]; duplicate {
			return nil, fmt.Errorf("env var %q in workflow scope %q is declared more than once: %w", s.Key, s.TemplateID, ErrInvalidArgument)
		}
		types[key] = s.ValueType
	}

	byKey := make(map[envValueKey]EnvVarInput, len(inputs))
	for _, in := range inputs {
		key := envValueKey{TemplateID: in.templateID, Key: in.Key}
		if _, declared := types[key]; !declared {
			return nil, fmt.Errorf("env var %q is not declared by workflow scope %q: %w", in.Key, in.templateID, ErrInvalidArgument)
		}
		if _, dup := byKey[key]; dup {
			return nil, fmt.Errorf("env var %q in workflow scope %q is duplicated: %w", in.Key, in.templateID, ErrInvalidArgument)
		}
		byKey[key] = in
	}

	keys := make([]envValueKey, 0, len(slots))
	for _, s := range slots {
		key := envValueKey{TemplateID: s.TemplateID, Key: s.Key}
		if _, ok := byKey[key]; !ok {
			return nil, fmt.Errorf("env var %q in workflow scope %q: %w", s.Key, s.TemplateID, ErrSlotUnsatisfied)
		}
		keys = append(keys, key)
	}
	slices.SortFunc(keys, compareEnvValueKeys)

	now := b.now()
	rows := make([]*RevisionEnvValue, 0, len(keys))
	for _, key := range keys {
		row, err := b.resolve(ctx, revisionID, key, types[key], byKey[key], configured, lastDeployed, now)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (b envSnapshotBuilder) resolve(
	ctx context.Context,
	revisionID uuid.UUID,
	key envValueKey,
	valueType appdeploy.EnvVarValueType,
	in EnvVarInput,
	configured map[envValueKey]string,
	lastDeployed map[envValueKey]*RevisionEnvValue,
	now time.Time,
) (*RevisionEnvValue, error) {
	switch in.ValueSource {
	case appdeploy.EnvVarValueSourceCustom:
		value, err := customEnvValue(valueType, in.Value)
		if err != nil {
			return nil, fmt.Errorf("env var %q in workflow scope %q: %w", key.Key, key.TemplateID, err)
		}
		if valueType == appdeploy.EnvVarValueTypeSecret && isMaskedSecretInput(value, configured[key], lastDeployed[key]) {
			return nil, fmt.Errorf("env var %q in workflow scope %q custom secret is masked: %w", key.Key, key.TemplateID, ErrInvalidArgument)
		}
		return b.newRow(ctx, revisionID, key.TemplateID, key.Key, valueType, value, appdeploy.EnvVarValueSourceCustom, now)
	case appdeploy.EnvVarValueSourceConfigured:
		if in.Value != nil {
			return nil, fmt.Errorf("env var %q in workflow scope %q configured source must not carry a value: %w", key.Key, key.TemplateID, ErrInvalidArgument)
		}
		value, ok := configured[key]
		if !ok {
			return nil, fmt.Errorf("env var %q in workflow scope %q configured value: %w", key.Key, key.TemplateID, ErrSlotUnsatisfied)
		}
		value, err := canonicalEnvValue(valueType, value)
		if err != nil {
			return nil, fmt.Errorf("env var %q in workflow scope %q configured value: %w", key.Key, key.TemplateID, err)
		}
		return b.newRow(ctx, revisionID, key.TemplateID, key.Key, valueType, value, appdeploy.EnvVarValueSourceConfigured, now)
	case appdeploy.EnvVarValueSourceLastDeployed:
		if in.Value != nil {
			return nil, fmt.Errorf("env var %q in workflow scope %q last-deployed source must not carry a value: %w", key.Key, key.TemplateID, ErrInvalidArgument)
		}
		last, ok := lastDeployed[key]
		if !ok {
			return nil, fmt.Errorf("env var %q in workflow scope %q last-deployed value: %w", key.Key, key.TemplateID, ErrSlotUnsatisfied)
		}
		if last.ValueType != valueType {
			return nil, fmt.Errorf("env var %q in workflow scope %q type changed from %q to %q: %w", key.Key, key.TemplateID, last.ValueType, valueType, ErrInvalidArgument)
		}
		if _, err := canonicalEnvValue(valueType, last.PlaintextValue); err != nil {
			return nil, fmt.Errorf("env var %q in workflow scope %q last-deployed value: %w", key.Key, key.TemplateID, err)
		}
		return copiedEnvValue(revisionID, key, last, now), nil
	default:
		return nil, fmt.Errorf("env var %q in workflow scope %q has unsupported value source %q: %w", key.Key, key.TemplateID, in.ValueSource, ErrInvalidArgument)
	}
}

func (b envSnapshotBuilder) newRow(
	ctx context.Context,
	revisionID uuid.UUID,
	templateID, key string,
	valueType appdeploy.EnvVarValueType,
	value string,
	source appdeploy.EnvVarValueSource,
	now time.Time,
) (*RevisionEnvValue, error) {
	row := &RevisionEnvValue{
		ID:          uuid.New(),
		RevisionID:  revisionID,
		TemplateID:  templateID,
		Key:         key,
		ValueType:   valueType,
		ValueSource: source,
		CreatedAt:   now,
	}
	if valueType == appdeploy.EnvVarValueTypeSecret {
		ciphertext, err := b.cipher.Encrypt(ctx, []byte(value))
		if err != nil {
			return nil, err
		}
		row.EncryptedValue = ciphertext
		row.MaskedValue = displayEnvValue(valueType, value)
	} else {
		row.PlaintextValue = value
	}
	return row, nil
}

func customEnvValue(valueType appdeploy.EnvVarValueType, raw json.RawMessage) (string, error) {
	if raw == nil {
		return "", fmt.Errorf("custom value is required: %w", ErrInvalidArgument)
	}
	if valueType == appdeploy.EnvVarValueTypeLLM {
		return canonicalLLMValue(string(raw))
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", fmt.Errorf("invalid custom value: %w", ErrInvalidArgument)
	}
	switch valueType {
	case appdeploy.EnvVarValueTypeNumber:
		number, ok := value.(float64)
		if !ok {
			return "", fmt.Errorf("custom number must be a JSON number: %w", ErrInvalidArgument)
		}
		return strconv.FormatFloat(number, 'g', -1, 64), nil
	case appdeploy.EnvVarValueTypeString, appdeploy.EnvVarValueTypeSecret:
		text, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("custom %s must be a JSON string: %w", valueType, ErrInvalidArgument)
		}
		return text, nil
	default:
		return "", fmt.Errorf("unsupported env var value type %q: %w", valueType, ErrInvalidArgument)
	}
}

func canonicalEnvValue(valueType appdeploy.EnvVarValueType, value string) (string, error) {
	switch valueType {
	case appdeploy.EnvVarValueTypeNumber:
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return "", fmt.Errorf("invalid number value: %w", ErrInvalidArgument)
		}
		return strconv.FormatFloat(number, 'g', -1, 64), nil
	case appdeploy.EnvVarValueTypeLLM:
		return canonicalLLMValue(value)
	case appdeploy.EnvVarValueTypeString, appdeploy.EnvVarValueTypeSecret:
		return value, nil
	default:
		return "", fmt.Errorf("unsupported env var value type %q: %w", valueType, ErrInvalidArgument)
	}
}

func copiedEnvValue(revisionID uuid.UUID, key envValueKey, last *RevisionEnvValue, createdAt time.Time) *RevisionEnvValue {
	row := &RevisionEnvValue{
		ID:             uuid.New(),
		RevisionID:     revisionID,
		TemplateID:     key.TemplateID,
		Key:            key.Key,
		ValueType:      last.ValueType,
		ValueSource:    appdeploy.EnvVarValueSourceLastDeployed,
		PlaintextValue: last.PlaintextValue,
		MaskedValue:    last.MaskedValue,
		CreatedAt:      createdAt,
	}
	if len(last.EncryptedValue) > 0 {
		row.EncryptedValue = slices.Clone(last.EncryptedValue)
	}
	return row
}

type llmEnvValue struct {
	Provider         string         `json:"provider"`
	Name             string         `json:"name"`
	Mode             string         `json:"mode"`
	CompletionParams map[string]any `json:"completion_params"`
}

func canonicalLLMValue(value string) (string, error) {
	model, err := parseLLMValue(value)
	if err != nil {
		return "", err
	}
	canonical, err := json.Marshal(model)
	if err != nil {
		return "", fmt.Errorf("marshal llm value: %w", err)
	}
	return string(canonical), nil
}

func parseLLMValue(value string) (llmEnvValue, error) {
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.DisallowUnknownFields()
	var model llmEnvValue
	if err := decoder.Decode(&model); err != nil {
		return llmEnvValue{}, fmt.Errorf("invalid llm value: %w", ErrInvalidArgument)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return llmEnvValue{}, err
	}
	model.Provider = strings.TrimSpace(model.Provider)
	model.Name = strings.TrimSpace(model.Name)
	model.Mode = strings.TrimSpace(model.Mode)
	if model.Provider == "" || model.Name == "" {
		return llmEnvValue{}, fmt.Errorf("llm provider and name are required: %w", ErrInvalidArgument)
	}
	if model.Mode != "chat" && model.Mode != "completion" {
		return llmEnvValue{}, fmt.Errorf("llm mode %q is unsupported: %w", model.Mode, ErrInvalidArgument)
	}
	return model, nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("invalid llm value: %w", ErrInvalidArgument)
	}
	return nil
}

func isMaskedSecretInput(value, configured string, last *RevisionEnvValue) bool {
	if value == strings.Repeat("*", secretMaskWidth) {
		return true
	}
	if configured != "" && strings.Contains(value, "*") && value == displayEnvValue(appdeploy.EnvVarValueTypeSecret, configured) {
		return true
	}
	return last != nil && last.MaskedValue != "" && value == last.MaskedValue
}

func configuredEnvValues(build *WorkflowBuild) map[envValueKey]string {
	configured := make(map[envValueKey]string, len(build.ConfiguredValues)+len(build.TemplateEnvValues))
	for key, value := range build.ConfiguredValues {
		configured[envValueKey{Key: key}] = value
	}
	for _, value := range build.TemplateEnvValues {
		configured[envValueKey{TemplateID: value.TemplateID, Key: value.Key}] = value.Value
	}
	return configured
}

type priorEnvScope struct {
	AppID      uuid.UUID
	WorkflowID uuid.UUID
	Root       bool
}

type priorEnvValue struct {
	scope priorEnvScope
	row   *RevisionEnvValue
}

func matchLastEnvValues(
	ctx context.Context,
	artifacts ArtifactRepo,
	appID uuid.UUID,
	revision *DeploymentRevision,
	build *WorkflowBuild,
	rows []*RevisionEnvValue,
) (map[envValueKey]*RevisionEnvValue, error) {
	if revision.Target == nil || revision.Target.ArtifactID == uuid.Nil {
		return nil, fmt.Errorf("last deployed revision has no artifact: %w", ErrInvalidArgument)
	}
	artifact, err := artifacts.Get(ctx, revision.Target.ArtifactID)
	if err != nil {
		return nil, err
	}
	previousScopes := map[string]priorEnvScope{
		rootTemplateID: {AppID: appID, WorkflowID: revision.Target.SourceVersionID, Root: true},
	}
	for _, template := range artifact.WorkflowTemplates {
		scopeAppID, err := uuid.Parse(template.SourceAppID)
		if err != nil {
			return nil, fmt.Errorf("last deployed template %q has invalid source app id: %w", template.ID, ErrInvalidArgument)
		}
		workflowID, err := uuid.Parse(template.SourceWorkflowID)
		if err != nil {
			return nil, fmt.Errorf("last deployed template %q has invalid source workflow id: %w", template.ID, ErrInvalidArgument)
		}
		previousScopes[template.ID] = priorEnvScope{AppID: scopeAppID, WorkflowID: workflowID}
	}

	previousByKey := make(map[string][]priorEnvValue)
	seenRows := make(map[envValueKey]struct{}, len(rows))
	for _, row := range rows {
		key := envValueKey{TemplateID: row.TemplateID, Key: row.Key}
		if _, duplicate := seenRows[key]; duplicate {
			return nil, fmt.Errorf("last deployed env var %q in workflow scope %q is duplicated: %w", row.Key, row.TemplateID, ErrInvalidArgument)
		}
		seenRows[key] = struct{}{}
		scope, ok := previousScopes[row.TemplateID]
		if !ok {
			return nil, fmt.Errorf("last deployed env var %q references unknown workflow scope %q: %w", row.Key, row.TemplateID, ErrInvalidArgument)
		}
		previousByKey[row.Key] = append(previousByKey[row.Key], priorEnvValue{scope: scope, row: row})
	}

	currentAppCounts := make(map[uuid.UUID]int)
	for _, scope := range build.WorkflowScopes {
		if !scope.Root {
			currentAppCounts[scope.AppID]++
		}
	}
	matched := make(map[envValueKey]*RevisionEnvValue)
	for _, declaration := range build.Artifact.EnvVars {
		current, ok := build.WorkflowScopes[declaration.TemplateID]
		if !ok {
			return nil, fmt.Errorf("current env var %q references unknown workflow scope %q: %w", declaration.Key, declaration.TemplateID, ErrInvalidArgument)
		}
		candidates := previousByKey[declaration.Key]
		var exact []*RevisionEnvValue
		for _, candidate := range candidates {
			if current.Root && candidate.scope.Root || !current.Root && !candidate.scope.Root && candidate.scope.WorkflowID == current.WorkflowID {
				exact = append(exact, candidate.row)
			}
		}
		if len(exact) > 1 {
			return nil, fmt.Errorf("last deployed env var %q has ambiguous exact workflow matches: %w", declaration.Key, ErrInvalidArgument)
		}
		key := envValueKey{TemplateID: declaration.TemplateID, Key: declaration.Key}
		if len(exact) == 1 {
			matched[key] = exact[0]
			continue
		}
		if current.Root {
			continue
		}
		var sameApp []*RevisionEnvValue
		for _, candidate := range candidates {
			if !candidate.scope.Root && candidate.scope.AppID == current.AppID {
				sameApp = append(sameApp, candidate.row)
			}
		}
		if len(sameApp) == 0 {
			continue
		}
		if currentAppCounts[current.AppID] != 1 || len(sameApp) != 1 {
			return nil, fmt.Errorf("last deployed env var %q for workflow app %s is ambiguous: %w", declaration.Key, current.AppID, ErrInvalidArgument)
		}
		matched[key] = sameApp[0]
	}
	return matched, nil
}

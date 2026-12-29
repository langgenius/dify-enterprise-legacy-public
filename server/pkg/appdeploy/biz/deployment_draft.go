package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type DeploymentDraftBuilderParams struct {
	RuntimeRequirements *RuntimeRequirementsBuilder
	Credentials         CredentialCatalogRepo
	Revisions           DeploymentRevisionRepo
	Artifacts           ArtifactRepo
	Cipher              Cipher
}

type DeploymentDraftBuilder struct {
	requirements *RuntimeRequirementsBuilder
	credentials  CredentialCatalogRepo
	revisions    DeploymentRevisionRepo
	artifacts    ArtifactRepo
	env          envSnapshotBuilder
	now          func() time.Time
}

func NewDeploymentDraftBuilder(params DeploymentDraftBuilderParams) *DeploymentDraftBuilder {
	now := timeNow
	return &DeploymentDraftBuilder{
		requirements: params.RuntimeRequirements,
		credentials:  params.Credentials,
		revisions:    params.Revisions,
		artifacts:    params.Artifacts,
		env:          envSnapshotBuilder{cipher: params.Cipher, now: now},
		now:          now,
	}
}

type DeploymentDraftInput struct {
	TenantID     uuid.UUID
	AppID        uuid.UUID
	DeploymentID uuid.UUID
	OperationID  uuid.UUID
	Build        *WorkflowBuild
	EnvVarGroups []WorkflowEnvVarInputGroup
	Credentials  []CredentialSelection
}

// Build reads the last deployed env, plugin declarations and credential
// metadata, and encrypts; it writes nothing and never mutates in.Build.
func (b *DeploymentDraftBuilder) Build(ctx context.Context, in DeploymentDraftInput) (DeploymentDraft, error) {
	revisionID := uuid.New()
	inputs, err := scopedEnvVarInputs(in.EnvVarGroups, in.Build.WorkflowScopes)
	if err != nil {
		return DeploymentDraft{}, err
	}
	var lastDeployed map[envValueKey]*RevisionEnvValue
	if inputsUseLastDeployed(inputs) {
		lastDeployed, err = b.loadLastDeployedEnv(ctx, in.AppID, in.DeploymentID, in.Build)
		if err != nil {
			return DeploymentDraft{}, err
		}
	}
	envValues, err := b.env.build(
		ctx,
		revisionID,
		envSlotsFromRequired(in.Build.Artifact.EnvVars),
		inputs,
		configuredEnvValues(in.Build),
		lastDeployed,
	)
	if err != nil {
		return DeploymentDraft{}, err
	}
	selections, err := llmSelections(envValues)
	if err != nil {
		return DeploymentDraft{}, err
	}
	bindings, err := b.resolveModelBindings(ctx, in.TenantID, in.Build, selections)
	if err != nil {
		return DeploymentDraft{}, err
	}
	for _, value := range envValues {
		if id, ok := bindings.plugins[envValueKey{TemplateID: value.TemplateID, Key: value.Key}]; ok {
			value.PluginUniqueIdentifier = id
		}
	}
	artifact := *in.Build.Artifact
	artifact.CredentialSlots = bindings.slots
	artifact.Digest = artifact.ComputeDigest()
	credentialRefs, err := b.resolveCredentialRefs(ctx, in.TenantID, revisionID, bindings.slots, in.Credentials)
	if err != nil {
		return DeploymentDraft{}, err
	}
	return DeploymentDraft{
		Artifact: &artifact,
		Revision: DeploymentRevision{
			ID:           revisionID,
			DeploymentID: in.DeploymentID,
			OperationID:  in.OperationID,
			Status:       appdeploy.RevisionStatusPreparing,
			Target: &DeploymentTarget{
				SourceVersionID:    in.Build.SourceVersionID,
				Kind:               artifact.Kind,
				MemoryMessageLimit: new(in.Build.MemoryMessageLimit),
				FilePolicy:         new(in.Build.FilePolicy),
			},
			CreatedAt: b.now(),
		},
		EnvValues:      envValues,
		CredentialRefs: credentialRefs,
	}, nil
}

func (b *DeploymentDraftBuilder) resolveCredentialRefs(ctx context.Context, tenantID, revisionID uuid.UUID, slots []appdeploy.CredentialSlot, selections []CredentialSelection) ([]*RevisionCredential, error) {
	declared := make(map[string]appdeploy.CredentialSlot, len(slots))
	for _, slot := range slots {
		declared[credentialSlotKey(slot.ProviderID, slot.Category)] = slot
	}
	chosen := make(map[string]CredentialSelection, len(selections))
	for _, sel := range selections {
		key := credentialSlotKey(sel.ProviderID, sel.Category)
		if _, ok := declared[key]; !ok {
			return nil, fmt.Errorf("credential slot %s/%s is not declared by the app dsl: %w", sel.ProviderID, sel.Category, ErrInvalidArgument)
		}
		if _, dup := chosen[key]; dup {
			return nil, fmt.Errorf("credential slot %s/%s is duplicated: %w", sel.ProviderID, sel.Category, ErrInvalidArgument)
		}
		chosen[key] = sel
	}

	now := b.now()
	refs := make([]*RevisionCredential, 0, len(slots))
	for _, slot := range slots {
		key := credentialSlotKey(slot.ProviderID, slot.Category)
		sel, ok := chosen[key]
		if !ok {
			return nil, fmt.Errorf("credential slot %s: %w", slot.ProviderID, ErrSlotUnsatisfied)
		}
		credentials, err := loadSlotCredentials(ctx, b.credentials, tenantID, slot)
		if err != nil {
			return nil, err
		}
		if err := credentials.check(sel.CredentialID); err != nil {
			return nil, fmt.Errorf("credential %s for slot %s/%s: %w", sel.CredentialID, slot.ProviderID, slot.Category, err)
		}
		refs = append(refs, &RevisionCredential{
			ID:           uuid.New(),
			RevisionID:   revisionID,
			SlotKey:      key,
			ProviderID:   slot.ProviderID,
			Category:     slot.Category,
			CredentialID: sel.CredentialID,
			CreatedAt:    now,
		})
	}
	return refs, nil
}

func (b *DeploymentDraftBuilder) loadLastDeployedEnv(ctx context.Context, appID, deploymentID uuid.UUID, build *WorkflowBuild) (map[envValueKey]*RevisionEnvValue, error) {
	src, err := b.revisions.LastSucceededSource(ctx, deploymentID)
	if err != nil {
		if errors.Is(err, ErrRevisionNotFound) {
			return map[envValueKey]*RevisionEnvValue{}, nil
		}
		return nil, err
	}
	rows, err := b.revisions.ListEnvValues(ctx, src.ID)
	if err != nil {
		return nil, err
	}
	return matchLastEnvValues(ctx, b.artifacts, appID, src, build, rows)
}

func envSlotsFromRequired(envVars []appdeploy.EnvVarDeclaration) []envSlot {
	out := make([]envSlot, 0, len(envVars))
	for _, e := range envVars {
		out = append(out, envSlot{TemplateID: e.TemplateID, Key: e.Key, ValueType: e.ValueType})
	}
	return out
}

func scopedEnvVarInputs(groups []WorkflowEnvVarInputGroup, scopes map[string]WorkflowScope) ([]EnvVarInput, error) {
	byWorkflow := make(map[uuid.UUID]string, len(scopes))
	for templateID, scope := range scopes {
		if _, duplicate := byWorkflow[scope.WorkflowID]; duplicate {
			return nil, fmt.Errorf("workflow %s resolves to multiple template scopes: %w", scope.WorkflowID, ErrInvalidArgument)
		}
		byWorkflow[scope.WorkflowID] = templateID
	}
	seenGroups := make(map[uuid.UUID]struct{}, len(groups))
	inputs := make([]EnvVarInput, 0)
	for _, group := range groups {
		templateID, ok := byWorkflow[group.WorkflowID]
		if !ok {
			return nil, fmt.Errorf("workflow %s is not in the current workflow closure: %w", group.WorkflowID, ErrInvalidArgument)
		}
		if _, duplicate := seenGroups[group.WorkflowID]; duplicate {
			return nil, fmt.Errorf("workflow %s environment variable group is duplicated: %w", group.WorkflowID, ErrInvalidArgument)
		}
		seenGroups[group.WorkflowID] = struct{}{}
		for _, input := range group.EnvVars {
			input.templateID = templateID
			inputs = append(inputs, input)
		}
	}
	return inputs, nil
}

func inputsUseLastDeployed(inputs []EnvVarInput) bool {
	for _, in := range inputs {
		if in.ValueSource == appdeploy.EnvVarValueSourceLastDeployed {
			return true
		}
	}
	return false
}

type modelBindings struct {
	slots []appdeploy.CredentialSlot
	// plugins holds only the llm values an llm node selects through an env selector.
	plugins map[envValueKey]string
}

func llmSelections(values []*RevisionEnvValue) (map[envValueKey]llmEnvValue, error) {
	selections := make(map[envValueKey]llmEnvValue, len(values))
	for _, value := range values {
		if value.ValueType != appdeploy.EnvVarValueTypeLLM {
			continue
		}
		var selected llmEnvValue
		if err := json.Unmarshal([]byte(value.PlaintextValue), &selected); err != nil {
			return nil, fmt.Errorf("llm environment variable %q is invalid: %w", value.Key, ErrInvalidArgument)
		}
		selections[envValueKey{TemplateID: value.TemplateID, Key: value.Key}] = selected
	}
	return selections, nil
}

func (b *DeploymentDraftBuilder) resolveModelBindings(
	ctx context.Context,
	tenantID uuid.UUID,
	build *WorkflowBuild,
	selections map[envValueKey]llmEnvValue,
) (modelBindings, error) {
	artifact := build.Artifact
	staticModelSlots := make(map[appdeploy.CredentialSlot]struct{})
	slots := make([]appdeploy.CredentialSlot, 0, len(artifact.CredentialSlots))
	seen := make(map[appdeploy.CredentialSlot]struct{}, len(artifact.CredentialSlots))
	appendOnce := func(slot appdeploy.CredentialSlot) {
		if _, ok := seen[slot]; ok {
			return
		}
		seen[slot] = struct{}{}
		slots = append(slots, slot)
	}
	for _, slot := range artifact.CredentialSlots {
		if slot.Category == appdeploy.PluginCategoryModel {
			staticModelSlots[slot] = struct{}{}
			continue
		}
		appendOnce(slot)
	}
	dynamicModels := make(map[envValueKey]struct{})
	var dynamic []envValueKey
	for _, templateID := range artifactTemplateOrder(artifact) {
		for _, modelRef := range build.ModelRefs[templateID] {
			if modelRef.NodeType == "llm" && len(modelRef.ModelSelector) > 0 && modelRef.ModelSelector[0] == "env" {
				if len(modelRef.ModelSelector) != 2 || strings.TrimSpace(modelRef.ModelSelector[1]) == "" {
					return modelBindings{}, fmt.Errorf("llm node %q has invalid environment model selector: %w", modelRef.NodeID, ErrInvalidArgument)
				}
				key := envValueKey{TemplateID: templateID, Key: strings.TrimSpace(modelRef.ModelSelector[1])}
				selection, ok := selections[key]
				if !ok {
					return modelBindings{}, fmt.Errorf("llm node %q references undeclared llm environment variable %q: %w", modelRef.NodeID, key.Key, ErrInvalidArgument)
				}
				if selection.Mode != modelRef.Mode {
					return modelBindings{}, fmt.Errorf("llm node %q mode %q does not match environment model mode %q: %w", modelRef.NodeID, modelRef.Mode, selection.Mode, ErrInvalidArgument)
				}
				if _, used := dynamicModels[key]; !used {
					dynamicModels[key] = struct{}{}
					dynamic = append(dynamic, key)
				}
				continue
			}
			provider, err := dsl.ParseProviderIdentity(modelRef.ProviderID)
			if err != nil {
				return modelBindings{}, err
			}
			slot := appdeploy.CredentialSlot{ProviderID: provider.FullID, Category: appdeploy.PluginCategoryModel}
			if _, required := staticModelSlots[slot]; !required {
				continue
			}
			appendOnce(slot)
		}
	}
	slices.SortFunc(dynamic, compareEnvValueKeys)
	plugins := make(map[envValueKey]string, len(dynamic))
	for _, key := range dynamic {
		selection := selections[key]
		decision, err := b.requirements.buildModelRequirement(ctx, tenantID, dsl.ModelRef{
			ProviderID: selection.Provider,
			ModelName:  selection.Name,
			ModelType:  "llm",
		})
		if err != nil {
			return modelBindings{}, err
		}
		if strings.TrimSpace(decision.PluginUniqueIdentifier) == "" {
			return modelBindings{}, fmt.Errorf("model provider %q declaration has no plugin unique identifier: %w", selection.Provider, ErrModelDeclarationNotFound)
		}
		plugins[key] = decision.PluginUniqueIdentifier
		if decision.Required {
			appendOnce(appdeploy.CredentialSlot{ProviderID: decision.ProviderID, Category: decision.Category})
		}
	}
	return modelBindings{slots: slots, plugins: plugins}, nil
}

func artifactTemplateOrder(artifact *appdeploy.Artifact) []string {
	order := make([]string, 0, len(artifact.WorkflowTemplates)+1)
	order = append(order, rootTemplateID)
	for _, template := range artifact.WorkflowTemplates {
		order = append(order, template.ID)
	}
	return order
}

package biz

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type PrecheckQuery struct {
	TenantID        uuid.UUID
	AppID           uuid.UUID
	SourceVersionID uuid.UUID
}

type OptionsQuery struct {
	TenantID        uuid.UUID
	AppID           uuid.UUID
	SourceVersionID uuid.UUID
	EnvironmentID   uuid.UUID
}

// EnvVarSlot is one env-var input the deploy form must collect.
type EnvVarSlot struct {
	Key                  string
	ValueType            appdeploy.EnvVarValueType
	Description          string
	HasConfiguredValue   bool
	HasLastDeployedValue bool
	// ConfiguredValue is the value the app declares for the slot, as the deploy
	// form may show it. Secrets are obfuscated; other values remain literal. It
	// is meaningful only when HasConfiguredValue is set.
	ConfiguredValue string
	// LastDeployedValue is the same rendering of the value the last successful
	// deployment sealed. A secret is only ciphertext by then, so it gets the
	// fixed mask instead of the partial one. Meaningful only when
	// HasLastDeployedValue is set.
	LastDeployedValue string
}

type EnvironmentVariableGroup struct {
	Owner      WorkflowScope
	Paths      []WorkflowPath
	Slots      []EnvVarSlot
	templateID string
}

// CredentialSlot is one credential the deploy form must bind, with the tenant's
// pickable candidates and the previous deployment's choice as a hint.
type CredentialSlot struct {
	ProviderID               string
	Category                 appdeploy.PluginCategory
	Candidates               []CredentialCandidate
	LastDeployedCredentialID *uuid.UUID
	Icon                     string
	IconDark                 string
	WorkflowAsToolDependency *WorkflowAsToolDependency
}

type WorkflowAsToolDependency struct {
	Paths []WorkflowPath
}

// CredentialCandidate is one credential a tenant may pick for a slot.
type CredentialCandidate struct {
	ID             uuid.UUID
	ProviderID     string
	Category       appdeploy.PluginCategory
	DisplayName    string
	FromEnterprise bool
}

type DeploymentOptions struct {
	EnvironmentVariableGroups []EnvironmentVariableGroup
	CredentialSlots           []CredentialSlot
}

type DeploymentOptionsUsecase struct {
	deployments DeploymentRepo
	revisions   DeploymentRevisionRepo
	artifacts   ArtifactRepo
	builder     *WorkflowBuilder
	credentials CredentialCatalogRepo
}

func NewDeploymentOptionsUsecase(
	deployments DeploymentRepo,
	revisions DeploymentRevisionRepo,
	artifacts ArtifactRepo,
	builder *WorkflowBuilder,
	credentials CredentialCatalogRepo,
) *DeploymentOptionsUsecase {
	return &DeploymentOptionsUsecase{
		deployments: deployments,
		revisions:   revisions,
		artifacts:   artifacts,
		builder:     builder,
		credentials: credentials,
	}
}

func (uc *DeploymentOptionsUsecase) Precheck(ctx context.Context, cmd PrecheckQuery) error {
	_, err := uc.builder.Build(ctx, cmd.TenantID, cmd.AppID, cmd.SourceVersionID)
	return err
}

func (uc *DeploymentOptionsUsecase) Options(ctx context.Context, cmd OptionsQuery) (*DeploymentOptions, error) {
	build, err := uc.builder.Build(ctx, cmd.TenantID, cmd.AppID, cmd.SourceVersionID)
	if err != nil {
		return nil, err
	}
	artifact := build.Artifact

	envGroups, err := uc.environmentVariableGroups(build)
	if err != nil {
		return nil, err
	}
	credentialSlots, err := uc.credentialSlots(
		ctx,
		cmd.TenantID,
		artifact.CredentialSlots,
		build.CredentialIcons,
		build.CredentialUsages,
		build.WorkflowPaths,
	)
	if err != nil {
		return nil, err
	}
	if err := uc.fillLastDeployedValues(ctx, cmd, build, envGroups, credentialSlots); err != nil {
		return nil, err
	}

	return &DeploymentOptions{
		EnvironmentVariableGroups: envGroups,
		CredentialSlots:           credentialSlots,
	}, nil
}

func (uc *DeploymentOptionsUsecase) environmentVariableGroups(build *WorkflowBuild) ([]EnvironmentVariableGroup, error) {
	configured := configuredEnvValues(build)
	byTemplate := make(map[string][]EnvVarSlot, len(build.WorkflowScopes))
	order := make([]string, 0, len(build.WorkflowScopes))
	seen := make(map[string]struct{}, len(build.WorkflowScopes))
	for _, ref := range build.Artifact.EnvVars {
		if _, ok := build.WorkflowScopes[ref.TemplateID]; !ok {
			return nil, fmt.Errorf("workflow scope %q for env var %q is missing: %w", ref.TemplateID, ref.Key, ErrInvalidArgument)
		}
		if _, ok := seen[ref.TemplateID]; !ok {
			seen[ref.TemplateID] = struct{}{}
			order = append(order, ref.TemplateID)
		}
		slot := EnvVarSlot{Key: ref.Key, ValueType: ref.ValueType, Description: ref.Description}
		if value, ok := configured[envValueKey{TemplateID: ref.TemplateID, Key: ref.Key}]; ok {
			slot.HasConfiguredValue = true
			slot.ConfiguredValue = displayEnvValue(ref.ValueType, value)
		}
		byTemplate[ref.TemplateID] = append(byTemplate[ref.TemplateID], slot)
	}
	groups := make([]EnvironmentVariableGroup, 0, len(order))
	for _, templateID := range order {
		owner := build.WorkflowScopes[templateID]
		group := EnvironmentVariableGroup{Owner: owner, Slots: byTemplate[templateID], templateID: templateID}
		if !owner.Root {
			group.Paths = build.WorkflowPaths[templateID]
		}
		groups = append(groups, group)
	}
	return groups, nil
}

// secretMaskWidth is the width Dify's console masks an unrevealed secret to
// (encrypter.full_mask_token).
const secretMaskWidth = 20

// displayEnvValue mirrors Dify's console obfuscation (encrypter.obfuscated_token)
// so a secret reads the same in the deploy form as in the workflow editor.
func displayEnvValue(valueType appdeploy.EnvVarValueType, value string) string {
	if valueType != appdeploy.EnvVarValueTypeSecret {
		return value
	}
	if value == "" {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= 8 {
		return strings.Repeat("*", secretMaskWidth)
	}
	return string(runes[:6]) + strings.Repeat("*", 12) + string(runes[len(runes)-2:])
}

// displayStoredEnvValue renders a value a revision already sealed, using the
// mask stored alongside a secret rather than decrypting it. Rows sealed before
// that mask existed fall back to a full-width one.
func displayStoredEnvValue(row *RevisionEnvValue) string {
	if !row.IsSecret() {
		return row.PlaintextValue
	}
	if row.MaskedValue == "" {
		return strings.Repeat("*", secretMaskWidth)
	}
	return row.MaskedValue
}

func (uc *DeploymentOptionsUsecase) credentialSlots(
	ctx context.Context,
	tenantID uuid.UUID,
	requiredCredentials []appdeploy.CredentialSlot,
	icons map[appdeploy.CredentialSlot]CredentialSlotIcons,
	usages map[appdeploy.CredentialSlot][]string,
	workflowPaths map[string][]WorkflowPath,
) ([]CredentialSlot, error) {
	out := make([]CredentialSlot, 0, len(requiredCredentials))
	for _, slot := range requiredCredentials {
		credentials, err := loadSlotCredentials(ctx, uc.credentials, tenantID, slot)
		if err != nil {
			return nil, err
		}
		visible := credentials.candidates()
		candidates := make([]CredentialCandidate, 0, len(visible))
		for _, v := range visible {
			candidates = append(candidates, CredentialCandidate(v))
		}
		slotIcons := icons[slot]
		option := CredentialSlot{
			ProviderID: slot.ProviderID,
			Category:   slot.Category,
			Candidates: candidates,
			Icon:       slotIcons.Icon,
			IconDark:   slotIcons.IconDark,
		}
		dependency, err := workflowAsToolDependency(usages[slot], workflowPaths)
		if err != nil {
			return nil, fmt.Errorf("credential slot %q dependency: %w", slot.ProviderID, err)
		}
		option.WorkflowAsToolDependency = dependency
		out = append(out, option)
	}
	return out, nil
}

func workflowAsToolDependency(usages []string, workflowPaths map[string][]WorkflowPath) (*WorkflowAsToolDependency, error) {
	if len(usages) == 0 {
		return nil, fmt.Errorf("credential usage is missing: %w", ErrInvalidArgument)
	}
	for _, templateID := range usages {
		if templateID == rootTemplateID {
			return nil, nil
		}
	}
	dependency := &WorkflowAsToolDependency{}
	for _, templateID := range usages {
		paths, ok := workflowPaths[templateID]
		if !ok || len(paths) == 0 {
			return nil, fmt.Errorf("workflow paths for template %q are missing: %w", templateID, ErrInvalidArgument)
		}
		for _, path := range paths {
			if !containsWorkflowPath(dependency.Paths, path) {
				dependency.Paths = append(dependency.Paths, path)
			}
		}
	}
	return dependency, nil
}

func containsWorkflowPath(paths []WorkflowPath, candidate WorkflowPath) bool {
	for _, path := range paths {
		if sameWorkflowIdentityPath(path, candidate) {
			return true
		}
	}
	return false
}

func (uc *DeploymentOptionsUsecase) fillLastDeployedValues(ctx context.Context, cmd OptionsQuery, build *WorkflowBuild, envGroups []EnvironmentVariableGroup, credentialSlots []CredentialSlot) error {
	if cmd.EnvironmentID == uuid.Nil {
		return nil
	}
	deployment, err := uc.deployments.GetByRef(ctx, DeploymentRef{TenantID: cmd.TenantID, AppID: cmd.AppID, EnvironmentID: cmd.EnvironmentID})
	if err != nil {
		if errors.Is(err, ErrDeploymentNotFound) {
			return nil
		}
		return err
	}
	last, err := uc.revisions.LastSucceededSource(ctx, deployment.ID)
	if err != nil {
		if errors.Is(err, ErrRevisionNotFound) {
			return nil
		}
		return err
	}

	rows, err := uc.revisions.ListEnvValues(ctx, last.ID)
	if err != nil {
		return err
	}
	byKey, err := matchLastEnvValues(ctx, uc.artifacts, cmd.AppID, last, build, rows)
	if err != nil {
		return err
	}
	for i := range envGroups {
		templateID := envGroups[i].templateID
		for j := range envGroups[i].Slots {
			row, ok := byKey[envValueKey{TemplateID: templateID, Key: envGroups[i].Slots[j].Key}]
			if !ok {
				continue
			}
			envGroups[i].Slots[j].HasLastDeployedValue = true
			envGroups[i].Slots[j].LastDeployedValue = displayStoredEnvValue(row)
		}
	}

	refs, err := uc.revisions.ListCredentialRefs(ctx, last.ID)
	if err != nil {
		return err
	}
	bySlot := make(map[string]uuid.UUID, len(refs))
	for _, ref := range refs {
		bySlot[ref.SlotKey] = ref.CredentialID
	}
	for i := range credentialSlots {
		key := credentialSlotKey(credentialSlots[i].ProviderID, credentialSlots[i].Category)
		id, ok := bySlot[key]
		if !ok {
			continue
		}
		for _, candidate := range credentialSlots[i].Candidates {
			if candidate.ID == id {
				credentialSlots[i].LastDeployedCredentialID = &id
				break
			}
		}
	}
	return nil
}

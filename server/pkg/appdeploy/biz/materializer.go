package biz

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

// RuntimeCredentialMaterializer loads plaintext credential values for a runner.
type RuntimeCredentialMaterializer interface {
	Materialize(ctx context.Context, tenantID uuid.UUID, requests []CredentialMaterializationQuery) ([]MaterializedCredential, error)
}

type RuntimeEnvValue struct {
	// TemplateID scopes the value to the workflow tool template it was frozen
	// from, and is empty for the deployed workflow itself.
	TemplateID             string
	Key                    string
	Value                  string
	Type                   appdeploy.EnvVarValueType
	PluginUniqueIdentifier string
}

// TemplateSecretEnvName names one secret a workflow tool template declares. It
// stays apart from the root's plain names because a name only identifies a
// secret within the workflow that declared it.
type TemplateSecretEnvName struct {
	TemplateID string
	Key        string
}

type TemplateSecretEnv struct {
	TemplateID string
	Key        string
	Value      string
}

// RuntimeEnv is a revision's environment as a runner receives it: the values it
// may hold in the clear, and the names of the secrets it fetches separately.
type RuntimeEnv struct {
	Values              []RuntimeEnvValue
	SecretNames         []string
	TemplateSecretNames []TemplateSecretEnvName
}

type RunCredential struct {
	ProviderID string
	Category   appdeploy.PluginCategory
	Plaintext  []byte
}

type RunSecrets struct {
	SecretEnv         map[string]string
	TemplateSecretEnv []TemplateSecretEnv
	Credentials       []RunCredential
}

type RuntimeMaterializer struct {
	revisions              DeploymentRevisionRepo
	artifacts              ArtifactRepo
	credentialMaterializer RuntimeCredentialMaterializer
	cipher                 Cipher
}

func NewRuntimeMaterializer(
	revisions DeploymentRevisionRepo,
	artifacts ArtifactRepo,
	credentialMaterializer RuntimeCredentialMaterializer,
	cipher Cipher,
) *RuntimeMaterializer {
	return &RuntimeMaterializer{
		revisions:              revisions,
		artifacts:              artifacts,
		credentialMaterializer: credentialMaterializer,
		cipher:                 cipher,
	}
}

func (m *RuntimeMaterializer) Materialize(ctx context.Context, revision *DeploymentRevision) (appdeploy.Artifact, RuntimeEnv, error) {
	artifact, err := m.artifacts.Get(ctx, revision.Target.ArtifactID)
	if err != nil {
		return appdeploy.Artifact{}, RuntimeEnv{}, err
	}
	env, err := m.materializeRuntimeEnv(ctx, revision.ID)
	if err != nil {
		return appdeploy.Artifact{}, RuntimeEnv{}, err
	}
	return *artifact, env, nil
}

func (m *RuntimeMaterializer) materializeRuntimeEnv(ctx context.Context, revisionID uuid.UUID) (RuntimeEnv, error) {
	rows, err := m.revisions.ListEnvValues(ctx, revisionID)
	if err != nil {
		return RuntimeEnv{}, err
	}
	env := RuntimeEnv{
		Values:              make([]RuntimeEnvValue, 0, len(rows)),
		SecretNames:         make([]string, 0),
		TemplateSecretNames: make([]TemplateSecretEnvName, 0),
	}
	for _, row := range rows {
		switch {
		case !row.IsSecret():
			env.Values = append(env.Values, RuntimeEnvValue{
				TemplateID:             row.TemplateID,
				Key:                    row.Key,
				Value:                  row.PlaintextValue,
				Type:                   row.ValueType,
				PluginUniqueIdentifier: row.PluginUniqueIdentifier,
			})
		case row.TemplateID == rootTemplateID:
			env.SecretNames = append(env.SecretNames, row.Key)
		default:
			env.TemplateSecretNames = append(env.TemplateSecretNames, TemplateSecretEnvName{
				TemplateID: row.TemplateID,
				Key:        row.Key,
			})
		}
	}
	return env, nil
}

func (m *RuntimeMaterializer) MaterializeSecrets(ctx context.Context, tenantID, revisionID, artifactID uuid.UUID) (*RunSecrets, error) {
	artifact, err := m.artifacts.Get(ctx, artifactID)
	if err != nil {
		return nil, err
	}
	secretEnv, templateSecretEnv, err := m.materializeSecretEnv(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	credentials, err := m.materializeRunCredentials(ctx, tenantID, revisionID, artifact.CredentialSlots)
	if err != nil {
		return nil, err
	}
	return &RunSecrets{
		SecretEnv:         secretEnv,
		TemplateSecretEnv: templateSecretEnv,
		Credentials:       credentials,
	}, nil
}

func (m *RuntimeMaterializer) materializeSecretEnv(
	ctx context.Context,
	revisionID uuid.UUID,
) (map[string]string, []TemplateSecretEnv, error) {
	rows, err := m.revisions.ListEnvValues(ctx, revisionID)
	if err != nil {
		return nil, nil, err
	}
	root := make(map[string]string)
	var templates []TemplateSecretEnv
	for _, row := range rows {
		if !row.IsSecret() {
			continue
		}
		plaintext, err := m.cipher.Decrypt(ctx, row.EncryptedValue)
		if err != nil {
			return nil, nil, err
		}
		if row.TemplateID == rootTemplateID {
			root[row.Key] = string(plaintext)
			continue
		}
		templates = append(templates, TemplateSecretEnv{
			TemplateID: row.TemplateID,
			Key:        row.Key,
			Value:      string(plaintext),
		})
	}
	return root, templates, nil
}

func (m *RuntimeMaterializer) materializeRunCredentials(
	ctx context.Context,
	tenantID, revisionID uuid.UUID,
	slots []appdeploy.CredentialSlot,
) ([]RunCredential, error) {
	refs, err := m.revisions.ListCredentialRefs(ctx, revisionID)
	if err != nil {
		return nil, err
	}
	if len(refs) != len(slots) {
		return nil, ErrRuntimeMaterializationInvalid
	}
	remainingSlots := make(map[appdeploy.CredentialSlot]int, len(slots))
	for _, slot := range slots {
		if remainingSlots[slot] != 0 {
			return nil, ErrRuntimeMaterializationInvalid
		}
		remainingSlots[slot]++
	}
	refIDs := make(map[uuid.UUID]struct{}, len(refs))
	for _, ref := range refs {
		slot := appdeploy.CredentialSlot{ProviderID: ref.ProviderID, Category: ref.Category}
		if remainingSlots[slot] == 0 {
			return nil, ErrRuntimeMaterializationInvalid
		}
		if _, exists := refIDs[ref.CredentialID]; exists {
			return nil, ErrRuntimeMaterializationInvalid
		}
		refIDs[ref.CredentialID] = struct{}{}
		remainingSlots[slot]--
	}
	if len(refs) == 0 {
		return nil, nil
	}
	reqs := make([]CredentialMaterializationQuery, 0, len(refs))
	for _, ref := range refs {
		reqs = append(reqs, CredentialMaterializationQuery{CredentialID: ref.CredentialID, ProviderID: ref.ProviderID, Category: ref.Category})
	}
	resolved, err := m.credentialMaterializer.Materialize(ctx, tenantID, reqs)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]MaterializedCredential, len(resolved))
	for _, rc := range resolved {
		if _, exists := byID[rc.CredentialID]; exists {
			return nil, ErrRuntimeMaterializationInvalid
		}
		byID[rc.CredentialID] = rc
	}
	out := make([]RunCredential, 0, len(refs))
	for _, ref := range refs {
		rc, ok := byID[ref.CredentialID]
		if !ok {
			return nil, ErrCredentialGone
		}
		if !CredentialMatchesSlot(rc.ProviderID, rc.Category, appdeploy.CredentialSlot{ProviderID: ref.ProviderID, Category: ref.Category}) {
			return nil, ErrRuntimeMaterializationInvalid
		}
		out = append(out, RunCredential{
			ProviderID: ref.ProviderID,
			Category:   ref.Category,
			Plaintext:  rc.Plaintext,
		})
	}
	for id := range byID {
		if _, ok := refIDs[id]; !ok {
			return nil, fmt.Errorf("unexpected resolved credential %s: %w", id, ErrRuntimeMaterializationInvalid)
		}
	}
	return out, nil
}

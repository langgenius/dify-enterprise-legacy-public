package data

import (
	"context"
	"fmt"
	"strings"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeploymentartifact "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentartifact"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

var _ biz.ArtifactRepo = (*artifactRepo)(nil)
var _ basedata.AttachableTransactionalRepository[biz.ArtifactTxRepo] = (*artifactRepo)(nil)

type artifactRepo struct {
	client      *enterprise_ent.Client
	transaction basedata.Transaction
}

func NewArtifactRepo(enterpriseClient basedata.EnterpriseClient) biz.ArtifactRepo {
	return &artifactRepo{client: (*enterprise_ent.Client)(enterpriseClient)}
}

func (r *artifactRepo) Begin(ctx context.Context) (basedata.TransactionalRepository[biz.ArtifactTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("start artifact transaction: %w", err)
	}
	return &artifactRepo{client: tx.Client(), transaction: tx}, nil
}

func (r *artifactRepo) GetTx() basedata.Transaction { return r.transaction }

func (r *artifactRepo) Unwrap() biz.ArtifactTxRepo { return r }

func (r *artifactRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.ArtifactTxRepo], error) {
	if r.transaction != nil {
		return nil, errNestedTransaction
	}
	return basedata.AttachEntTx(tx, func(entTx *enterprise_ent.Tx) biz.ArtifactTxRepo {
		return &artifactRepo{client: entTx.Client(), transaction: entTx}
	})
}

func (r *artifactRepo) Create(ctx context.Context, tenantID, appID uuid.UUID, artifact *appdeploy.Artifact) (uuid.UUID, error) {
	if err := validateArtifact(artifact); err != nil {
		return uuid.Nil, err
	}

	create := r.client.DeploymentArtifact.Create().
		SetID(uuid.New()).
		SetTenantID(tenantID).
		SetAppID(appID).
		SetKind(string(artifact.Kind)).
		SetDsl(artifact.DSL).
		SetDslHash(artifact.DSLHash).
		SetEnvVars(artifact.EnvVars).
		SetCredentials(artifact.CredentialSlots).
		SetWorkflowTemplates(artifact.WorkflowTemplates).
		SetWorkflowToolBindings(artifact.WorkflowToolBindings).
		SetDigest(artifact.Digest)
	err := create.
		OnConflictColumns(
			entdeploymentartifact.FieldTenantID,
			entdeploymentartifact.FieldAppID,
			entdeploymentartifact.FieldDigest,
		).
		Update(func(update *enterprise_ent.DeploymentArtifactUpsert) {
			update.SetExcluded(entdeploymentartifact.FieldWorkflowTemplates)
		}).
		Exec(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("create deployment artifact: %w", err)
	}
	row, err := r.client.DeploymentArtifact.Query().
		Where(
			entdeploymentartifact.TenantID(tenantID),
			entdeploymentartifact.AppID(appID),
			entdeploymentartifact.Digest(artifact.Digest),
			func(selector *entsql.Selector) { lockSelector(selector) },
		).
		Only(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("get deployment artifact after insert: %w", err)
	}
	if _, err := artifactFromRow(row); err != nil {
		return uuid.Nil, err
	}
	return row.ID, nil
}

func (r *artifactRepo) Get(ctx context.Context, id uuid.UUID) (*appdeploy.Artifact, error) {
	row, err := r.client.DeploymentArtifact.Get(ctx, id)
	if err != nil {
		if basedata.IsNotFound(err) {
			return nil, fmt.Errorf("deployment artifact %s missing: %w", id, biz.ErrArtifactCorrupted)
		}
		return nil, fmt.Errorf("get deployment artifact: %w", err)
	}
	return artifactFromRow(row)
}

// envVarScope is what makes a declaration unique: a name is only unique within
// the workflow that declared it.
type envVarScope struct {
	templateID string
	key        string
}

func validateArtifact(artifact *appdeploy.Artifact) error {
	if artifact == nil {
		return biz.ErrArtifactCorrupted
	}
	if !artifact.Kind.Valid() {
		return biz.ErrArtifactCorrupted
	}
	if artifact.Digest == "" {
		return biz.ErrArtifactCorrupted
	}
	if artifact.DSLHash != artifact.ComputeDSLHash() {
		return biz.ErrArtifactCorrupted
	}
	if artifact.Digest != artifact.ComputeDigest() {
		return biz.ErrArtifactCorrupted
	}
	envKeys := make(map[envVarScope]struct{}, len(artifact.EnvVars))
	for _, env := range artifact.EnvVars {
		if env.Key == "" || strings.TrimSpace(env.Key) != env.Key || !env.ValueType.Valid() {
			return biz.ErrArtifactCorrupted
		}
		scope := envVarScope{templateID: env.TemplateID, key: env.Key}
		if _, ok := envKeys[scope]; ok {
			return biz.ErrArtifactCorrupted
		}
		envKeys[scope] = struct{}{}
	}
	credentialSlots := make(map[appdeploy.CredentialSlot]struct{}, len(artifact.CredentialSlots))
	for _, slot := range artifact.CredentialSlots {
		if !slot.Category.Valid() {
			return biz.ErrArtifactCorrupted
		}
		if _, err := dsl.ParseProviderIdentity(slot.ProviderID); err != nil {
			return biz.ErrArtifactCorrupted
		}
		if _, ok := credentialSlots[slot]; ok {
			return biz.ErrArtifactCorrupted
		}
		credentialSlots[slot] = struct{}{}
	}
	return validateWorkflowTemplates(artifact)
}

func validateWorkflowTemplates(artifact *appdeploy.Artifact) error {
	templates := make(map[string]struct{}, len(artifact.WorkflowTemplates))
	for _, template := range artifact.WorkflowTemplates {
		if template.DSLHash != template.ComputeDSLHash() {
			return biz.ErrArtifactCorrupted
		}
		if template.ID != appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash) {
			return biz.ErrArtifactCorrupted
		}
		if _, ok := templates[template.ID]; ok {
			return biz.ErrArtifactCorrupted
		}
		templates[template.ID] = struct{}{}
	}
	bindings := make(map[appdeploy.WorkflowToolBinding]struct{}, len(artifact.WorkflowToolBindings))
	for _, binding := range artifact.WorkflowToolBindings {
		if binding.ToolNodeID == "" {
			return biz.ErrArtifactCorrupted
		}
		if _, ok := templates[binding.CalleeTemplateID]; !ok {
			return biz.ErrArtifactCorrupted
		}
		if binding.CallerTemplateID != "" {
			if _, ok := templates[binding.CallerTemplateID]; !ok {
				return biz.ErrArtifactCorrupted
			}
		}
		if _, ok := bindings[binding]; ok {
			return biz.ErrArtifactCorrupted
		}
		bindings[binding] = struct{}{}
	}
	for _, env := range artifact.EnvVars {
		if env.TemplateID == "" {
			continue
		}
		if _, ok := templates[env.TemplateID]; !ok {
			return biz.ErrArtifactCorrupted
		}
	}
	return nil
}

func artifactFromRow(row *enterprise_ent.DeploymentArtifact) (*appdeploy.Artifact, error) {
	artifact := &appdeploy.Artifact{
		Kind:                 appdeploy.Kind(row.Kind),
		DSL:                  row.Dsl,
		DSLHash:              row.DslHash,
		EnvVars:              row.EnvVars,
		CredentialSlots:      row.Credentials,
		WorkflowTemplates:    row.WorkflowTemplates,
		WorkflowToolBindings: row.WorkflowToolBindings,
		Digest:               row.Digest,
	}
	if err := validateArtifact(artifact); err != nil {
		return nil, fmt.Errorf("validate deployment artifact %s: %w", row.ID, err)
	}
	return artifact, nil
}

func lockSelector(selector *entsql.Selector) {
	if selector.Dialect() != dialect.SQLite {
		selector.ForUpdate()
	}
}

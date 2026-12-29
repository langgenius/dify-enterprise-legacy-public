package biz_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type runtimeCredentialMaterializerStub struct {
	calls          int
	tenantID       uuid.UUID
	requests       []biz.CredentialMaterializationQuery
	materialized   []biz.MaterializedCredential
	materializeErr error
}

func (m *runtimeCredentialMaterializerStub) Materialize(_ context.Context, tenantID uuid.UUID, requests []biz.CredentialMaterializationQuery) ([]biz.MaterializedCredential, error) {
	m.calls++
	m.tenantID = tenantID
	m.requests = append([]biz.CredentialMaterializationQuery(nil), requests...)
	return m.materialized, m.materializeErr
}

type materializerTestRepos struct {
	deployments biz.DeploymentRepo
	revisions   biz.DeploymentRevisionRepo
	artifacts   biz.ArtifactRepo
}

func newMaterializerTestRepos(t *testing.T) materializerTestRepos {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	client, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*enterpriseent.Client)(client).Close()) })
	return materializerTestRepos{
		deployments: appdeploydata.NewDeploymentRepo(client, nil),
		revisions:   appdeploydata.NewDeploymentRevisionRepo(client),
		artifacts:   appdeploydata.NewArtifactRepo(client),
	}
}

func seedMaterializerRevision(
	t *testing.T,
	repos materializerTestRepos,
	slots []appdeploy.CredentialSlot,
	refs []*biz.RevisionCredential,
	envs []*biz.RevisionEnvValue,
) (uuid.UUID, uuid.UUID) {
	t.Helper()
	tenantID, appID := uuid.New(), uuid.New()
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{
		TenantID: tenantID, AppID: appID, EnvironmentID: uuid.New(),
	})
	artifact := &appdeploy.Artifact{
		Kind:            appdeploy.KindWorkflow,
		DSL:             []byte("app:\n  name: materializer-test\n"),
		CredentialSlots: slots,
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	var artifactID uuid.UUID
	var err error
	require.NoError(t, basedata.WithTx(t.Context(), repos.artifacts, func(ctx context.Context, txArtifacts biz.ArtifactTxRepo) error {
		artifactID, err = txArtifacts.Create(ctx, tenantID, appID, artifact)
		return err
	}))
	revisionID := uuid.New()
	now := time.Now().UTC()
	persistedRefs := make([]*biz.RevisionCredential, len(refs))
	for i, ref := range refs {
		persisted := *ref
		persisted.ID = uuid.New()
		persisted.RevisionID = revisionID
		persisted.SlotKey = fmt.Sprintf("credential:%d", i)
		persisted.CreatedAt = now
		persistedRefs[i] = &persisted
	}
	persistedEnvs := make([]*biz.RevisionEnvValue, len(envs))
	for i, env := range envs {
		persisted := *env
		persisted.ID = uuid.New()
		persisted.RevisionID = revisionID
		persisted.CreatedAt = now
		persistedEnvs[i] = &persisted
	}
	revision := &biz.DeploymentRevision{
		ID:           revisionID,
		DeploymentID: deployment.ID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusPreparing,
		Target: &biz.DeploymentTarget{
			ArtifactID: artifactID, SourceVersionID: uuid.New(), Kind: appdeploy.KindWorkflow,
		},
		CreatedAt: now,
	}
	require.NoError(t, basedata.WithTx(t.Context(), repos.revisions, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Create(ctx, revision, persistedEnvs, persistedRefs)
	}))
	return revisionID, artifactID
}

type materializerCipher struct{}

func (materializerCipher) Encrypt(_ context.Context, plaintext []byte) ([]byte, error) {
	return plaintext, nil
}

func (materializerCipher) Decrypt(_ context.Context, ciphertext []byte) ([]byte, error) {
	return ciphertext, nil
}

func TestRuntimeMaterializerMaterializeSecretsPreservesPersistedCredentialOrder(t *testing.T) {
	repos := newMaterializerTestRepos(t)
	tenantID := uuid.New()
	toolCredentialID := uuid.New()
	modelCredentialID := uuid.New()
	toolSlot := appdeploy.CredentialSlot{ProviderID: "langgenius/google/google", Category: appdeploy.PluginCategoryTool}
	modelSlot := appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}
	refs := []*biz.RevisionCredential{
		{CredentialID: toolCredentialID, ProviderID: toolSlot.ProviderID, Category: toolSlot.Category},
		{CredentialID: modelCredentialID, ProviderID: modelSlot.ProviderID, Category: modelSlot.Category},
	}
	runtimeCredentials := &runtimeCredentialMaterializerStub{materialized: []biz.MaterializedCredential{
		{CredentialID: modelCredentialID, ProviderID: "openai", Category: appdeploy.PluginCategoryModel, Plaintext: []byte("{}")},
		{CredentialID: toolCredentialID, ProviderID: toolSlot.ProviderID, Category: appdeploy.PluginCategoryTool, Plaintext: []byte("{}")},
	}}
	revisionID, artifactID := seedMaterializerRevision(t, repos, []appdeploy.CredentialSlot{modelSlot, toolSlot}, refs, nil)
	materializer := biz.NewRuntimeMaterializer(
		repos.revisions,
		repos.artifacts,
		runtimeCredentials,
		materializerCipher{},
	)

	secrets, err := materializer.MaterializeSecrets(t.Context(), tenantID, revisionID, artifactID)

	require.NoError(t, err)
	require.Equal(t, tenantID, runtimeCredentials.tenantID)
	require.Equal(t, []biz.CredentialMaterializationQuery{
		{CredentialID: toolCredentialID, ProviderID: toolSlot.ProviderID, Category: toolSlot.Category},
		{CredentialID: modelCredentialID, ProviderID: modelSlot.ProviderID, Category: modelSlot.Category},
	}, runtimeCredentials.requests)
	require.Len(t, secrets.Credentials, 2)
	require.Equal(t, toolSlot.ProviderID, secrets.Credentials[0].ProviderID)
	require.Equal(t, toolSlot.Category, secrets.Credentials[0].Category)
	require.Equal(t, modelSlot.ProviderID, secrets.Credentials[1].ProviderID)
	require.Equal(t, modelSlot.Category, secrets.Credentials[1].Category)
	require.True(t, json.Valid(secrets.Credentials[0].Plaintext))
	require.True(t, json.Valid(secrets.Credentials[1].Plaintext))
}

func TestRuntimeMaterializerMaterializeSecretsRejectsInvalidCredentialResults(t *testing.T) {
	repos := newMaterializerTestRepos(t)
	credentialID := uuid.New()
	extraCredentialID := uuid.New()
	slot := appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}
	ref := &biz.RevisionCredential{CredentialID: credentialID, ProviderID: slot.ProviderID, Category: slot.Category}
	tests := map[string]struct {
		materialized []biz.MaterializedCredential
		wantErr      error
	}{
		"missing runtime credential": {
			wantErr: biz.ErrCredentialGone,
		},
		"duplicate runtime credential": {
			materialized: []biz.MaterializedCredential{
				{CredentialID: credentialID, ProviderID: "openai", Category: appdeploy.PluginCategoryModel, Plaintext: []byte("{}")},
				{CredentialID: credentialID, ProviderID: "openai", Category: appdeploy.PluginCategoryModel, Plaintext: []byte("{}")},
			},
			wantErr: biz.ErrRuntimeMaterializationInvalid,
		},
		"unexpected runtime credential": {
			materialized: []biz.MaterializedCredential{
				{CredentialID: credentialID, ProviderID: "openai", Category: appdeploy.PluginCategoryModel, Plaintext: []byte("{}")},
				{CredentialID: extraCredentialID, ProviderID: "openai", Category: appdeploy.PluginCategoryModel, Plaintext: []byte("{}")},
			},
			wantErr: biz.ErrRuntimeMaterializationInvalid,
		},
		"mismatched runtime credential": {
			materialized: []biz.MaterializedCredential{{
				CredentialID: credentialID,
				ProviderID:   "langgenius/google/google",
				Category:     appdeploy.PluginCategoryTool,
				Plaintext:    []byte("{}"),
			}},
			wantErr: biz.ErrRuntimeMaterializationInvalid,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			runtimeCredentials := &runtimeCredentialMaterializerStub{materialized: test.materialized}
			revisionID, artifactID := seedMaterializerRevision(t, repos, []appdeploy.CredentialSlot{slot}, []*biz.RevisionCredential{ref}, nil)
			materializer := biz.NewRuntimeMaterializer(
				repos.revisions,
				repos.artifacts,
				runtimeCredentials,
				materializerCipher{},
			)

			secrets, err := materializer.MaterializeSecrets(t.Context(), uuid.New(), revisionID, artifactID)

			require.ErrorIs(t, err, test.wantErr)
			require.Nil(t, secrets)
		})
	}
}

func TestRuntimeMaterializerMaterializeSecretsRejectsInvalidPersistedCredentialRefs(t *testing.T) {
	repos := newMaterializerTestRepos(t)
	modelSlot := appdeploy.CredentialSlot{ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel}
	toolSlot := appdeploy.CredentialSlot{ProviderID: "langgenius/google/google", Category: appdeploy.PluginCategoryTool}
	credentialID := uuid.New()
	tests := map[string]struct {
		slots []appdeploy.CredentialSlot
		refs  []*biz.RevisionCredential
	}{
		"duplicate credential reference": {
			slots: []appdeploy.CredentialSlot{modelSlot, toolSlot},
			refs: []*biz.RevisionCredential{
				{CredentialID: credentialID, ProviderID: modelSlot.ProviderID, Category: modelSlot.Category},
				{CredentialID: credentialID, ProviderID: toolSlot.ProviderID, Category: toolSlot.Category},
			},
		},
		"unexpected persisted slot": {
			slots: []appdeploy.CredentialSlot{modelSlot},
			refs:  []*biz.RevisionCredential{{CredentialID: credentialID, ProviderID: toolSlot.ProviderID, Category: toolSlot.Category}},
		},
		"reference count mismatch": {
			slots: []appdeploy.CredentialSlot{modelSlot},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			runtimeCredentials := &runtimeCredentialMaterializerStub{}
			revisionID, artifactID := seedMaterializerRevision(t, repos, test.slots, test.refs, nil)
			materializer := biz.NewRuntimeMaterializer(
				repos.revisions,
				repos.artifacts,
				runtimeCredentials,
				materializerCipher{},
			)

			secrets, err := materializer.MaterializeSecrets(t.Context(), uuid.New(), revisionID, artifactID)

			require.ErrorIs(t, err, biz.ErrRuntimeMaterializationInvalid)
			require.Nil(t, secrets)
			require.Zero(t, runtimeCredentials.calls)
		})
	}
}

func TestRuntimeMaterializerMaterializeSecretsSkipsRuntimeCredentialsForEmptyRefs(t *testing.T) {
	repos := newMaterializerTestRepos(t)
	runtimeCredentials := &runtimeCredentialMaterializerStub{}
	revisionID, artifactID := seedMaterializerRevision(t, repos, nil, nil, nil)
	materializer := biz.NewRuntimeMaterializer(
		repos.revisions,
		repos.artifacts,
		runtimeCredentials,
		materializerCipher{},
	)

	secrets, err := materializer.MaterializeSecrets(t.Context(), uuid.New(), revisionID, artifactID)

	require.NoError(t, err)
	require.NotNil(t, secrets)
	require.Nil(t, secrets.Credentials)
	require.Zero(t, runtimeCredentials.calls)
}

func TestRuntimeMaterializerScopesEnvValuesToTheirTemplate(t *testing.T) {
	repos := newMaterializerTestRepos(t)
	templateID := appdeploy.NewWorkflowTemplateID("order-app", "order-workflow", "sha256:order")
	revisionID, artifactID := seedMaterializerRevision(t, repos, nil, nil, []*biz.RevisionEnvValue{
		{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: "us"},
		{Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: `{"provider":"langgenius/openai/openai","model":"gpt-5"}`, PluginUniqueIdentifier: "langgenius/openai:0.3.8@test"},
		{Key: "ROOT_TOKEN", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceCustom, EncryptedValue: []byte("root-secret")},
		{TemplateID: templateID, Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceConfigured, PlaintextValue: "https://order"},
		{TemplateID: templateID, Key: "API_KEY", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceConfigured, EncryptedValue: []byte("child-secret")},
	})
	materializer := biz.NewRuntimeMaterializer(
		repos.revisions,
		repos.artifacts,
		&runtimeCredentialMaterializerStub{},
		materializerCipher{},
	)
	revision, err := repos.revisions.Get(t.Context(), revisionID)
	require.NoError(t, err)

	_, env, err := materializer.Materialize(t.Context(), revision)
	require.NoError(t, err)
	secrets, err := materializer.MaterializeSecrets(t.Context(), uuid.New(), revisionID, artifactID)
	require.NoError(t, err)

	require.Equal(t, []biz.RuntimeEnvValue{
		{Key: "MODEL", Value: `{"provider":"langgenius/openai/openai","model":"gpt-5"}`, Type: appdeploy.EnvVarValueTypeLLM, PluginUniqueIdentifier: "langgenius/openai:0.3.8@test"},
		{Key: "REGION", Value: "us", Type: appdeploy.EnvVarValueTypeString},
		{TemplateID: templateID, Key: "API_HOST", Value: "https://order", Type: appdeploy.EnvVarValueTypeString},
	}, env.Values)
	require.Equal(t, []string{"ROOT_TOKEN"}, env.SecretNames)
	require.Equal(t, []biz.TemplateSecretEnvName{{TemplateID: templateID, Key: "API_KEY"}}, env.TemplateSecretNames)
	require.Equal(t, map[string]string{"ROOT_TOKEN": "root-secret"}, secrets.SecretEnv)
	require.Equal(t, []biz.TemplateSecretEnv{
		{TemplateID: templateID, Key: "API_KEY", Value: "child-secret"},
	}, secrets.TemplateSecretEnv)
}

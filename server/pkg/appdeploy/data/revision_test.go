package data

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestDeploymentRevisionRepoCreateWithInputs(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	revision := newRevision(deployment.ID, time.Now().UTC())
	revision.Status = appdeploy.RevisionStatusPreparing
	artifact := newArtifact(t)
	artifactID, err := createArtifactInTx(t.Context(), artifacts, deployment.TenantID, deployment.AppID, artifact)
	require.NoError(t, err)
	sourceVersionID := uuid.New()
	revision.Target = &biz.DeploymentTarget{
		ArtifactID:         artifactID,
		SourceVersionID:    sourceVersionID,
		Kind:               appdeploy.KindWorkflow,
		MemoryMessageLimit: new(50),
	}
	envs := []*biz.RevisionEnvValue{
		{ID: uuid.New(), RevisionID: revision.ID, Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: `{"provider":"langgenius/openai/openai","model":"gpt-5"}`, PluginUniqueIdentifier: "langgenius/openai:0.3.8@test", CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, Key: "UNUSED_MODEL", ValueType: appdeploy.EnvVarValueTypeLLM, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: `{"provider":"langgenius/openai/openai","model":"gpt-4"}`, CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, Key: "TOKEN", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceConfigured, EncryptedValue: []byte("enc:x"), CreatedAt: revision.CreatedAt},
	}
	refs := []*biz.RevisionCredential{
		{ID: uuid.New(), RevisionID: revision.ID, SlotKey: "model:openai", ProviderID: "langgenius/openai/openai", Category: appdeploy.PluginCategoryModel, CredentialID: uuid.New(), CreatedAt: revision.CreatedAt},
	}

	require.NoError(t, createRevisionInTx(t.Context(), repo, revision, envs, refs))
	got, err := repo.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, deployment.ID, got.DeploymentID)
	require.Equal(t, revision.OperationID, got.OperationID)
	require.NotNil(t, got.Target)
	require.Equal(t, artifactID, got.Target.ArtifactID)
	require.Equal(t, sourceVersionID, got.Target.SourceVersionID)
	require.Equal(t, appdeploy.KindWorkflow, got.Target.Kind)
	require.Equal(t, new(50), got.Target.MemoryMessageLimit)
	gotEnvs, err := repo.ListEnvValues(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Len(t, gotEnvs, 3)
	require.Equal(t, "langgenius/openai:0.3.8@test", gotEnvs[0].PluginUniqueIdentifier)
	gotRefs, err := repo.ListCredentialRefs(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Len(t, gotRefs, 1)
}

func TestDeploymentRevisionRepoRejectsInvalidSecretStorage(t *testing.T) {
	tests := []struct {
		name           string
		valueType      appdeploy.EnvVarValueType
		plaintextValue string
		encryptedValue []byte
	}{
		{name: "secret plaintext only", valueType: appdeploy.EnvVarValueTypeSecret, plaintextValue: "plain"},
		{name: "secret plaintext and encrypted", valueType: appdeploy.EnvVarValueTypeSecret, plaintextValue: "plain", encryptedValue: []byte("enc")},
		{name: "non-secret encrypted", valueType: appdeploy.EnvVarValueTypeString, encryptedValue: []byte("enc")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, _ := newTestData(t)
			deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
			repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
			revision := newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, time.Now().UTC())
			envs := []*biz.RevisionEnvValue{{
				ID:             uuid.New(),
				RevisionID:     revision.ID,
				Key:            "TOKEN",
				ValueType:      test.valueType,
				ValueSource:    appdeploy.EnvVarValueSourceCustom,
				PlaintextValue: test.plaintextValue,
				EncryptedValue: test.encryptedValue,
				CreatedAt:      revision.CreatedAt,
			}}

			require.ErrorIs(t, createRevisionInTx(t.Context(), repo, revision, envs, nil), biz.ErrInvalidArgument)
			_, err := repo.Get(t.Context(), revision.ID)
			require.ErrorIs(t, err, biz.ErrRevisionNotFound)
		})
	}
}

func TestDeploymentRevisionRepoRejectsIllegalInitialState(t *testing.T) {
	tests := []struct {
		name     string
		targeted bool
		status   appdeploy.RevisionStatus
	}{
		{name: "targetless preparing", status: appdeploy.RevisionStatusPreparing},
		{name: "targetless applied", status: appdeploy.RevisionStatusApplied},
		{name: "targeted ready", targeted: true, status: appdeploy.RevisionStatusReady},
		{name: "targeted failed", targeted: true, status: appdeploy.RevisionStatusFailed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data, _ := newTestData(t)
			deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
			repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
			revision := newRevision(deployment.ID, time.Now().UTC())
			if test.targeted {
				revision = newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, revision.CreatedAt)
			}
			revision.Status = test.status

			require.ErrorIs(t, createRevisionInTx(t.Context(), repo, revision, nil, nil), biz.ErrInvalidArgument)
		})
	}
}

func TestRevisionTransitionMatrix(t *testing.T) {
	type state struct {
		targeted  bool
		status    appdeploy.RevisionStatus
		finalized bool
	}
	legal := map[state]struct{}{
		{targeted: true, status: appdeploy.RevisionStatusPreparing}:                {},
		{targeted: true, status: appdeploy.RevisionStatusReady}:                    {},
		{targeted: true, status: appdeploy.RevisionStatusApplied, finalized: true}: {},
		{targeted: true, status: appdeploy.RevisionStatusFailed, finalized: true}:  {},
		{status: appdeploy.RevisionStatusReady}:                                    {},
		{status: appdeploy.RevisionStatusApplied, finalized: true}:                 {},
		{status: appdeploy.RevisionStatusFailed, finalized: true}:                  {},
	}
	statuses := []appdeploy.RevisionStatus{
		appdeploy.RevisionStatusPreparing,
		appdeploy.RevisionStatusReady,
		appdeploy.RevisionStatusApplied,
		appdeploy.RevisionStatusFailed,
		appdeploy.RevisionStatus("unknown"),
	}
	valid := 0
	for _, targeted := range []bool{false, true} {
		for _, status := range statuses {
			for _, finalized := range []bool{false, true} {
				current := state{
					targeted:  targeted,
					status:    status,
					finalized: finalized,
				}
				t.Run(fmt.Sprintf("targeted=%t/status=%s/finalized=%t", targeted, status, finalized), func(t *testing.T) {
					revision := &biz.DeploymentRevision{ID: uuid.New(), OperationID: uuid.New(), Status: status}
					if targeted {
						revision.Target = &biz.DeploymentTarget{
							ArtifactID:      uuid.New(),
							SourceVersionID: uuid.New(),
							Kind:            appdeploy.KindWorkflow,
						}
						if status == appdeploy.RevisionStatusApplied {
							revision.ServingAssignmentGeneration = 1
						}
					}
					if finalized {
						finalizedAt := time.Now().UTC()
						revision.FinalizedAt = &finalizedAt
					}

					err := validateStoredRevision(revision)
					if _, ok := legal[current]; ok {
						require.NoError(t, err)
						valid++
						return
					}
					require.Error(t, err)
				})
			}
		}
	}
	require.Equal(t, 7, valid)
}

func TestDeploymentRevisionRepoRejectsUnknownDeployment(t *testing.T) {
	data, _ := newTestData(t)
	err := createRevisionInTx(
		t.Context(),
		NewDeploymentRevisionRepo(data.EnterpriseClient()),
		newRevision(uuid.New(), time.Now().UTC()),
		nil,
		nil,
	)
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

func TestDeploymentRevisionRepoRejectsArtifactFromAnotherDeploymentScope(t *testing.T) {
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	artifacts := NewArtifactRepo(data.EnterpriseClient())
	deployment := createDeployment(t, deployments)
	other := createDeployment(t, deployments)
	artifactID, err := createArtifactInTx(
		t.Context(),
		artifacts,
		other.TenantID,
		other.AppID,
		newArtifact(t),
	)
	require.NoError(t, err)
	revision := newRevision(deployment.ID, time.Now().UTC())
	sourceVersionID := uuid.New()
	revision.Target = &biz.DeploymentTarget{ArtifactID: artifactID, SourceVersionID: sourceVersionID, Kind: appdeploy.KindWorkflow}
	revision.Status = appdeploy.RevisionStatusPreparing

	require.ErrorIs(t, createRevisionInTx(t.Context(), repo, revision, nil, nil), biz.ErrArtifactCorrupted)
}

func TestDeploymentRevisionRepoRejectsInputsForAnotherRevision(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newRevision(deployment.ID, time.Now().UTC())
	envs := []*biz.RevisionEnvValue{{
		ID:          uuid.New(),
		RevisionID:  uuid.New(),
		Key:         "PLAIN",
		ValueType:   appdeploy.EnvVarValueTypeString,
		ValueSource: appdeploy.EnvVarValueSourceCustom,
		CreatedAt:   revision.CreatedAt,
	}}

	require.ErrorIs(t, createRevisionInTx(t.Context(), repo, revision, envs, nil), biz.ErrInvalidArgument)
}

func TestDeploymentRevisionRepoDuplicateEnvKeyRollsBack(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, time.Now().UTC())
	envs := []*biz.RevisionEnvValue{
		{ID: uuid.New(), RevisionID: revision.ID, Key: "A", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: "1", CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, Key: "A", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: "2", CreatedAt: revision.CreatedAt},
	}

	require.ErrorIs(t, createRevisionInTx(t.Context(), repo, revision, envs, nil), biz.ErrEnvVarKeyConflict)
	_, err := repo.Get(t.Context(), revision.ID)
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestDeploymentRevisionRepoScopesEnvKeysToTheirTemplate(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, time.Now().UTC())
	templateID := appdeploy.NewWorkflowTemplateID("order-app", "order-workflow", "sha256:order")
	envs := []*biz.RevisionEnvValue{
		{ID: uuid.New(), RevisionID: revision.ID, Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: "root", CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, TemplateID: templateID, Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceConfigured, PlaintextValue: "https://order", CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, TemplateID: templateID, Key: "API_KEY", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceConfigured, EncryptedValue: []byte("enc:sk-child"), MaskedValue: "sk-chi**", CreatedAt: revision.CreatedAt},
	}

	require.NoError(t, createRevisionInTx(t.Context(), repo, revision, envs, nil))
	got, err := repo.ListEnvValues(t.Context(), revision.ID)

	require.NoError(t, err)
	require.Len(t, got, 3)
	require.Equal(t, "", got[0].TemplateID)
	require.Equal(t, "root", got[0].PlaintextValue)
	require.Equal(t, templateID, got[1].TemplateID)
	require.Equal(t, "https://order", got[1].PlaintextValue)
	require.Equal(t, "API_KEY", got[2].Key)
	require.Empty(t, got[2].PlaintextValue, "a template secret must never be stored as plaintext")
	require.Equal(t, []byte("enc:sk-child"), got[2].EncryptedValue)
	require.Equal(t, "sk-chi**", got[2].MaskedValue)
}

func TestDeploymentRevisionRepoDuplicateTemplateEnvKeyRollsBack(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, time.Now().UTC())
	templateID := appdeploy.NewWorkflowTemplateID("order-app", "order-workflow", "sha256:order")
	envs := []*biz.RevisionEnvValue{
		{ID: uuid.New(), RevisionID: revision.ID, TemplateID: templateID, Key: "A", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceConfigured, PlaintextValue: "1", CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, TemplateID: templateID, Key: "A", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceConfigured, PlaintextValue: "2", CreatedAt: revision.CreatedAt},
	}

	require.ErrorIs(t, createRevisionInTx(t.Context(), repo, revision, envs, nil), biz.ErrEnvVarKeyConflict)
	_, err := repo.Get(t.Context(), revision.ID)
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestDeploymentRevisionRepoPreservesCaseSensitiveKeysAndLargeValues(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, time.Now().UTC())
	plaintext := strings.Repeat("v", 512)
	encrypted := []byte(strings.Repeat("e", 70*1024))
	envs := []*biz.RevisionEnvValue{
		{ID: uuid.New(), RevisionID: revision.ID, Key: "FOO", ValueType: appdeploy.EnvVarValueTypeString, ValueSource: appdeploy.EnvVarValueSourceCustom, PlaintextValue: plaintext, CreatedAt: revision.CreatedAt},
		{ID: uuid.New(), RevisionID: revision.ID, Key: "foo", ValueType: appdeploy.EnvVarValueTypeSecret, ValueSource: appdeploy.EnvVarValueSourceCustom, EncryptedValue: encrypted, CreatedAt: revision.CreatedAt},
	}

	require.NoError(t, createRevisionInTx(t.Context(), repo, revision, envs, nil))
	got, err := repo.ListEnvValues(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, plaintext, got[0].PlaintextValue)
	require.Equal(t, encrypted, got[1].EncryptedValue)
}

func TestDeploymentRevisionRepoFailOnce(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newRevision(deployment.ID, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), repo, revision, nil, nil))

	finalizedAt := time.Date(2026, time.August, 13, 10, 20, 30, 123456789, time.UTC)
	require.NoError(t, failRevisionInTx(t.Context(), repo, biz.FailRevisionCmd{
		RevisionID:  revision.ID,
		FinalizedAt: finalizedAt,
	}))
	require.NoError(t, failRevisionInTx(t.Context(), repo, biz.FailRevisionCmd{
		RevisionID:  revision.ID,
		FinalizedAt: finalizedAt.Add(time.Second),
	}))
	got, err := repo.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, finalizedAt.Truncate(time.Microsecond), *got.FinalizedAt)
}

func TestDeploymentRevisionRepoSucceedPersistsCompletionTime(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	requestedAt := time.Date(2026, time.July, 18, 9, 0, 0, 0, time.UTC)
	completedAt := time.Date(2026, time.July, 18, 9, 3, 0, 123456789, time.UTC)
	revision := newRevision(deployment.ID, requestedAt)
	revision.Status = appdeploy.RevisionStatusReady
	require.NoError(t, createRevisionInTx(t.Context(), repo, revision, nil, nil))

	require.NoError(t, succeedRevisionInTx(t.Context(), repo, biz.SucceedRevisionCmd{
		RevisionID:  revision.ID,
		FinalizedAt: completedAt,
	}))
	got, err := repo.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusApplied, got.Status)
	require.Equal(t, completedAt.Truncate(time.Microsecond), *got.FinalizedAt)
	require.NotEqual(t, got.CreatedAt, *got.FinalizedAt)
}

func TestDeploymentRevisionRepoFailsReadyCutover(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	revision := newPromoteRevision(t, NewArtifactRepo(data.EnterpriseClient()), deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), repo, revision, nil, nil))
	forceRevisionReady(t, data.EnterpriseClient(), revision.ID)

	err := failRevisionInTx(t.Context(), repo, biz.FailRevisionCmd{
		RevisionID:  revision.ID,
		FinalizedAt: time.Now().UTC(),
	})
	require.NoError(t, err)
	stored, err := repo.Get(t.Context(), revision.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.RevisionStatusFailed, stored.Status)
	require.NotNil(t, stored.FinalizedAt)
}

func TestDeploymentRevisionRepoListByIDs(t *testing.T) {
	data, _ := newTestData(t)
	deployment := createDeployment(t, NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient()))
	repo := NewDeploymentRevisionRepo(data.EnterpriseClient())
	first := newRevision(deployment.ID, time.Now().UTC())
	second := newRevision(deployment.ID, time.Now().UTC().Add(time.Second))
	require.NoError(t, createRevisionInTx(t.Context(), repo, first, nil, nil))
	require.NoError(t, createRevisionInTx(t.Context(), repo, second, nil, nil))

	got, err := repo.ListByIDs(t.Context(), []uuid.UUID{second.ID, uuid.New(), first.ID})
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{first.ID, second.ID}, []uuid.UUID{got[0].ID, got[1].ID})
}

func TestSourceVersionActiveTracksServingAndCandidateOnly(t *testing.T) {
	testData, _ := newTestData(t)
	deployments := NewDeploymentRepo(testData.EnterpriseClient(), testData.DifyClient())
	revisions := NewDeploymentRevisionRepo(testData.EnterpriseClient())
	artifacts := NewArtifactRepo(testData.EnterpriseClient())
	environments := NewEnvironmentRepo(testData.EnterpriseClient())
	reader := revisions
	tenantID, appID := uuid.New(), uuid.New()
	servingSourceID, candidateSourceID, historicalSourceID := uuid.New(), uuid.New(), uuid.New()

	servingEnvironment := newEnvironment()
	servingEnvironment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, servingEnvironment, seedCPUQuota))
	servingDeployment := createDeploymentForRef(t, deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: servingEnvironment.ID})
	setServingRevision(t, deployments, revisions, artifacts, servingDeployment, servingSourceID)

	candidateEnvironment := newEnvironment()
	candidateEnvironment.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, candidateEnvironment, seedCPUQuota))
	candidateDeployment := createDeploymentForRef(t, deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: candidateEnvironment.ID})
	setCandidateRevision(t, deployments, revisions, artifacts, candidateDeployment, candidateSourceID)

	historical := newPromoteRevision(t, artifacts, servingDeployment, time.Now().UTC().Add(-time.Hour))
	historical.Target.SourceVersionID = historicalSourceID
	require.NoError(t, createRevisionInTx(t.Context(), revisions, historical, nil, nil))
	forceRevisionReady(t, testData.EnterpriseClient(), historical.ID)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID:                  historical.ID,
		ServingAssignmentGeneration: 1,
		FinalizedAt:                 historical.CreatedAt,
	}))

	for name, tc := range map[string]struct {
		tenantID, appID, sourceVersionID uuid.UUID
		want                             bool
	}{
		"serving blocks":                 {tenantID, appID, servingSourceID, true},
		"candidate blocks":               {tenantID, appID, candidateSourceID, true},
		"terminal history never blocks":  {tenantID, appID, historicalSourceID, false},
		"another tenant is out of scope": {uuid.New(), appID, servingSourceID, false},
		"another app is out of scope":    {tenantID, uuid.New(), servingSourceID, false},
	} {
		t.Run(name, func(t *testing.T) {
			active, err := reader.SourceVersionActive(t.Context(), tc.tenantID, tc.appID, tc.sourceVersionID)
			require.NoError(t, err)
			require.Equal(t, tc.want, active)
		})
	}
}

// The runner belongs to the deployment, so it outlives the revisions it loaded;
// only the artifact nothing references any more is reclaimed with them.
func TestDeploymentRevisionDeletionRemovesOwnedArtifactAndKeepsRunner(t *testing.T) {
	testData, _ := newTestData(t)
	fixture := newRetirementFixture(t, testData)
	revisions := NewDeploymentRevisionRepo(testData.EnterpriseClient())
	runners := NewRunnerRepo(testData.EnterpriseClient())
	artifacts := NewArtifactRepo(testData.EnterpriseClient())
	artifactID := fixture.revision.Target.ArtifactID

	require.NoError(t, deleteRevisionsByDeploymentsInTx(t.Context(), revisions, []uuid.UUID{fixture.deployment.ID}))

	_, err := runners.Get(t.Context(), fixture.runner.ID)
	require.NoError(t, err)
	_, err = revisions.Get(t.Context(), fixture.revision.ID)
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
	_, err = artifacts.Get(t.Context(), artifactID)
	require.ErrorIs(t, err, biz.ErrArtifactCorrupted)
}

func TestDeploymentRevisionDeletionKeepsSharedArtifact(t *testing.T) {
	testData, _ := newTestData(t)
	deployments := NewDeploymentRepo(testData.EnterpriseClient(), testData.DifyClient())
	revisions := NewDeploymentRevisionRepo(testData.EnterpriseClient())
	artifacts := NewArtifactRepo(testData.EnterpriseClient())
	first := createDeployment(t, deployments)
	second := createDeploymentForRef(t, deployments, biz.DeploymentRef{
		TenantID:      first.TenantID,
		AppID:         first.AppID,
		EnvironmentID: uuid.New(),
	})
	artifactID, err := createArtifactInTx(t.Context(), artifacts, first.TenantID, first.AppID, newArtifact(t))
	require.NoError(t, err)
	createSharedRevision := func(deploymentID uuid.UUID) *biz.DeploymentRevision {
		revision := newRevision(deploymentID, time.Now().UTC())
		revision.Status = appdeploy.RevisionStatusPreparing
		revision.Target = &biz.DeploymentTarget{
			ArtifactID:      artifactID,
			SourceVersionID: uuid.New(),
			Kind:            appdeploy.KindWorkflow,
		}
		require.NoError(t, createRevisionInTx(t.Context(), revisions, revision, nil, nil))
		return revision
	}
	firstRevision := createSharedRevision(first.ID)
	secondRevision := createSharedRevision(second.ID)

	require.NoError(t, deleteRevisionsByDeploymentsInTx(t.Context(), revisions, []uuid.UUID{first.ID}))

	_, err = revisions.Get(t.Context(), firstRevision.ID)
	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
	_, err = revisions.Get(t.Context(), secondRevision.ID)
	require.NoError(t, err)
	_, err = artifacts.Get(t.Context(), artifactID)
	require.NoError(t, err)
}

func TestForEachUUIDBatchBoundsQueryParameters(t *testing.T) {
	ids := make([]uuid.UUID, deleteBatchSize+1)
	for i := range ids {
		ids[i] = uuid.New()
	}
	var sizes []int
	require.NoError(t, forEachUUIDBatch(ids, func(batch []uuid.UUID) error {
		sizes = append(sizes, len(batch))
		return nil
	}))
	require.Equal(t, []int{deleteBatchSize, 1}, sizes)
}

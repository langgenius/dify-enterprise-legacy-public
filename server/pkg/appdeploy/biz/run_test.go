package biz_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

type runnerFileDeploymentRepo struct {
	biz.DeploymentRepo
	afterGet func()
}

func (r *runnerFileDeploymentRepo) Get(ctx context.Context, id uuid.UUID) (*biz.Deployment, error) {
	deployment, err := r.DeploymentRepo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.afterGet != nil {
		afterGet := r.afterGet
		r.afterGet = nil
		afterGet()
	}
	return deployment, nil
}

type runnerFileFixture struct {
	environments  biz.EnvironmentRepo
	deployments   biz.DeploymentRepo
	revisions     biz.DeploymentRevisionRepo
	retirements   biz.RevisionRetirementRepo
	artifacts     biz.ArtifactRepo
	conversations biz.ConversationRepo
	messages      biz.ChatMessageRepo
	variables     biz.ConversationVariableRepo
	environment   *biz.Environment
	deployment    *biz.Deployment
}

func newRunnerFileFixture(t *testing.T) *runnerFileFixture {
	t.Helper()
	td := newTestData(t)
	fixture := &runnerFileFixture{
		environments:  appdeploydata.NewEnvironmentRepo(td.enterprise),
		deployments:   appdeploydata.NewDeploymentRepo(td.enterprise, nil),
		revisions:     appdeploydata.NewDeploymentRevisionRepo(td.enterprise),
		retirements:   appdeploydata.NewRevisionRetirementRepo(td.enterprise),
		artifacts:     appdeploydata.NewArtifactRepo(td.enterprise),
		conversations: appdeploydata.NewConversationRepo(td.enterprise),
		messages:      appdeploydata.NewChatMessageRepo(td.enterprise),
		variables:     appdeploydata.NewConversationVariableRepo(td.enterprise),
		environment:   newTestEnvironment(uuid.New(), "runner-files", appdeploy.EnvironmentStatusReady),
	}
	createEnvironmentInTx(t, fixture.environments, fixture.environment, seedCPUQuota)
	deployment := createDeployment(t, fixture.deployments, biz.DeploymentRef{
		TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: fixture.environment.ID,
	})
	fixture.deployment = deployment
	return fixture
}

func (f *runnerFileFixture) createRevision(t *testing.T, target *biz.DeploymentTarget) *biz.DeploymentRevision {
	return f.createRevisionWithDSL(t, target, []byte("workflow: {}"))
}

func (f *runnerFileFixture) createRevisionWithDSL(
	t *testing.T,
	target *biz.DeploymentTarget,
	raw []byte,
) *biz.DeploymentRevision {
	t.Helper()
	if target != nil {
		if !target.Kind.Valid() {
			target.Kind = appdeploy.KindWorkflow
		}
		artifact := &appdeploy.Artifact{Kind: target.Kind, DSL: raw}
		artifact.DSLHash = artifact.ComputeDSLHash()
		artifact.Digest = artifact.ComputeDigest()
		target.ArtifactID = createArtifactInTx(t, f.artifacts, f.deployment.TenantID, f.deployment.AppID, artifact)
		if target.SourceVersionID == uuid.Nil {
			target.SourceVersionID = uuid.New()
		}
	}
	revision := &biz.DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: f.deployment.ID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusReady,
		Target:       target,
		CreatedAt:    time.Now().UTC(),
	}
	if target != nil {
		revision.Status = appdeploy.RevisionStatusPreparing
	}
	createRevisionInTx(t, f.revisions, revision)
	return revision
}

func (f *runnerFileFixture) serve(t *testing.T, revision *biz.DeploymentRevision) *biz.Deployment {
	t.Helper()
	current, err := f.deployments.Get(t.Context(), f.deployment.ID)
	require.NoError(t, err)
	admitCandidateInTx(t, f.deployments, biz.AdmitCandidateCmd{
		DeploymentID:               current.ID,
		ExpectedEnvironmentVersion: f.environment.Version,
		Transition:                 admitCandidateTransition(t, current, revision.ID),
	}, seedCPUQuota)
	markCandidateReady(t, f.deployments, f.revisions, revision)
	claimed, err := f.deployments.Get(t.Context(), current.ID)
	require.NoError(t, err)
	closed := closeDeploymentAdmission(t, f.deployments, claimed)
	require.True(t, closed)
	commit, err := claimed.ControlState().CommitCandidate()
	commit = mustDeploymentTransition(t, commit, err)
	require.True(t, commitCandidateInTx(t, f.deployments, claimed.ID, commit))
	served, err := f.deployments.Get(t.Context(), claimed.ID)
	require.NoError(t, err)
	finalizedAt := time.Now().UTC()
	require.NoError(t, succeedRevisionInTx(t.Context(), f.revisions, biz.SucceedRevisionCmd{
		RevisionID:                  revision.ID,
		ServingAssignmentGeneration: served.Generation,
		FinalizedAt:                 finalizedAt,
	}))
	return served
}

type recordingFileGrantRepo struct {
	biz.DifyFileGrantRepo
	requests []biz.MintFileGrantCmd
	grant    *biz.FileGrant
	err      error
}

func (m *recordingFileGrantRepo) MintFileGrant(
	_ context.Context,
	req biz.MintFileGrantCmd,
) (*biz.FileGrant, error) {
	m.requests = append(m.requests, req)
	if m.err != nil {
		return nil, m.err
	}
	return m.grant, nil
}

func mintedFileGrant(files ...biz.RunFile) *biz.FileGrant {
	return &biz.FileGrant{
		Grant:     "grant-token",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		Limits:    biz.RunFileLimits{FileSizeLimit: 15, BatchCountLimit: 5},
		Files:     files,
	}
}

func servedRunAdmission(
	t *testing.T,
	minter biz.DifyFileGrantRepo,
	policy appdeploy.RuntimePolicy,
) (*runnerFileFixture, *biz.Deployment, *biz.DeploymentRevision, *biz.RunUsecase) {
	t.Helper()
	return servedRunAdmissionOfKind(t, minter, policy, appdeploy.KindWorkflow)
}

func servedRunAdmissionOfKind(
	t *testing.T,
	minter biz.DifyFileGrantRepo,
	policy appdeploy.RuntimePolicy,
	kind appdeploy.Kind,
) (*runnerFileFixture, *biz.Deployment, *biz.DeploymentRevision, *biz.RunUsecase) {
	t.Helper()
	fixture := newRunnerFileFixture(t)
	revision := fixture.createRevision(t, &biz.DeploymentTarget{Kind: kind})
	deployment := fixture.serve(t, revision)
	return fixture, deployment, revision, fixture.admission(minter, policy)
}

// admission reads the fixture's repositories as they stand, so a test that
// wants one to misbehave swaps the field before asking for a usecase.
func (f *runnerFileFixture) admission(
	minter biz.DifyFileGrantRepo,
	policy appdeploy.RuntimePolicy,
) *biz.RunUsecase {
	return biz.NewRunUsecase(biz.RunUsecaseParams{
		Environments:  f.environments,
		Deployments:   f.deployments,
		Revisions:     f.revisions,
		Retirements:   f.retirements,
		Artifacts:     f.artifacts,
		Issuer:        biz.NewFileGrantIssuer(minter, biz.WebAppPassportTTL(time.Hour)),
		ChatTurns:     biz.NewChatTurnUsecase(f.conversations, f.messages, f.variables),
		RuntimePolicy: policy,
	})
}

// undeployBetweenAdmissionReads makes the deployment go away between the two
// times admission reads it, which is the window the closing fence covers.
func (f *runnerFileFixture) undeployBetweenAdmissionReads(
	t *testing.T,
	deployment *biz.Deployment,
) *biz.Deployment {
	t.Helper()
	undeploy := f.createRevision(t, nil)
	admitCandidateInTx(t, f.deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: f.environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, undeploy.ID),
	}, seedCPUQuota)
	claimed, err := f.deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	f.deployments = &runnerFileDeploymentRepo{DeploymentRepo: f.deployments, afterGet: func() {
		require.True(t, closeDeploymentAdmission(t, f.deployments, claimed))
		closed, err := f.deployments.Get(t.Context(), deployment.ID)
		require.NoError(t, err)
		transition, err := closed.ControlState().CommitUndeploy()
		transition = mustDeploymentTransition(t, transition, err)
		require.True(t, commitCandidateInTx(t, f.deployments, deployment.ID, transition))
	}}
	return claimed
}

func refOf(deployment *biz.Deployment) biz.DeploymentRef {
	return biz.DeploymentRef{
		TenantID:      deployment.TenantID,
		AppID:         deployment.AppID,
		EnvironmentID: deployment.EnvironmentID,
	}
}

func webAppBeginRun(deployment *biz.Deployment, revision *biz.DeploymentRevision) biz.BeginRunCmd {
	return biz.BeginRunCmd{
		AssignedRevisionRef: biz.AssignedRevisionRef{
			DeploymentID:         deployment.ID,
			RevisionID:           revision.ID,
			AssignmentGeneration: deployment.Generation,
		},
		Principal: biz.RunPrincipal{
			Type:      biz.RunPrincipalWebAppEndUser,
			EndUserID: "3b91d0ae-2f5c-4a1e-9d7b-8c6e5f4a3b2d",
		},
		DeadlineUnix: time.Now().Add(time.Minute).Unix(),
	}
}

func runnerScopeOf(fixture *runnerFileFixture) biz.RunnerScope {
	return biz.RunnerScope{EnvironmentID: fixture.environment.ID, RunnerID: uuid.New()}
}

func TestBeginRunPassesStrictFilesThroughToTheRunContext(t *testing.T) {
	fileID := uuid.New()
	granted := biz.RunFile{
		ID:        fileID,
		Kind:      biz.RunFileKindUpload,
		Name:      "contract.pdf",
		Extension: "pdf",
		MIMEType:  "application/pdf",
		Size:      1024,
	}
	minter := &recordingFileGrantRepo{grant: mintedFileGrant(granted)}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute},
	)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Files = []biz.RunFileRef{{ID: fileID, Kind: biz.RunFileKindUpload}}

	admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.NoError(t, err)
	require.Equal(t, "grant-token", admission.Files.Grant)
	require.Equal(t, []biz.RunFile{granted}, admission.Files.Files)
	require.Equal(t, int64(15), admission.Files.Limits.FileSizeLimit)
	require.Equal(t, int64(50), admission.Files.ProduceLimits.MaxOutputFiles)

	require.Len(t, minter.requests, 1)
	request := minter.requests[0]
	require.Equal(t, deployment.TenantID, request.TenantID)
	require.Equal(t, deployment.AppID, request.AppID)
	require.Equal(t, []string{"resolve", "produce"}, request.Scopes)
	require.False(t, request.IsAnonymous)
	require.Equal(t, cmd.Files, request.Files)
	require.Equal(t, time.Unix(cmd.DeadlineUnix, 0).UTC(), request.RunDeadline)
	require.InDelta(t, (6 * time.Minute).Seconds(), request.TTL.Seconds(), 1)
}

func TestBeginRunKeepsServingAssignmentValidWhileCandidatePrepares(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, servingDeployment, servingRevision, usecase := servedRunAdmission(
		t,
		minter,
		appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute},
	)
	candidate := fixture.createRevision(t, &biz.DeploymentTarget{Kind: appdeploy.KindWorkflow})
	current, err := fixture.deployments.Get(t.Context(), servingDeployment.ID)
	require.NoError(t, err)
	admitCandidateInTx(t, fixture.deployments, biz.AdmitCandidateCmd{
		DeploymentID:               current.ID,
		ExpectedEnvironmentVersion: fixture.environment.Version,
		Transition:                 admitCandidateTransition(t, current, candidate.ID),
	}, seedCPUQuota)

	advanced, err := fixture.deployments.Get(t.Context(), servingDeployment.ID)
	require.NoError(t, err)
	require.Greater(t, advanced.Generation, servingDeployment.Generation)

	admission, err := usecase.BeginRun(
		t.Context(),
		runnerScopeOf(fixture),
		webAppBeginRun(servingDeployment, servingRevision),
	)

	require.NoError(t, err)
	require.Equal(t, "grant-token", admission.Files.Grant)
}

func TestBeginRunDerivesGrantTTLFromRunDeadline(t *testing.T) {
	tests := map[string]struct {
		deadlineOffset time.Duration
		wantTTL        time.Duration
	}{
		"short run": {
			deadlineOffset: 20 * time.Minute,
			wantTTL:        25 * time.Minute,
		},
		"run longer than the former cap": {
			deadlineOffset: 3 * time.Hour,
			wantTTL:        3*time.Hour + 5*time.Minute,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := servedRunAdmission(
				t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: appdeploy.MaxWorkflowExecutionTime},
			)
			cmd := webAppBeginRun(deployment, revision)
			cmd.DeadlineUnix = time.Now().Add(test.deadlineOffset).Unix()

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

			require.NoError(t, err)
			require.Len(t, minter.requests, 1)
			require.Equal(t, time.Unix(cmd.DeadlineUnix, 0).UTC(), minter.requests[0].RunDeadline)
			require.InDelta(t, test.wantTTL.Seconds(), minter.requests[0].TTL.Seconds(), 1)
		})
	}
}

func TestBeginRunRejectsInvalidDeadline(t *testing.T) {
	tests := map[string]time.Time{
		"expired":              time.Now().Add(-time.Second),
		"beyond runtime limit": time.Now().Add(2 * time.Minute),
	}
	for name, deadline := range tests {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			fixture, deployment, revision, usecase := servedRunAdmission(
				t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
			)
			cmd := webAppBeginRun(deployment, revision)
			cmd.DeadlineUnix = deadline.Unix()

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

			require.ErrorIs(t, err, biz.ErrInvalidArgument)
			require.Empty(t, minter.requests)
		})
	}
}

func TestBeginRunMarksAnonymousPublicWebAppSubjects(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Principal.Type = biz.RunPrincipalWebAppEndUser
	cmd.Principal.IsAnonymous = true

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.NoError(t, err)
	require.Len(t, minter.requests, 1)
	require.True(t, minter.requests[0].IsAnonymous)
}

func TestBeginRunRejectsServiceAPIRunWithoutUser(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Principal.Type = biz.RunPrincipalServiceAPIUser
	cmd.Principal.EndUserID = ""

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
	require.Empty(t, minter.requests)
}

func TestBeginRunInitializesConversationVariablesFromArtifact(t *testing.T) {
	fixture := newRunnerFileFixture(t)
	variableID := uuid.New()
	revision := fixture.createRevisionWithDSL(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow}, []byte(fmt.Sprintf(`workflow:
  features:
    opening_statement: Welcome to support.
  conversation_variables:
    - id: %s
      name: score
      description: Current score
      value_type: number
      value: 10
      selector: [conversation, score]
`, variableID)))
	deployment := fixture.serve(t, revision)
	usecase := fixture.admission(
		&recordingFileGrantRepo{grant: mintedFileGrant()},
		appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Chat = &biz.BeginChatTurnCmd{Query: "hello", TaskID: uuid.NewString()}

	admission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
	require.NoError(t, err)
	require.Len(t, admission.Chat.Variables, 1)
	require.NotEqual(t, variableID, admission.Chat.Variables[0].ID)
	require.Equal(t, "10", admission.Chat.Variables[0].Data)
	conversation, err := fixture.conversations.Get(t.Context(), refOf(deployment), admission.Chat.ConversationID)
	require.NoError(t, err)
	require.Equal(t, "Welcome to support.", conversation.Introduction)

	stored, err := fixture.variables.ListByConversation(
		t.Context(), refOf(deployment), admission.Chat.ConversationID,
	)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, admission.Chat.Variables[0].ID, stored[0].ID)
	require.Equal(t, "score", stored[0].Name)
	require.Equal(t, "number", stored[0].ValueType)
	require.Equal(t, "10", stored[0].Data)
	require.Equal(t, "Current score", *stored[0].Description)

	secondCmd := webAppBeginRun(deployment, revision)
	secondCmd.Chat = &biz.BeginChatTurnCmd{Query: "hello again", TaskID: uuid.NewString()}
	secondAdmission, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), secondCmd)
	require.NoError(t, err)
	require.Len(t, secondAdmission.Chat.Variables, 1)
	require.NotEqual(t, admission.Chat.ConversationID, secondAdmission.Chat.ConversationID)
	require.NotEqual(t, admission.Chat.Variables[0].ID, secondAdmission.Chat.Variables[0].ID)

	secondStored, err := fixture.variables.ListByConversation(
		t.Context(), refOf(deployment), secondAdmission.Chat.ConversationID,
	)
	require.NoError(t, err)
	require.Len(t, secondStored, 1)
	require.Equal(t, secondAdmission.Chat.Variables[0].ID, secondStored[0].ID)
}

func TestBeginRunRejectsConversationVariablesDeclaredTwice(t *testing.T) {
	fixture := newRunnerFileFixture(t)
	revision := fixture.createRevisionWithDSL(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow}, []byte(fmt.Sprintf(`workflow:
  conversation_variables:
    - id: %s
      name: score
      value_type: number
      value: 1
      selector: [conversation, score]
    - id: %s
      name: score
      value_type: number
      value: 2
      selector: [conversation, score]
`, uuid.New(), uuid.New())))
	deployment := fixture.serve(t, revision)
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	usecase := fixture.admission(minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})
	cmd := webAppBeginRun(deployment, revision)
	cmd.Chat = &biz.BeginChatTurnCmd{Query: "hello", TaskID: uuid.NewString()}

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.ErrorIs(t, err, dsl.ErrInvalidDSL)
	require.Empty(t, minter.requests)
}

func TestBeginRunRejectsInvalidConversationVariableDefault(t *testing.T) {
	fixture := newRunnerFileFixture(t)
	revision := fixture.createRevisionWithDSL(t, &biz.DeploymentTarget{Kind: appdeploy.KindChatflow}, []byte(fmt.Sprintf(`workflow:
  conversation_variables:
    - id: %s
      name: score
      description: Current score
      value_type: number
      value: not-a-number
      selector: [conversation, score]
`, uuid.New())))
	deployment := fixture.serve(t, revision)
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	usecase := fixture.admission(minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})
	cmd := webAppBeginRun(deployment, revision)
	cmd.Chat = &biz.BeginChatTurnCmd{Query: "hello", TaskID: uuid.NewString()}

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
	require.ErrorIs(t, err, dsl.ErrInvalidDSL)
	require.Empty(t, minter.requests)

	conversations, err := fixture.conversations.List(t.Context(), biz.ConversationListQuery{
		Ref:             refOf(deployment),
		FromEndUserID:   cmd.Principal.EndUserID,
		FromSubjectType: string(cmd.Principal.Type),
		SortBy:          biz.ConversationSortUpdatedAtDesc,
		Limit:           20,
	})
	require.NoError(t, err)
	require.Empty(t, conversations)
}

func TestBeginRunRaisesStrictFileFailures(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrRunFileNotFound}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Files = []biz.RunFileRef{{ID: uuid.New(), Kind: biz.RunFileKindTool}}

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.ErrorIs(t, err, biz.ErrRunFileNotFound)
}

func TestBeginRunRaisesAnUnavailableMintWhenTheRunNamedFiles(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrFileGrantUnavailable}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
	cmd := webAppBeginRun(deployment, revision)
	cmd.Files = []biz.RunFileRef{{ID: uuid.New(), Kind: biz.RunFileKindUpload}}

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

	require.ErrorIs(t, err, biz.ErrFileGrantUnavailable)
}

func TestBeginRunFailsClosedWhenAFilelessRunCannotMint(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrFileGrantUnavailable}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), webAppBeginRun(deployment, revision))

	require.ErrorIs(t, err, biz.ErrFileGrantUnavailable)
}

func TestBeginRunReturnsRejectedSubjects(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrInvalidArgument}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), webAppBeginRun(deployment, revision))

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

// A run grant lives exactly as long as the run it was cut for, so a run
// admitted late into a session must never inherit whatever is left of the
// grant an earlier run of the same subject was given.
func TestBeginRunNeverReusesARunGrantAcrossRuns(t *testing.T) {
	fileID := uuid.New()
	for name, files := range map[string][]biz.RunFileRef{
		"naming no file": nil,
		"naming a file":  {{ID: fileID, Kind: biz.RunFileKindUpload}},
	} {
		t.Run(name, func(t *testing.T) {
			minter := &recordingFileGrantRepo{
				grant: mintedFileGrant(biz.RunFile{ID: fileID, Kind: biz.RunFileKindUpload}),
			}
			fixture, deployment, revision, usecase := servedRunAdmission(
				t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
			)
			cmd := webAppBeginRun(deployment, revision)
			cmd.Files = files

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
			require.NoError(t, err)
			_, err = usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)
			require.NoError(t, err)

			require.Len(t, minter.requests, 2)
		})
	}
}

func TestBeginRunRejectsRevisionChangedDuringMinting(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture := newRunnerFileFixture(t)
	serving := fixture.createRevision(t, &biz.DeploymentTarget{ArtifactID: uuid.New()})
	deployment := fixture.serve(t, serving)
	deployment = fixture.undeployBetweenAdmissionReads(t, deployment)
	usecase := fixture.admission(minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute})

	_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), biz.BeginRunCmd{
		AssignedRevisionRef: biz.AssignedRevisionRef{
			DeploymentID:         deployment.ID,
			RevisionID:           serving.ID,
			AssignmentGeneration: deployment.Generation,
		},
		Principal: biz.RunPrincipal{
			Type:      biz.RunPrincipalWebAppEndUser,
			EndUserID: uuid.NewString(),
		},
		DeadlineUnix: time.Now().Add(time.Minute).Unix(),
	})

	require.ErrorIs(t, err, biz.ErrRevisionNotFound)
}

func TestBeginRunRejectsUnusableFileRefs(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture, deployment, revision, usecase := servedRunAdmission(
		t, minter, appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: time.Minute},
	)
	fileID := uuid.New()
	tests := map[string][]biz.RunFileRef{
		"unknown kind": {{ID: fileID, Kind: "attachment"}},
		"missing kind": {{ID: fileID}},
		"empty id":     {{Kind: biz.RunFileKindUpload}},
		"duplicate id": {{ID: fileID, Kind: biz.RunFileKindUpload}, {ID: fileID, Kind: biz.RunFileKindTool}},
	}
	for name, files := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := webAppBeginRun(deployment, revision)
			cmd.Files = files

			_, err := usecase.BeginRun(t.Context(), runnerScopeOf(fixture), cmd)

			require.ErrorIs(t, err, biz.ErrInvalidArgument)
		})
	}
	require.Empty(t, minter.requests)
}

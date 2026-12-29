package biz_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func mustMilliCPU(cores float64) appdeploy.MilliCPU {
	return appdeploy.MilliCPU(math.Round(cores * float64(appdeploy.MilliCPUPerCore)))
}

type testAPIKeyRepo struct {
	biz.APIKeyRepo
	keys                 []*biz.APIKey
	listByEnvironmentErr error
	listByDeploymentErr  error
	listedEnvironments   []uuid.UUID
	listedRefs           []biz.DeploymentRef
}

type testEnvironmentAPISettingRepo struct {
	biz.EnvironmentAPISettingRepo
	setting *biz.EnvironmentAPISetting
}

func (r *testEnvironmentAPISettingRepo) Get(context.Context, biz.DeploymentRef) (*biz.EnvironmentAPISetting, error) {
	if r.setting == nil {
		return nil, biz.ErrEnvironmentAPISettingNotFound
	}
	return r.setting, nil
}

func (r *testAPIKeyRepo) ListByEnvironment(_ context.Context, environmentID uuid.UUID) ([]*biz.APIKey, error) {
	r.listedEnvironments = append(r.listedEnvironments, environmentID)
	if r.listByEnvironmentErr != nil {
		return nil, r.listByEnvironmentErr
	}
	return r.keys, nil
}

func (r *testAPIKeyRepo) DeleteByEnvironment(context.Context, uuid.UUID) error {
	return nil
}

func (r *testAPIKeyRepo) ListByDeployment(_ context.Context, ref biz.DeploymentRef) ([]*biz.APIKey, error) {
	r.listedRefs = append(r.listedRefs, ref)
	if r.listByDeploymentErr != nil {
		return nil, r.listByDeploymentErr
	}
	return r.keys, nil
}

type recordingRouteCache struct {
	generation    int64
	primed        []apprunnerroute.APITokenResolution
	discarded     []apprunnerroute.APITokenResolution
	invalidated   []string
	operations    []string
	invalidateErr error
	generationErr error
	bumpErr       error
}

// SetRoute mirrors the redis conditional set: a route fenced on a generation
// older than the current one is discarded instead of stored.
func (c *recordingRouteCache) SetRoute(_ context.Context, _ string, resolution apprunnerroute.APITokenResolution) error {
	if resolution.RouteEpoch < c.generation {
		c.discarded = append(c.discarded, resolution)
		return nil
	}
	c.primed = append(c.primed, resolution)
	return nil
}

// SetRouteIfAbsent mirrors the redis SETNX: an entry already primed wins.
func (c *recordingRouteCache) SetRouteIfAbsent(_ context.Context, _ string, resolution apprunnerroute.APITokenResolution) error {
	if len(c.primed) > 0 {
		c.discarded = append(c.discarded, resolution)
		return nil
	}
	c.primed = append(c.primed, resolution)
	return nil
}

func (c *recordingRouteCache) RouteEpoch(context.Context, biz.DeploymentRef) (int64, error) {
	if c.generationErr != nil {
		return 0, c.generationErr
	}
	return c.generation, nil
}

func (*recordingRouteCache) AdvanceRouteEpoch(context.Context, biz.DeploymentRef, int64) error {
	return nil
}

func (c *recordingRouteCache) BumpRouteEpoch(context.Context, biz.DeploymentRef) error {
	c.operations = append(c.operations, "bump")
	if c.bumpErr != nil {
		return c.bumpErr
	}
	c.generation++
	return nil
}

func (c *recordingRouteCache) InvalidateRoute(_ context.Context, token string) error {
	c.operations = append(c.operations, "invalidate:"+token)
	if c.invalidateErr != nil {
		return c.invalidateErr
	}
	c.invalidated = append(c.invalidated, token)
	return nil
}

func (c *recordingRouteCache) InvalidateEntries(_ context.Context, entries []string) error {
	for _, entry := range entries {
		c.operations = append(c.operations, "invalidate-entry:"+entry)
		if c.invalidateErr != nil {
			return c.invalidateErr
		}
		c.invalidated = append(c.invalidated, entry)
	}
	return nil
}

func (*recordingRouteCache) PutRevocation(
	_ context.Context,
	_ biz.RouteRevocationID,
	tokens []string,
) ([]string, error) {
	return revocationEntries(tokens), nil
}

func (*recordingRouteCache) FindRevocation(context.Context, biz.RouteRevocationID) ([]string, error) {
	return nil, nil
}

func (*recordingRouteCache) DeleteRevocation(context.Context, biz.RouteRevocationID) error {
	return nil
}

func newTestAPIKeyUsecase(t *testing.T, repo biz.APIKeyRepo) *biz.APIKeyUsecase {
	t.Helper()
	td := newTestData(t)
	return biz.NewAPIKeyUsecase(repo, appdeploydata.NewEnvironmentRepo(td.enterprise), &recordingRouteCache{}, discardLogger())
}

func newRecordingRouteUsecase(t *testing.T) (*biz.APITokenRouteUsecase, *testAPIKeyRepo, *recordingRouteCache) {
	t.Helper()
	td := newTestData(t)
	repo := &testAPIKeyRepo{keys: []*biz.APIKey{{Token: "app-cached-route"}}}
	cache := &recordingRouteCache{}
	apiKeys := biz.NewAPIKeyUsecase(repo, appdeploydata.NewEnvironmentRepo(td.enterprise), cache, discardLogger())
	return biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		APIKeys:     apiKeys,
		APISettings: &testEnvironmentAPISettingRepo{},
		RouteCache:  cache,
		Logger:      discardLogger(),
	}), repo, cache
}

func setEnvironmentAPISettingInTx(
	t *testing.T,
	repo biz.EnvironmentAPISettingRepo,
	ref biz.DeploymentRef,
	enabled bool,
) *biz.EnvironmentAPISetting {
	t.Helper()
	var setting *biz.EnvironmentAPISetting
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, settings biz.EnvironmentAPISettingTxRepo) error {
		var err error
		setting, err = settings.SetEnabled(ctx, ref, enabled)
		return err
	}))
	return setting
}

func storedRevisions(
	t *testing.T,
	enterprise basedata.EnterpriseClient,
	deploymentID uuid.UUID,
) []*enterpriseent.DeploymentRevision {
	t.Helper()
	rows, err := (*enterpriseent.Client)(enterprise).DeploymentRevision.Query().
		Where(entrevision.DeploymentID(deploymentID)).
		All(t.Context())
	require.NoError(t, err)
	return rows
}

// currentGeneration reads the generation a receipt has to name to clear the
// fence. Claiming a candidate revision and committing one each bump it, so a
// deployment captured before either is already stale.
func currentGeneration(t *testing.T, deployments biz.DeploymentRepo, deploymentID uuid.UUID) int64 {
	t.Helper()
	deployment, err := deployments.Get(t.Context(), deploymentID)
	require.NoError(t, err)
	return deployment.Generation
}

var errBoom = errors.New("boom")

type testData struct {
	enterprise basedata.EnterpriseClient
	logger     *slog.Logger
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestData(t *testing.T) *testData {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	enterprise, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*enterpriseent.Client)(enterprise).Close()) })
	return &testData{
		enterprise: enterprise,
		logger:     discardLogger(),
	}
}

func newDifyAppTestClient(t *testing.T) basedata.DifyClient {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)
	database, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	_, err = database.Exec(`CREATE TABLE apps (
		id text PRIMARY KEY,
		tenant_id text NOT NULL,
		name text NOT NULL,
		description text DEFAULT '',
		mode text NOT NULL,
		icon_type text,
		icon text,
		icon_background text,
		app_model_config_id text,
		workflow_id text,
		status text DEFAULT 'normal',
		enable_site bool DEFAULT false,
		enable_api bool DEFAULT false,
		api_rpm integer DEFAULT 0,
		api_rph integer DEFAULT 0,
		is_demo bool DEFAULT false,
		is_public bool DEFAULT false,
		is_universal bool DEFAULT false,
		tracing text,
		max_active_requests integer,
		created_by text,
		created_at datetime,
		updated_by text,
		updated_at datetime,
		use_icon_as_answer_icon bool DEFAULT false
	)`)
	require.NoError(t, err)
	client, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*difyent.Client)(client).Close()) })
	return client
}

// newDifyInteractionTestClient creates the Dify tables the built-in application
// interaction reads. Their Ent schemas are annotated Skip, because Dify owns
// them, so the migrator will not create them.
func newDifyInteractionTestClient(t *testing.T) basedata.DifyClient {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	require.NoError(t, err)
	database, err := sql.Open("sqlite3", source)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	for _, statement := range []string{
		`CREATE TABLE apps (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			mode text NOT NULL
		)`,
		`CREATE TABLE workflow_runs (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text NOT NULL,
			workflow_id text NOT NULL,
			type text NOT NULL,
			triggered_from text NOT NULL,
			status text NOT NULL,
			error text,
			elapsed_time real NOT NULL DEFAULT 0,
			total_tokens integer NOT NULL DEFAULT 0,
			total_steps integer DEFAULT 0,
			created_by_role text NOT NULL,
			created_by text NOT NULL,
			created_at datetime NOT NULL
		)`,
		`CREATE TABLE workflow_app_logs (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text NOT NULL,
			workflow_id text NOT NULL,
			workflow_run_id text NOT NULL,
			created_from text NOT NULL,
			created_by_role text NOT NULL,
			created_by text NOT NULL,
			created_at datetime NOT NULL
		)`,
		`CREATE TABLE end_users (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text,
			type text NOT NULL,
			external_user_id text,
			name text,
			is_anonymous bool NOT NULL DEFAULT true,
			session_id text NOT NULL DEFAULT '',
			created_at datetime,
			updated_at datetime
		)`,
		`CREATE TABLE workflows (
			id text PRIMARY KEY,
			tenant_id text NOT NULL,
			app_id text NOT NULL,
			type text NOT NULL,
			version text NOT NULL,
			version_number integer,
			graph text,
			marked_name text DEFAULT '',
			marked_comment text DEFAULT '',
			environment_variables text DEFAULT '{}',
			created_by text,
			created_at datetime,
			updated_by text,
			updated_at datetime
		)`,
		`CREATE TABLE messages (
			id text PRIMARY KEY,
			app_id text NOT NULL,
			message_tokens integer NOT NULL DEFAULT 0,
			answer_tokens integer NOT NULL DEFAULT 0,
			provider_response_latency real NOT NULL DEFAULT 0,
			status text NOT NULL DEFAULT 'normal',
			error text,
			invoke_from text,
			from_end_user_id text,
			from_account_id text,
			created_at datetime NOT NULL,
			workflow_run_id text,
			app_mode text
		)`,
	} {
		_, err = database.Exec(statement)
		require.NoError(t, err)
	}
	client, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*difyent.Client)(client).Close()) })
	return client
}

func createEnvironmentInTx(
	t *testing.T,
	repo biz.EnvironmentRepo,
	environment *biz.Environment,
	cpuLimit int,
) {
	t.Helper()
	limit, err := appdeploy.MilliCPUFromCores(cpuLimit)
	require.NoError(t, err)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txEnvironments biz.EnvironmentTxRepo) error {
		return txEnvironments.Create(ctx, environment, limit)
	}))
}

func createDeployment(
	t *testing.T,
	repo biz.DeploymentRepo,
	ref biz.DeploymentRef,
) *biz.Deployment {
	t.Helper()
	deployment := biz.NewDeployment(ref, time.Now().UTC())
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
	stored, err := repo.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	return stored
}

func createArtifactInTx(
	t *testing.T,
	repo biz.ArtifactRepo,
	tenantID, appID uuid.UUID,
	artifact *appdeploy.Artifact,
) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txArtifacts biz.ArtifactTxRepo) error {
		var err error
		id, err = txArtifacts.Create(ctx, tenantID, appID, artifact)
		return err
	}))
	return id
}

func createDefaultEnvironmentWebAppSettingInTx(
	t *testing.T,
	repo biz.EnvironmentWebAppSettingRepo,
	setting *biz.EnvironmentWebAppSetting,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.EnvironmentWebAppSettingTxRepo) error {
		return tx.CreateDefault(ctx, setting)
	}))
}

func getOrCreateRunnerInTx(
	t *testing.T,
	repo biz.RunnerRepo,
	cmd biz.CreateRunnerCmd,
) *biz.Runner {
	t.Helper()
	var runner *biz.Runner
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txRunners biz.RunnerTxRepo) error {
		var err error
		runner, err = txRunners.GetOrCreate(ctx, cmd)
		return err
	}))
	return runner
}

func createRevisionRetirementInTx(
	t *testing.T,
	repo biz.RevisionRetirementRepo,
	retirement *biz.RevisionRetirement,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txRetirements biz.RevisionRetirementTxRepo) error {
		return txRetirements.Create(ctx, retirement)
	}))
}

func createRevisionAndAdmitInTx(
	t *testing.T,
	revisions biz.DeploymentRevisionRepo,
	deployments biz.DeploymentRepo,
	revision *biz.DeploymentRevision,
	cmd biz.AdmitCandidateCmd,
	licenseCPULimit int,
) {
	t.Helper()
	limit, err := appdeploy.MilliCPUFromCores(licenseCPULimit)
	require.NoError(t, err)
	require.NoError(t, basedata.WithTx2(t.Context(), revisions, deployments, func(
		ctx context.Context,
		txRevisions biz.DeploymentRevisionTxRepo,
		txDeployments biz.DeploymentTxRepo,
	) error {
		if err := txRevisions.Create(ctx, revision, nil, nil); err != nil {
			return err
		}
		return txDeployments.AdmitCandidate(ctx, cmd, limit)
	}))
}

func createRevisionInTx(
	t *testing.T,
	repo biz.DeploymentRevisionRepo,
	revision *biz.DeploymentRevision,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Create(ctx, revision, nil, nil)
	}))
}

func markCandidateReady(
	t *testing.T,
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	revision *biz.DeploymentRevision,
) {
	t.Helper()
	deployment, err := deployments.Get(t.Context(), revision.DeploymentID)
	require.NoError(t, err)
	applied, err := revisions.MarkReady(t.Context(), biz.MarkRevisionReadyCmd{
		RevisionID:           revision.ID,
		DeploymentID:         revision.DeploymentID,
		AssignmentGeneration: deployment.Generation,
	})
	require.NoError(t, err)
	require.True(t, applied)
}

// forceRevisionReady writes READY behind the repository so fixtures can shape
// revisions the production CAS would refuse, orphans above all.
func forceRevisionReady(t *testing.T, enterprise basedata.EnterpriseClient, revisionID uuid.UUID) {
	t.Helper()
	require.NoError(t, (*enterpriseent.Client)(enterprise).DeploymentRevision.UpdateOneID(revisionID).
		SetStatus(appdeploy.RevisionStatusReady).
		Exec(t.Context()))
}

func failRevisionInTx(ctx context.Context, repo biz.DeploymentRevisionRepo, cmd biz.FailRevisionCmd) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Fail(ctx, cmd)
	})
}

func succeedRevisionInTx(ctx context.Context, repo biz.DeploymentRevisionRepo, cmd biz.SucceedRevisionCmd) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.Succeed(ctx, cmd)
	})
}

func succeedDeploymentOperationInTx(
	ctx context.Context,
	repo biz.DeploymentOperationRepo,
	cmd biz.FinalizeDeploymentOperationCmd,
) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, txOperations biz.DeploymentOperationTxRepo) error {
		return txOperations.Succeed(ctx, cmd)
	})
}

func admitCandidateInTx(
	t *testing.T,
	repo biz.DeploymentRepo,
	cmd biz.AdmitCandidateCmd,
	licenseCPULimit int,
) {
	t.Helper()
	limit, err := appdeploy.MilliCPUFromCores(licenseCPULimit)
	require.NoError(t, err)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.AdmitCandidate(ctx, cmd, limit)
	}))
}

func mustDeploymentTransition(
	t *testing.T,
	transition biz.DeploymentTransition,
	err error,
) biz.DeploymentTransition {
	t.Helper()
	require.NoError(t, err)
	return transition
}

func admitCandidateTransition(
	t *testing.T,
	deployment *biz.Deployment,
	candidateRevisionID uuid.UUID,
) biz.DeploymentTransition {
	t.Helper()
	transition, err := deployment.ControlState().AdmitCandidate(candidateRevisionID)
	require.NoError(t, err)
	return transition
}

func closeDeploymentAdmission(
	t *testing.T,
	repo biz.DeploymentRepo,
	deployment *biz.Deployment,
) bool {
	t.Helper()
	transition, err := deployment.ControlState().CloseAdmission()
	transition = mustDeploymentTransition(t, transition, err)
	closed := applyDeploymentTransitionInTx(t, repo, deployment.ID, transition)
	if closed {
		committed, getErr := repo.Get(t.Context(), deployment.ID)
		require.NoError(t, getErr)
		*deployment = *committed
	}
	return closed
}

func applyDeploymentTransitionInTx(
	t *testing.T,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) bool {
	t.Helper()
	var applied bool
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		applied, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	}))
	return applied
}

func clearCandidateInTx(
	t *testing.T,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) bool {
	t.Helper()
	var cleared bool
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		cleared, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	}))
	return cleared
}

func commitCandidateInTx(
	t *testing.T,
	repo biz.DeploymentRepo,
	deploymentID uuid.UUID,
	transition biz.DeploymentTransition,
) bool {
	t.Helper()
	var committed bool
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		var err error
		committed, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, biz.SubTransitions{})
		return err
	}))
	return committed
}

func deleteRevisionsByDeploymentsInTx(
	t *testing.T,
	repo biz.DeploymentRevisionRepo,
	deploymentIDs []uuid.UUID,
) {
	t.Helper()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, txRevisions biz.DeploymentRevisionTxRepo) error {
		return txRevisions.DeleteByDeployments(ctx, deploymentIDs)
	}))
}

type noopConvergeRequester struct{}

func (noopConvergeRequester) RequestEnvironmentConverge(uuid.UUID) {}

var testRuntimePolicy = appdeploy.RuntimePolicy{
	WorkflowMaxExecutionTime:  20 * time.Minute,
	WorkflowMaxExecutionSteps: appdeploy.DefaultWorkflowMaxExecutionSteps,
}

type staleGenerationDeploymentRepo struct {
	biz.DeploymentRepo
}

func (r staleGenerationDeploymentRepo) LoadLifecycleSnapshot(
	ctx context.Context,
	deploymentID uuid.UUID,
) (biz.LifecycleSnapshot, error) {
	snapshot, err := r.DeploymentRepo.LoadLifecycleSnapshot(ctx, deploymentID)
	if err != nil {
		return biz.LifecycleSnapshot{}, err
	}
	snapshot.Control.Generation--
	return snapshot, nil
}

func applyPreparationReport(
	t *testing.T,
	lifecycle *biz.DeploymentLifecycle,
	deployments biz.DeploymentRepo,
	report biz.PreparationReceipt,
) (biz.LifecycleResult, error) {
	t.Helper()
	snapshot, err := deployments.LoadLifecycleSnapshot(t.Context(), report.DeploymentID)
	require.NoError(t, err)
	return lifecycle.ApplyPreparationReport(t.Context(), snapshot, report)
}

func createTestArtifact(t *testing.T, artifacts biz.ArtifactRepo, deployment *biz.Deployment) uuid.UUID {
	t.Helper()
	artifact := &appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("app: {}\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	return createArtifactInTx(t, artifacts, deployment.TenantID, deployment.AppID, artifact)
}

func createTestDeployingOperation(
	t *testing.T,
	operations biz.DeploymentOperationRepo,
	deployment *biz.Deployment,
	environment *biz.Environment,
	revision *biz.DeploymentRevision,
) {
	t.Helper()
	sourceVersionID := uuid.New()
	var sourceVersion *string
	operationType := biz.DeploymentOperationTypeUndeploy
	if !revision.IsUndeploy() {
		sourceVersionID = revision.Target.SourceVersionID
		version := "v1"
		sourceVersion = &version
		operationType = biz.DeploymentOperationTypeDeploy
	}
	operatorID := uuid.New()
	operation := &biz.DeploymentOperation{
		ID:              revision.OperationID,
		TenantID:        deployment.TenantID,
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           deployment.AppID,
		AppName:         "app",
		EnvironmentID:   environment.ID,
		SourceVersionID: sourceVersionID,
		Type:            operationType,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     revision.CreatedAt,
	}
	require.NoError(t, operations.CreateProcessing(t.Context(), operation))
	environmentName := environment.Name
	require.NoError(t, operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID: revision.OperationID,
		Snapshot: biz.DeploymentOperationSnapshot{
			EnvironmentName: &environmentName,
			SourceVersion:   sourceVersion,
		},
		StartedAt: revision.CreatedAt,
	}))
}

func newTestRevision(deploymentID, artifactID uuid.UUID) *biz.DeploymentRevision {
	sourceVersionID := uuid.New()
	return &biz.DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deploymentID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusPreparing,
		Target: &biz.DeploymentTarget{
			ArtifactID:      artifactID,
			SourceVersionID: sourceVersionID,
			Kind:            appdeploy.KindWorkflow,
		},
		CreatedAt: time.Now().UTC(),
	}
}

func newTestUndeployRevision(deploymentID uuid.UUID) *biz.DeploymentRevision {
	return &biz.DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deploymentID,
		OperationID:  uuid.New(),
		Status:       appdeploy.RevisionStatusReady,
		CreatedAt:    time.Now().UTC(),
	}
}

type failingAdmitCandidateRepo struct {
	biz.DeploymentRepo
	err error
}

func (r *failingAdmitCandidateRepo) AttachTx(tx basedata.Transaction) (basedata.AttachableTransactionalRepository[biz.DeploymentTxRepo], error) {
	attached, err := r.DeploymentRepo.AttachTx(tx)
	if err != nil {
		return nil, err
	}
	return &failingAdmitCandidateTxRepo{
		AttachableTransactionalRepository: attached,
		DeploymentTxRepo:                  attached.Unwrap(),
		err:                               r.err,
	}, nil
}

type failingAdmitCandidateTxRepo struct {
	basedata.AttachableTransactionalRepository[biz.DeploymentTxRepo]
	biz.DeploymentTxRepo
	err error
}

func (r *failingAdmitCandidateTxRepo) Unwrap() biz.DeploymentTxRepo { return r }

func (r *failingAdmitCandidateTxRepo) AdmitCandidate(context.Context, biz.AdmitCandidateCmd, appdeploy.MilliCPU) error {
	return r.err
}

func newTestDeploymentLifecycle(
	deployments biz.DeploymentRepo,
	revisions biz.DeploymentRevisionRepo,
	operations biz.DeploymentOperationRepo,
	artifacts biz.ArtifactRepo,
	runners biz.RunnerRepo,
	routes *biz.APITokenRouteUsecase,
) *biz.DeploymentLifecycle {
	return biz.NewDeploymentLifecycle(biz.DeploymentLifecycleParams{
		Deployments: deployments,
		Revisions:   revisions,
		Operations:  operations,
		Artifacts:   artifacts,
		Runners:     runners,
		Routes:      routes,
		Logger:      discardLogger(),
	})
}

package biz_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

type webAppRouteAuthorizer struct {
	activeTenantMember bool
	inAnyGroup         bool
}

type webAppRouteEndUserRepo struct {
	err error
}

func (r webAppRouteEndUserRepo) GetEndUserByID(
	_ context.Context,
	tenantID, appID, endUserID uuid.UUID,
) (*biz.WebAppEndUser, error) {
	if r.err != nil {
		return nil, r.err
	}
	return &biz.WebAppEndUser{
		ID: endUserID, TenantID: tenantID, AppID: appID, Type: biz.EndUserTypeBrowser,
	}, nil
}

func (r webAppRouteEndUserRepo) GetOrCreateEndUserByType(
	_ context.Context,
	params biz.GetOrCreateEndUserByTypeParams,
) (*biz.WebAppEndUser, error) {
	if r.err != nil {
		return nil, r.err
	}
	return &biz.WebAppEndUser{
		ID: uuid.New(), TenantID: params.TenantID, AppID: params.AppID,
		Type: params.Type, SessionID: params.UserID, IsAnonymous: params.IsAnonymous,
	}, nil
}

func TestWebAppRouteUsecase_IssuePassportPropagatesEndUserFailure(t *testing.T) {
	repoErr := errors.New("dify database unavailable")
	passports, err := biz.NewWebAppPassportUsecase(
		biz.WebAppPassportSigningKey(testWebAppPassportSigningKey),
		biz.DifyWebAppLoginSigningKey(testDifyWebAppSigningKey),
		biz.WebAppPassportTTL(time.Hour),
		webAppRouteEndUserRepo{err: repoErr},
	)
	require.NoError(t, err)
	uc := biz.NewWebAppAccessUsecase(nil, passports, webAppRouteAuthorizer{})
	setting := &biz.EnvironmentWebAppSetting{
		ID: uuid.New(), TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New(),
		Enabled: true, Mode: access.ModePublic,
	}

	issued, err := uc.IssuePassport(t.Context(), setting, biz.WebAppVisitorCredentials{}, uuid.NewString())

	require.ErrorIs(t, err, repoErr)
	require.Empty(t, issued.Decision)
}

func (a webAppRouteAuthorizer) IsActiveTenantMember(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return a.activeTenantMember, nil
}

func (a webAppRouteAuthorizer) IsAccountInAnyGroup(context.Context, uuid.UUID, []uuid.UUID) (bool, error) {
	return a.inAnyGroup, nil
}

func TestWebAppRouteUsecase_Resolve(t *testing.T) {
	accountID := uuid.New()
	listedAccountID := uuid.New()
	groupID := uuid.New()

	tests := []struct {
		name               string
		settingErr         error
		enabled            bool
		mode               access.Mode
		subjects           []biz.EnvironmentWebAppACL
		passportAuthType   string
		accountID          uuid.UUID
		activeTenantMember bool
		inAnyGroup         bool
		deploymentKind     string
		wantDecision       apprunnerroute.WebAppDecision
		wantRoute          bool
	}{
		{
			name:         "web app not found",
			settingErr:   biz.ErrEnvironmentWebAppSettingNotFound,
			wantDecision: apprunnerroute.WebAppNotFound,
		},
		{
			name:         "web app disabled",
			wantDecision: apprunnerroute.WebAppDisabled,
		},
		{
			name:             "passport invalid",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "invalid",
			wantDecision:     apprunnerroute.WebAppPassportInvalid,
		},
		{
			name:             "private all denies non-member",
			enabled:          true,
			mode:             access.ModePrivateAll,
			passportAuthType: "internal",
			accountID:        accountID,
			wantDecision:     apprunnerroute.WebAppAccessDenied,
		},
		{
			name:    "private denies non-listed account",
			enabled: true,
			mode:    access.ModePrivate,
			subjects: []biz.EnvironmentWebAppACL{{
				SubjectType: access.SubjectTypeAccount,
				SubjectID:   listedAccountID,
			}},
			passportAuthType: "internal",
			accountID:        accountID,
			wantDecision:     apprunnerroute.WebAppAccessDenied,
		},
		{
			name:    "private denies inactive listed account",
			enabled: true,
			mode:    access.ModePrivate,
			subjects: []biz.EnvironmentWebAppACL{{
				SubjectType: access.SubjectTypeAccount,
				SubjectID:   accountID,
			}},
			passportAuthType: "internal",
			accountID:        accountID,
			wantDecision:     apprunnerroute.WebAppAccessDenied,
		},
		{
			name:    "private denies inactive group member",
			enabled: true,
			mode:    access.ModePrivate,
			subjects: []biz.EnvironmentWebAppACL{{
				SubjectType: access.SubjectTypeGroup,
				SubjectID:   groupID,
			}},
			passportAuthType: "internal",
			accountID:        accountID,
			inAnyGroup:       true,
			wantDecision:     apprunnerroute.WebAppAccessDenied,
		},
		{
			name:             "sso verified allows external subject",
			enabled:          true,
			mode:             access.ModeSSOVerified,
			passportAuthType: "external",
			deploymentKind:   "serving",
			wantDecision:     apprunnerroute.WebAppAllow,
			wantRoute:        true,
		},
		{
			name:             "public allows anonymous",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "serving",
			wantDecision:     apprunnerroute.WebAppAllow,
			wantRoute:        true,
		},
		{
			name:               "private all allows active tenant member",
			enabled:            true,
			mode:               access.ModePrivateAll,
			passportAuthType:   "internal",
			accountID:          accountID,
			activeTenantMember: true,
			deploymentKind:     "serving",
			wantDecision:       apprunnerroute.WebAppAllow,
			wantRoute:          true,
		},
		{
			name:    "private allows listed account",
			enabled: true,
			mode:    access.ModePrivate,
			subjects: []biz.EnvironmentWebAppACL{{
				SubjectType: access.SubjectTypeAccount,
				SubjectID:   accountID,
			}},
			passportAuthType:   "internal",
			accountID:          accountID,
			activeTenantMember: true,
			deploymentKind:     "serving",
			wantDecision:       apprunnerroute.WebAppAllow,
			wantRoute:          true,
		},
		{
			name:    "private allows group member",
			enabled: true,
			mode:    access.ModePrivate,
			subjects: []biz.EnvironmentWebAppACL{{
				SubjectType: access.SubjectTypeGroup,
				SubjectID:   groupID,
			}},
			passportAuthType:   "internal",
			accountID:          accountID,
			activeTenantMember: true,
			inAnyGroup:         true,
			deploymentKind:     "serving",
			wantDecision:       apprunnerroute.WebAppAllow,
			wantRoute:          true,
		},
		{
			name:             "missing deployment is not deployed",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "missing",
			wantDecision:     apprunnerroute.WebAppNotDeployed,
			wantRoute:        true,
		},
		{
			name:             "deployment without serving revision is undeployed",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "undeployed",
			wantDecision:     apprunnerroute.WebAppUndeployed,
			wantRoute:        true,
		},
		{
			name:             "closed deployment without serving revision is not ready",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "cutover",
			wantDecision:     apprunnerroute.WebAppNotReady,
			wantRoute:        true,
		},
		{
			name:             "upgrade continues serving current version",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "upgrade",
			wantDecision:     apprunnerroute.WebAppAllow,
			wantRoute:        true,
		},
		{
			name:             "closed upgrade is not ready",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "closed-upgrade",
			wantDecision:     apprunnerroute.WebAppNotReady,
			wantRoute:        true,
		},
		{
			name:             "undeploy continues serving current version",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "undeploying",
			wantDecision:     apprunnerroute.WebAppAllow,
			wantRoute:        true,
		},
		{
			name:             "closed undeploy is not ready",
			enabled:          true,
			mode:             access.ModePublic,
			passportAuthType: "public",
			deploymentKind:   "closed-undeploying",
			wantDecision:     apprunnerroute.WebAppNotReady,
			wantRoute:        true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setting := &biz.EnvironmentWebAppSetting{
				ID:            uuid.New(),
				TenantID:      uuid.New(),
				AppID:         uuid.New(),
				EnvironmentID: uuid.New(),
				AppCode:       "web-app",
				Enabled:       tt.enabled,
				Mode:          tt.mode,
				Subjects:      tt.subjects,
			}
			passports := newWebAppPassportUsecase(t)
			passport := issueWebAppRoutePassport(t, passports, setting, tt.passportAuthType, tt.accountID)
			settings, environments, deployments, revisions := newWebAppRouteTestRepos(t, setting, tt.settingErr, tt.deploymentKind)
			uc := biz.NewWebAppRouteUsecase(biz.WebAppRouteUsecaseParams{
				Access: biz.NewWebAppAccessUsecase(settings, passports, webAppRouteAuthorizer{
					activeTenantMember: tt.activeTenantMember,
					inAnyGroup:         tt.inAnyGroup,
				}),
				Routes: biz.NewDeploymentRouteProjector(environments, deployments, revisions, nil),
				Issuer: biz.NewFileGrantIssuer(&recordingFileGrantRepo{grant: mintedFileGrant()}, biz.WebAppPassportTTL(time.Hour)),
				Logger: discardLogger(),
			})

			got, err := uc.Resolve(t.Context(), setting.AppCode, passport)
			require.NoError(t, err)
			require.Equal(t, tt.wantDecision, got.Decision)
			if !tt.wantRoute {
				require.Nil(t, got.Route)
				return
			}
			require.NotNil(t, got.Route)
			require.Equal(t, setting.EnvironmentID.String(), got.Route.EnvironmentID)
			require.NotEmpty(t, got.UserID)
			require.Equal(t, runtimeidentity.UserFromEndUser, got.UserFrom)
			require.Equal(t, runtimeidentity.UserAuthType(tt.passportAuthType), got.UserAuthType)
		})
	}
}

func TestWebAppRouteUsecase_UpgradeKeepsServingAssignmentGeneration(t *testing.T) {
	setting := &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
		AppCode:       "web-app",
		Enabled:       true,
		Mode:          access.ModePublic,
	}
	passports := newWebAppPassportUsecase(t)
	passport := issueWebAppRoutePassport(t, passports, setting, "public", uuid.Nil)
	settings, environments, deployments, revisions := newWebAppRouteTestRepos(t, setting, nil, "upgrade")
	uc := biz.NewWebAppRouteUsecase(biz.WebAppRouteUsecaseParams{
		Access: biz.NewWebAppAccessUsecase(settings, passports, webAppRouteAuthorizer{}),
		Routes: biz.NewDeploymentRouteProjector(environments, deployments, revisions, nil),
		Issuer: biz.NewFileGrantIssuer(&recordingFileGrantRepo{grant: mintedFileGrant()}, biz.WebAppPassportTTL(time.Hour)),
		Logger: discardLogger(),
	})

	got, err := uc.Resolve(t.Context(), setting.AppCode, passport)
	require.NoError(t, err)
	require.Equal(t, apprunnerroute.WebAppAllow, got.Decision)
	require.NotNil(t, got.Route)

	deployment, err := deployments.GetByRef(t.Context(), setting.DeploymentRef())
	require.NoError(t, err)
	require.NotNil(t, deployment.ServingRevisionID)
	serving, err := revisions.Get(t.Context(), *deployment.ServingRevisionID)
	require.NoError(t, err)
	require.Greater(t, deployment.Generation, serving.ServingAssignmentGeneration)
	require.Equal(t, serving.ServingAssignmentGeneration, got.Route.AssignmentGeneration)
}

func issueWebAppRoutePassport(
	t *testing.T,
	passports *biz.WebAppPassportUsecase,
	setting *biz.EnvironmentWebAppSetting,
	authType string,
	accountID uuid.UUID,
) string {
	t.Helper()
	switch authType {
	case "public":
		return mintWebAppRoutePassport(t, passports, setting, access.ModePublic, "")
	case "internal":
		return mintWebAppRoutePassport(t, passports, setting, access.ModePrivateAll, signDifyWebAppLoginToken(t, accountID.String()))
	case "external":
		return mintWebAppRoutePassport(t, passports, setting, access.ModeSSOVerified, signDifyWebAppExternalLoginToken(t, uuid.NewString()))
	case "invalid":
		return "invalid"
	default:
		return ""
	}
}

func mintWebAppRoutePassport(
	t *testing.T,
	passports *biz.WebAppPassportUsecase,
	setting *biz.EnvironmentWebAppSetting,
	mode access.Mode,
	loginToken string,
) string {
	t.Helper()
	minting := *setting
	minting.Enabled = true
	minting.Mode = mode
	minting.Subjects = nil
	uc := biz.NewWebAppAccessUsecase(nil, passports, webAppRouteAuthorizer{activeTenantMember: true})
	issued, err := uc.IssuePassport(t.Context(), &minting, biz.WebAppVisitorCredentials{DifyLoginToken: loginToken}, "")
	require.NoError(t, err)
	require.Equal(t, apprunnerroute.WebAppAllow, issued.Decision)
	return issued.Token
}

const (
	testWebAppPassportSigningKey = "webapp-passport-test-signing-key"
	testDifyWebAppSigningKey     = "dify-webapp-test-signing-key"
)

func newWebAppPassportUsecase(t *testing.T) *biz.WebAppPassportUsecase {
	t.Helper()
	uc, err := biz.NewWebAppPassportUsecase(
		biz.WebAppPassportSigningKey(testWebAppPassportSigningKey),
		biz.DifyWebAppLoginSigningKey(testDifyWebAppSigningKey),
		biz.WebAppPassportTTL(time.Hour),
		webAppRouteEndUserRepo{},
	)
	require.NoError(t, err)
	return uc
}

func signDifyWebAppLoginToken(t *testing.T, userID string) string {
	t.Helper()
	return signDifyWebAppToken(t, jwt.MapClaims{
		"sub":          "Web API Passport",
		"user_id":      userID,
		"end_user_id":  uuid.NewString(),
		"session_id":   "account@example.com",
		"token_source": "webapp_login_token",
		"auth_type":    "internal",
		"exp":          time.Now().Add(time.Hour).Unix(),
	})
}

func signDifyWebAppExternalLoginToken(t *testing.T, endUserID string) string {
	t.Helper()
	return signDifyWebAppToken(t, jwt.MapClaims{
		"sub":          "Web API Passport",
		"user_id":      "sso_external_user",
		"session_id":   "external@example.com",
		"end_user_id":  endUserID,
		"token_source": "webapp_login_token",
		"auth_type":    "external",
		"exp":          time.Now().Add(time.Hour).Unix(),
	})
}

func signDifyWebAppToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).
		SignedString([]byte(testDifyWebAppSigningKey))
	require.NoError(t, err)
	return signed
}

func newWebAppRouteTestRepos(
	t *testing.T,
	setting *biz.EnvironmentWebAppSetting,
	settingErr error,
	deploymentKind string,
) (biz.EnvironmentWebAppSettingRepo, biz.EnvironmentRepo, biz.DeploymentRepo, biz.DeploymentRevisionRepo) {
	t.Helper()
	td := newTestData(t)
	settings := appdeploydata.NewEnvironmentWebAppSettingRepo(td.enterprise)
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	artifacts := appdeploydata.NewArtifactRepo(td.enterprise)
	if settingErr == nil {
		if setting.Mode == "" {
			setting.Mode = access.ModePrivateAll
		}
		setting.CreatedAt = time.Now().UTC()
		setting.UpdatedAt = setting.CreatedAt
		createDefaultEnvironmentWebAppSettingInTx(t, settings, setting)
		if len(setting.Subjects) > 0 {
			require.NoError(t, basedata.WithTx(t.Context(), settings, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
				return txSettings.Update(ctx, setting)
			}))
		}
	}
	environment := newTestEnvironment(setting.EnvironmentID, "webapp-route", appdeploy.EnvironmentStatusReady)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	if deploymentKind == "missing" || deploymentKind == "" {
		return settings, environments, deployments, revisions
	}
	deployment := biz.NewDeployment(setting.DeploymentRef(), time.Now().UTC())
	if deploymentKind == "cutover" {
		deployment.Admission = biz.AdmissionStateClosed
	}
	deployment = createDeploymentInTx(t, deployments, deployment)
	if deploymentKind == "cutover" {
		return settings, environments, deployments, revisions
	}
	if deploymentKind == "undeployed" {
		return settings, environments, deployments, revisions
	}
	serving := newWebAppRouteRevision(t, artifacts, deployment, true)
	createRevisionAndAdmitInTx(t, revisions, deployments, serving, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, deployment, serving.ID),
	}, seedCPUQuota)
	markCandidateReady(t, deployments, revisions, serving)
	claimed, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	closed := closeDeploymentAdmission(t, deployments, claimed)
	require.True(t, closed)
	transition, err := claimed.ControlState().CommitCandidate()
	transition = mustDeploymentTransition(t, transition, err)
	require.True(t, commitCandidateInTx(t, deployments, deployment.ID, transition))
	current, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID: serving.ID, ServingAssignmentGeneration: current.Generation, FinalizedAt: time.Now().UTC(),
	}))
	if deploymentKind == "serving" {
		return settings, environments, deployments, revisions
	}
	candidate := newWebAppRouteRevision(t, artifacts, deployment, deploymentKind == "upgrade" || deploymentKind == "closed-upgrade")
	createRevisionAndAdmitInTx(t, revisions, deployments, candidate, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: environment.Version,
		Transition:                 admitCandidateTransition(t, current, candidate.ID),
	}, seedCPUQuota)
	if candidate.Target != nil {
		markCandidateReady(t, deployments, revisions, candidate)
	}
	if deploymentKind == "closed-upgrade" || deploymentKind == "closed-undeploying" {
		current, err = deployments.Get(t.Context(), deployment.ID)
		require.NoError(t, err)
		closed = closeDeploymentAdmission(t, deployments, current)
		require.True(t, closed)
	}
	return settings, environments, deployments, revisions
}

func newWebAppRouteRevision(
	t *testing.T,
	artifacts biz.ArtifactRepo,
	deployment *biz.Deployment,
	withTarget bool,
) *biz.DeploymentRevision {
	t.Helper()
	revision := &biz.DeploymentRevision{
		ID: uuid.New(), DeploymentID: deployment.ID, OperationID: uuid.New(),
		Status: appdeploy.RevisionStatusReady, CreatedAt: time.Now().UTC(),
	}
	if !withTarget {
		return revision
	}
	artifact := &appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("workflow: {}")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	revision.Status = appdeploy.RevisionStatusPreparing
	revision.Target = &biz.DeploymentTarget{
		ArtifactID:      createArtifactInTx(t, artifacts, deployment.TenantID, deployment.AppID, artifact),
		SourceVersionID: uuid.New(),
		Kind:            appdeploy.KindWorkflow,
	}
	return revision
}

type fileGrantWebAppFixture struct {
	setting  *biz.EnvironmentWebAppSetting
	passport string
	uc       *biz.WebAppRouteUsecase
	minter   *recordingFileGrantRepo
	logs     *bytes.Buffer
}

func newFileGrantWebAppFixture(
	t *testing.T,
	deploymentKind string,
	minter *recordingFileGrantRepo,
	ttl time.Duration,
) *fileGrantWebAppFixture {
	t.Helper()
	setting := &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
		AppCode:       "web-app",
		Enabled:       true,
		Mode:          access.ModePublic,
	}
	passports := newWebAppPassportUsecase(t)
	passport := issueWebAppRoutePassport(t, passports, setting, "public", uuid.Nil)
	settings, environments, deployments, revisions := newWebAppRouteTestRepos(t, setting, nil, deploymentKind)
	logs := &bytes.Buffer{}
	uc := biz.NewWebAppRouteUsecase(biz.WebAppRouteUsecaseParams{
		Access: biz.NewWebAppAccessUsecase(settings, passports, webAppRouteAuthorizer{}),
		Routes: biz.NewDeploymentRouteProjector(environments, deployments, revisions, nil),
		Issuer: biz.NewFileGrantIssuer(minter, biz.WebAppPassportTTL(ttl)),
		Logger: slog.New(slog.NewTextHandler(logs, nil)),
	})
	return &fileGrantWebAppFixture{setting: setting, passport: passport, uc: uc, minter: minter, logs: logs}
}

func TestWebAppRouteUsecase_ResolveMintsSessionFileGrant(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture := newFileGrantWebAppFixture(t, "serving", minter, 30*time.Minute)

	got, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)

	require.NoError(t, err)
	require.Equal(t, apprunnerroute.WebAppAllow, got.Decision)
	require.NotEmpty(t, got.FileGrant)
	require.Equal(t, "grant-token", got.FileGrant)
	require.Len(t, minter.requests, 1)
	request := minter.requests[0]
	require.Equal(t, fixture.setting.TenantID, request.TenantID)
	require.Equal(t, fixture.setting.AppID, request.AppID)
	require.Equal(t, []string{"upload"}, request.Scopes)
	require.Equal(t, 30*time.Minute, request.TTL)
	require.True(t, request.RunDeadline.IsZero())
	require.True(t, request.IsAnonymous)
	require.Empty(t, request.Files)
}

// Dify refuses a grant that outlives its own two-hour ceiling, and a passport
// configured to last a day would ask for exactly that.
func TestWebAppRouteUsecase_ResolveCutsTheGrantToDifysCeiling(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture := newFileGrantWebAppFixture(t, "serving", minter, 24*time.Hour)

	got, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)

	require.NoError(t, err)
	require.NotEmpty(t, got.FileGrant)
	require.Len(t, minter.requests, 1)
	require.Equal(t, 2*time.Hour, minter.requests[0].TTL)
}

// The grant is decoupled from route readiness: a not-yet-deployed app still
// gets one, since uploading a file never depends on app-runner being reachable.
func TestWebAppRouteUsecase_ResolveAttachesFileGrantRegardlessOfReadiness(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture := newFileGrantWebAppFixture(t, "missing", minter, 30*time.Minute)

	got, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)

	require.NoError(t, err)
	require.Equal(t, apprunnerroute.WebAppNotDeployed, got.Decision)
	require.NotEmpty(t, got.FileGrant)
	require.Len(t, minter.requests, 1)
}

func TestWebAppRouteUsecase_ResolveOmitsFileGrantWhenAccessDenied(t *testing.T) {
	setting := &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
		AppCode:       "web-app",
		Enabled:       true,
		Mode:          access.ModePrivateAll,
	}
	passports := newWebAppPassportUsecase(t)
	passport := issueWebAppRoutePassport(t, passports, setting, "internal", uuid.New())
	settings, environments, deployments, revisions := newWebAppRouteTestRepos(t, setting, nil, "serving")
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	uc := biz.NewWebAppRouteUsecase(biz.WebAppRouteUsecaseParams{
		Access: biz.NewWebAppAccessUsecase(settings, passports, webAppRouteAuthorizer{activeTenantMember: false}),
		Routes: biz.NewDeploymentRouteProjector(environments, deployments, revisions, nil),
		Issuer: biz.NewFileGrantIssuer(minter, biz.WebAppPassportTTL(30*time.Minute)),
		Logger: discardLogger(),
	})

	got, err := uc.Resolve(t.Context(), setting.AppCode, passport)

	require.NoError(t, err)
	require.Equal(t, apprunnerroute.WebAppAccessDenied, got.Decision)
	require.Empty(t, got.FileGrant)
	require.Empty(t, minter.requests)
}

// A soft mint failure must not fail the lookup: every webapp request resolves
// through here, so a transient Dify hiccup must not take down page loads.
func TestWebAppRouteUsecase_ResolveDegradesWhenMintFails(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrFileGrantUnavailable}
	fixture := newFileGrantWebAppFixture(t, "serving", minter, 30*time.Minute)

	got, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)

	require.NoError(t, err)
	require.Equal(t, apprunnerroute.WebAppAllow, got.Decision)
	require.Empty(t, got.FileGrant)
}

func TestWebAppRouteUsecase_ResolveWarnsWhenMintFails(t *testing.T) {
	minter := &recordingFileGrantRepo{err: biz.ErrFileGrantUnavailable}
	fixture := newFileGrantWebAppFixture(t, "serving", minter, 30*time.Minute)

	_, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)
	require.NoError(t, err)

	logs := fixture.logs.String()
	require.Equal(t, 1, strings.Count(logs, "level=WARN"))
	require.Contains(t, logs, "webapp route: serving without a session file grant")
	require.Contains(t, logs, "environment_id="+fixture.setting.EnvironmentID.String())
	require.Contains(t, logs, "app_id="+fixture.setting.AppID.String())
	require.Contains(t, logs, biz.ErrFileGrantUnavailable.Error())
	require.NotContains(t, logs, fixture.passport)
	require.NotContains(t, logs, "grant=")
}

func TestWebAppRouteUsecase_ResolveReusesCachedFileGrantAcrossLookups(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	fixture := newFileGrantWebAppFixture(t, "serving", minter, 30*time.Minute)

	first, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)
	require.NoError(t, err)
	second, err := fixture.uc.Resolve(t.Context(), fixture.setting.AppCode, fixture.passport)
	require.NoError(t, err)

	require.Equal(t, first.FileGrant, second.FileGrant)
	require.Len(t, minter.requests, 1)
}

func TestWebAppRouteUsecase_ResolveMarksOnlyThePublicTierAnonymous(t *testing.T) {
	tests := []struct {
		name     string
		mode     access.Mode
		authType string
		active   bool
		want     bool
	}{
		{"public", access.ModePublic, "public", false, true},
		{"internal", access.ModePrivateAll, "internal", true, false},
		{"external", access.ModeSSOVerified, "external", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setting := &biz.EnvironmentWebAppSetting{
				ID:            uuid.New(),
				TenantID:      uuid.New(),
				AppID:         uuid.New(),
				EnvironmentID: uuid.New(),
				AppCode:       "web-app",
				Enabled:       true,
				Mode:          tt.mode,
			}
			passports := newWebAppPassportUsecase(t)
			var accountID uuid.UUID
			if tt.authType == "internal" {
				accountID = uuid.New()
			}
			passport := issueWebAppRoutePassport(t, passports, setting, tt.authType, accountID)
			settings, environments, deployments, revisions := newWebAppRouteTestRepos(t, setting, nil, "serving")
			minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
			uc := biz.NewWebAppRouteUsecase(biz.WebAppRouteUsecaseParams{
				Access: biz.NewWebAppAccessUsecase(settings, passports, webAppRouteAuthorizer{activeTenantMember: tt.active}),
				Routes: biz.NewDeploymentRouteProjector(environments, deployments, revisions, nil),
				Issuer: biz.NewFileGrantIssuer(minter, biz.WebAppPassportTTL(30*time.Minute)),
				Logger: discardLogger(),
			})

			got, err := uc.Resolve(t.Context(), setting.AppCode, passport)

			require.NoError(t, err)
			require.Equal(t, apprunnerroute.WebAppAllow, got.Decision)
			require.Len(t, minter.requests, 1)
			require.Equal(t, tt.want, minter.requests[0].IsAnonymous)
		})
	}
}

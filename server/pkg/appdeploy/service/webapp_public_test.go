package service

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

const (
	webAppPublicTestPassportKey = "webapp-public-test-passport-key"
	webAppPublicTestDifyKey     = "webapp-public-test-dify-key"
)

type webAppPublicAuthorizer struct {
	active bool
}

func TestWebAppPublicService_CreateWebAppPassportSanitizesCredentialReaderErrors(t *testing.T) {
	tests := map[string]struct {
		readerError error
	}{
		"plain error": {
			readerError: stderrors.New("credential reader unavailable"),
		},
		"kratos error": {
			readerError: kratoserrors.New(500, "SECRET_REASON", "secret detail"),
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			setting := newWebAppPublicTestSetting(access.ModePublic)
			service, _, _, _ := newWebAppPublicTestService(t, setting, false)
			service.credentials = webAppPublicCredentialReader{err: tt.readerError}

			_, err := service.CreateWebAppPassport(t.Context(), &v1.GetWebAppPassportRequest{AppCode: setting.AppCode})

			require.Error(t, err)
			mapped := kratoserrors.FromError(err)
			require.Equal(t, int32(500), mapped.Code)
			require.Equal(t, v1.ErrorReason_APPDEPLOY_INTERNAL.String(), mapped.Reason)
			require.Equal(t, "internal error", mapped.Message)

			response := httptest.NewRecorder()
			kratoshttp.DefaultErrorEncoder(response, httptest.NewRequest("GET", "/", nil), err)
			encodedBody := response.Body.Bytes()
			var body struct {
				Code    int32  `json:"code"`
				Reason  string `json:"reason"`
				Message string `json:"message"`
			}
			require.NoError(t, json.NewDecoder(bytes.NewReader(encodedBody)).Decode(&body))
			require.Equal(t, int32(500), body.Code)
			require.Equal(t, v1.ErrorReason_APPDEPLOY_INTERNAL.String(), body.Reason)
			require.Equal(t, "internal error", body.Message)
			require.NotContains(t, string(encodedBody), "SECRET_REASON")
			require.NotContains(t, string(encodedBody), "secret detail")
		})
	}
}

func (a webAppPublicAuthorizer) IsActiveTenantMember(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return a.active, nil
}

func (webAppPublicAuthorizer) IsAccountInAnyGroup(context.Context, uuid.UUID, []uuid.UUID) (bool, error) {
	return false, nil
}

func TestWebAppPublicService_GetWebAppLoginStatusPublicWithoutPassport(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePublic)
	service, _, _, _ := newWebAppPublicTestService(t, setting, false)

	response, err := service.GetWebAppLoginStatus(
		webAppPublicContext(t.Context(), "", ""),
		&v1.GetWebAppLoginStatusRequest{AppCode: setting.AppCode},
	)

	require.NoError(t, err)
	require.True(t, response.GetLoggedIn())
	require.False(t, response.GetAppLoggedIn())
}

func TestWebAppPublicService_GetWebAppLoginStatusUsesDifyJSONFieldNames(t *testing.T) {
	payload, err := protojson.Marshal(&v1.GetWebAppLoginStatusResponse{
		LoggedIn:    true,
		AppLoggedIn: true,
	})

	require.NoError(t, err)
	require.JSONEq(t, `{"logged_in":true,"app_logged_in":true}`, string(payload))
}

func TestWebAppPublicService_GetWebAppLoginStatusRecognizesAuthorizedPassport(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePublic)
	service, _, _, _ := newWebAppPublicTestService(t, setting, false)
	passport := issueWebAppPublicPassport(t, service, setting, "")

	response, err := service.GetWebAppLoginStatus(
		webAppPublicContext(t.Context(), "", passport),
		&v1.GetWebAppLoginStatusRequest{AppCode: setting.AppCode},
	)

	require.NoError(t, err)
	require.True(t, response.GetLoggedIn())
	require.True(t, response.GetAppLoggedIn())
}

func TestWebAppPublicService_GetWebAppLoginStatusValidatesPrivateLoginToken(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePrivateAll)
	service, _, _, _ := newWebAppPublicTestService(t, setting, true)
	loginToken := signWebAppPublicLoginToken(t, uuid.New())
	passport := issueWebAppPublicPassport(t, service, setting, loginToken)

	response, err := service.GetWebAppLoginStatus(
		webAppPublicContext(t.Context(), "Bearer "+loginToken, passport),
		&v1.GetWebAppLoginStatusRequest{AppCode: setting.AppCode},
	)

	require.NoError(t, err)
	require.True(t, response.GetLoggedIn())
	require.True(t, response.GetAppLoggedIn())
}

func TestWebAppPublicService_GetWebAppLoginStatusPrivateWithoutPassport(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePrivateAll)
	service, _, _, _ := newWebAppPublicTestService(t, setting, true)
	loginToken := signWebAppPublicLoginToken(t, uuid.New())

	response, err := service.GetWebAppLoginStatus(
		webAppPublicContext(t.Context(), "Bearer "+loginToken, ""),
		&v1.GetWebAppLoginStatusRequest{AppCode: setting.AppCode},
	)

	require.NoError(t, err)
	require.True(t, response.GetLoggedIn())
	require.False(t, response.GetAppLoggedIn())
}

func TestWebAppPublicService_GetWebAppLoginStatusReflectsCurrentAuthorization(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePrivateAll)
	allowed, _, _, _ := newWebAppPublicTestService(t, setting, true)
	loginToken := signWebAppPublicLoginToken(t, uuid.New())
	passport := issueWebAppPublicPassport(t, allowed, setting, loginToken)
	denied, _, _, _ := newWebAppPublicTestService(t, setting, false)

	response, err := denied.GetWebAppLoginStatus(
		webAppPublicContext(t.Context(), "Bearer "+loginToken, passport),
		&v1.GetWebAppLoginStatusRequest{AppCode: setting.AppCode},
	)

	require.NoError(t, err)
	require.True(t, response.GetLoggedIn())
	require.False(t, response.GetAppLoggedIn())
}

func TestWebAppPublicService_GetWebAppLoginStatusRejectsInvalidPrivateLoginToken(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePrivateAll)
	service, _, _, _ := newWebAppPublicTestService(t, setting, true)

	response, err := service.GetWebAppLoginStatus(
		webAppPublicContext(t.Context(), "Bearer invalid", ""),
		&v1.GetWebAppLoginStatusRequest{AppCode: setting.AppCode},
	)

	require.NoError(t, err)
	require.False(t, response.GetLoggedIn())
	require.False(t, response.GetAppLoggedIn())
}

func TestWebAppPublicService_CreateWebAppPassportRejectsDisabledWebApp(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePublic)
	setting.Enabled = false
	service, _, _, _ := newWebAppPublicTestService(t, setting, false)
	ctx := webAppPublicContext(t.Context(), "", "")

	_, err := service.CreateWebAppPassport(ctx, &v1.GetWebAppPassportRequest{AppCode: setting.AppCode})

	require.Error(t, err)
	webErr := kratoserrors.FromError(err)
	require.Equal(t, int32(404), webErr.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_APPLICATION_UNAVAILABLE.String(), webErr.Reason)
}

func TestWebAppPublicService_CreateWebAppPassportGrantsExternalSubjectForSSOVerified(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModeSSOVerified)
	service, passports, _, _ := newWebAppPublicTestService(t, setting, false)
	endUserID := uuid.NewString()
	loginToken := signWebAppPublicExternalLoginToken(t, endUserID)
	ctx := webAppPublicContext(t.Context(), "Bearer "+loginToken, "")

	response, err := service.CreateWebAppPassport(ctx, &v1.GetWebAppPassportRequest{AppCode: setting.AppCode})

	require.NoError(t, err)
	token, ok := response.AsMap()["access_token"].(string)
	require.True(t, ok)
	claims, err := passports.Verify(token, setting.ID)
	require.NoError(t, err)
	require.Equal(t, endUserID, claims.EndUserID.String())
	require.Equal(t, "Web API Passport", claims.Sub)
	require.Equal(t, runtimeidentity.UserAuthTypeExternal, claims.AuthType)
}

func TestWebAppPublicService_CreateWebAppPassportRejectsNonExternalLoginForSSOVerified(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
	}{
		{name: "internal dify login", authorization: "Bearer " + signWebAppPublicLoginToken(t, uuid.New())},
		{name: "no dify login"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setting := newWebAppPublicTestSetting(access.ModeSSOVerified)
			service, _, _, _ := newWebAppPublicTestService(t, setting, true)
			ctx := webAppPublicContext(t.Context(), test.authorization, "")

			_, err := service.CreateWebAppPassport(ctx, &v1.GetWebAppPassportRequest{AppCode: setting.AppCode})

			require.Error(t, err)
			require.Equal(t, int32(401), kratoserrors.FromError(err).Code)
		})
	}
}

func TestWebAppFeature_DisablesMissingOrDisabledFeature(t *testing.T) {
	require.Equal(t, map[string]any{"enabled": false}, webAppFeature(nil, "file_upload"))
	require.Equal(t, map[string]any{"enabled": false}, webAppFeature(map[string]any{
		"file_upload": map[string]any{"enabled": false},
	}, "file_upload"))
	require.Equal(t, map[string]any{"enabled": true}, webAppFeature(map[string]any{
		"file_upload": map[string]any{"enabled": true},
	}, "file_upload"))
}

func TestWebAppSuggestedQuestions_KeepsOnlyStrings(t *testing.T) {
	require.Equal(t, []any{}, webAppSuggestedQuestions(nil))
	require.Equal(t, []any{"first"}, webAppSuggestedQuestions(map[string]any{
		"suggested_questions": []any{"first", float64(2)},
	}))
}

func TestWebAppPublicService_CreateWebAppPassportWithoutPrivateACLMatch(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePrivate)
	accountID := uuid.New()
	service, _, _, _ := newWebAppPublicTestService(t, setting, false)
	loginToken := signWebAppPublicLoginToken(t, accountID)
	ctx := webAppPublicContext(t.Context(), "Bearer "+loginToken, "")

	response, err := service.CreateWebAppPassport(ctx, &v1.GetWebAppPassportRequest{AppCode: setting.AppCode})

	require.NoError(t, err)
	require.NotEmpty(t, response.AsMap()["access_token"])
}

func TestWebAppPublicService_GetWebAppPermissionRejectsPassportAfterDisable(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePublic)
	service, _, settings, _ := newWebAppPublicTestService(t, setting, false)
	passport := issueWebAppPublicPassport(t, service, setting, "")
	setEnvironmentWebAppEnabledInTx(t, settings, setting.DeploymentRef(), false)
	ctx := webAppPublicContext(t.Context(), "", passport)

	_, err := service.GetWebAppPermission(ctx, webAppPermissionRequest(setting, setting.AppID.String()))

	require.Error(t, err)
	webErr := kratoserrors.FromError(err)
	require.Equal(t, int32(404), webErr.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_APPLICATION_UNAVAILABLE.String(), webErr.Reason)
}

func TestWebAppPublicService_GetWebAppPermissionRejectsPassportAfterACLRemoval(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePrivate)
	accountID := uuid.New()
	setting.Subjects = []biz.EnvironmentWebAppACL{{
		SubjectType: access.SubjectTypeAccount,
		SubjectID:   accountID,
	}}
	service, _, settings, _ := newWebAppPublicTestService(t, setting, true)
	passport := issueWebAppPublicPassport(t, service, setting, signWebAppPublicLoginToken(t, accountID))
	setting.Subjects = nil
	require.NoError(t, basedata.WithTx(t.Context(), settings, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
		return txSettings.Update(ctx, setting)
	}))
	ctx := webAppPublicContext(t.Context(), "", passport)

	_, err := service.GetWebAppPermission(ctx, webAppPermissionRequest(setting, setting.AppID.String()))

	require.Error(t, err)
	webErr := kratoserrors.FromError(err)
	require.Equal(t, int32(401), webErr.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_WEB_APP_ACCESS_DENIED.String(), webErr.Reason)
	require.Equal(t, "You do not have permission to access this web app.", webErr.Message)
}

func TestWebAppPublicService_GetWebAppPermissionRejectsDifferentApp(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePublic)
	service, _, _, _ := newWebAppPublicTestService(t, setting, false)
	passport := issueWebAppPublicPassport(t, service, setting, "")
	ctx := webAppPublicContext(t.Context(), "", passport)

	_, err := service.GetWebAppPermission(ctx, webAppPermissionRequest(setting, uuid.NewString()))

	require.Error(t, err)
	require.Equal(t, int32(401), kratoserrors.FromError(err).Code)
}

func TestWebAppPublicService_PublicJSONContracts(t *testing.T) {
	setting := newWebAppPublicTestSetting(access.ModePublic)
	setting.ID = uuid.MustParse("10000000-0000-0000-0000-000000000001")
	setting.TenantID = uuid.MustParse("10000000-0000-0000-0000-000000000002")
	setting.AppID = uuid.MustParse("10000000-0000-0000-0000-000000000003")
	setting.EnvironmentID = uuid.MustParse("10000000-0000-0000-0000-000000000004")

	service, _, _, _ := newWebAppPublicTestService(t, setting, false)
	service.sites = webAppPublicSiteReader{site: &biz.AppSite{
		Title:               "Contract app",
		IconType:            "image",
		Icon:                "",
		IconBackground:      "#FFFFFF",
		IconURL:             "https://files.example/icon.png",
		Description:         "",
		Copyright:           "",
		PrivacyPolicy:       "",
		CustomDisclaimer:    "Use carefully.",
		DefaultLanguage:     "en-US",
		ShowWorkflowSteps:   false,
		UseIconAsAnswerIcon: true,
	}}
	service.metadata = newWebAppPublicMetadataUsecase(t, setting)

	passport := issueWebAppPublicPassport(t, service, setting, "")
	ctx := webAppPublicContext(t.Context(), "", passport)

	t.Run("site", func(t *testing.T) {
		response, err := service.GetWebAppSite(ctx, webAppSiteRequest(setting))

		require.NoError(t, err)
		payload := response.AsMap()
		_, err = uuid.Parse(payload["end_user_id"].(string))
		require.NoError(t, err)
		delete(response.Fields, "end_user_id")
		requireWebAppPublicJSONFixture(t, "site.json", response)
	})

	t.Run("parameters", func(t *testing.T) {
		response, err := service.GetWebAppParameters(ctx, webAppParametersRequest(setting))

		require.NoError(t, err)
		requireWebAppPublicJSONFixture(t, "parameters.json", response)
	})

	t.Run("meta", func(t *testing.T) {
		response, err := service.GetWebAppMeta(ctx, webAppMetaRequest(setting))

		require.NoError(t, err)
		requireWebAppPublicJSONFixture(t, "meta.json", response)
	})
}

type webAppPublicSiteReader struct {
	site *biz.AppSite
}

func (r webAppPublicSiteReader) Get(context.Context, uuid.UUID, uuid.UUID) (*biz.AppSite, error) {
	return r.site, nil
}

func newWebAppPublicMetadataUsecase(t *testing.T, setting *biz.EnvironmentWebAppSetting) *biz.WebAppMetadataUsecase {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	enterprise, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*enterpriseent.Client)(enterprise).Close()) })
	environments := appdeploydata.NewEnvironmentRepo(enterprise)
	deployments := appdeploydata.NewDeploymentRepo(enterprise, nil)
	revisions := appdeploydata.NewDeploymentRevisionRepo(enterprise)
	artifacts := appdeploydata.NewArtifactRepo(enterprise)
	now := time.Now().UTC()
	createEnvironmentInTx(t, environments, &biz.Environment{
		ID: setting.EnvironmentID, Name: "webapp-metadata", Mode: appdeploy.EnvironmentModeShared,
		Backend: appdeploy.EnvironmentBackendKubernetes, Namespace: "webapp-metadata",
		CPUPool: appdeploy.MilliCPUPerCore, Status: appdeploy.EnvironmentStatusReady, AssignmentRevision: 1, Version: 1,
		CreatedBy: uuid.New(), CreatedAt: now, UpdatedAt: now,
	})
	deployment := biz.NewDeployment(setting.DeploymentRef(), now)
	deployment.Generation = 1
	require.NoError(t, basedata.WithTx(t.Context(), deployments, func(ctx context.Context, txDeployments biz.DeploymentTxRepo) error {
		return txDeployments.Create(ctx, deployment)
	}))
	artifact := &appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL: []byte(`app:
  name: contract app
workflow:
  features:
    file_upload:
      enabled: true
      allowed_file_types:
        - image
      allowed_file_extensions:
        - .png
    text_to_speech:
      enabled: true
    speech_to_text:
      enabled: true
    suggested_questions_after_answer:
      enabled: true
    retriever_resource:
      enabled: true
    opening_statement: Ask me about the contract.
    suggested_questions:
      - What is the term?
      - Who signs it?
  graph:
    nodes:
      - id: start
        data:
          type: start
          variables:
            - type: text-input
              variable: question
              label: Question
              required: true
              default:
              max_length: 120
            - type: file
              variable: attachment
              label: Attachment
              required: false
              allowed_file_types:
                - image
      - id: tool
        data:
          type: tool
          provider_id: google
          provider_name: Google
          provider_type: builtin
          tool_name: search
      - id: custom-tool
        data:
          type: tool
          provider_id: custom
          provider_name: Custom
          provider_type: api
          tool_name: lookup
`),
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	artifactID := createArtifactInTx(t, artifacts, setting.TenantID, setting.AppID, artifact)
	revision := &biz.DeploymentRevision{
		ID:           uuid.MustParse("10000000-0000-0000-0000-000000000006"),
		DeploymentID: deployment.ID, OperationID: uuid.New(), Status: appdeploy.RevisionStatusPreparing,
		Target: &biz.DeploymentTarget{
			ArtifactID: artifactID, SourceVersionID: uuid.New(), Kind: appdeploy.KindWorkflow,
		},
		CreatedAt: now,
	}
	createRevisionAndAdmitInTx(t, revisions, deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID: deployment.ID, ExpectedEnvironmentVersion: 1,
		Transition: admitCandidateTransition(t, deployment, revision.ID),
	})
	markCandidateReady(t, deployments, revisions, revision.ID, deployment.ID)
	claimed, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	closeTransition, err := claimed.ControlState().CloseAdmission()
	require.NoError(t, err)
	require.True(t, applyDeploymentTransitionInTx(t, deployments, deployment.ID, closeTransition))
	_, closedState, err := closeTransition.States()
	require.NoError(t, err)
	commitTransition, err := closedState.CommitCandidate()
	require.NoError(t, err)
	require.True(t, applyDeploymentTransitionInTx(t, deployments, deployment.ID, commitTransition))
	serving, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.NoError(t, succeedRevisionInTx(t.Context(), revisions, biz.SucceedRevisionCmd{
		RevisionID: revision.ID, ServingAssignmentGeneration: serving.Generation, FinalizedAt: now,
	}))
	return biz.NewWebAppMetadataUsecase(deployments, revisions, artifacts)
}

func webAppPermissionRequest(setting *biz.EnvironmentWebAppSetting, appID string) *v1.GetWebAppPermissionRequest {
	return &v1.GetWebAppPermissionRequest{
		AppId:   appID,
		AppCode: setting.AppCode,
	}
}

func webAppSiteRequest(setting *biz.EnvironmentWebAppSetting) *v1.GetWebAppSiteRequest {
	return &v1.GetWebAppSiteRequest{AppCode: setting.AppCode}
}

func webAppParametersRequest(setting *biz.EnvironmentWebAppSetting) *v1.GetWebAppParametersRequest {
	return &v1.GetWebAppParametersRequest{AppCode: setting.AppCode}
}

func webAppMetaRequest(setting *biz.EnvironmentWebAppSetting) *v1.GetWebAppMetaRequest {
	return &v1.GetWebAppMetaRequest{AppCode: setting.AppCode}
}

type webAppPublicCredentialsContextKey struct{}

type webAppPublicCredentialReader struct {
	err error
}

func (r webAppPublicCredentialReader) Credentials(ctx context.Context) (PublicCredentials, error) {
	if r.err != nil {
		return PublicCredentials{}, r.err
	}
	credentials, ok := ctx.Value(webAppPublicCredentialsContextKey{}).(PublicCredentials)
	if !ok {
		return PublicCredentials{}, stderrors.New("webapp public test credentials are required")
	}
	return credentials, nil
}

func webAppPublicContext(ctx context.Context, authorization, passport string) context.Context {
	return context.WithValue(ctx, webAppPublicCredentialsContextKey{}, PublicCredentials{
		Authorization: authorization,
		Passport:      passport,
	})
}

func requireWebAppPublicJSONFixture(t *testing.T, name string, response *structpb.Struct) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", "webapp_public", name))
	require.NoError(t, err)
	got, err := protojson.Marshal(response)
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(got))
}

func issueWebAppPublicPassport(
	t *testing.T,
	service *WebAppPublicService,
	setting *biz.EnvironmentWebAppSetting,
	loginToken string,
) string {
	t.Helper()
	authorization := ""
	if loginToken != "" {
		authorization = "Bearer " + loginToken
	}
	response, err := service.CreateWebAppPassport(
		webAppPublicContext(t.Context(), authorization, ""),
		&v1.GetWebAppPassportRequest{AppCode: setting.AppCode},
	)
	require.NoError(t, err)
	return response.AsMap()["access_token"].(string)
}

func newWebAppPublicTestService(
	t *testing.T,
	setting *biz.EnvironmentWebAppSetting,
	activeTenantMember bool,
) (*WebAppPublicService, *biz.WebAppPassportUsecase, biz.EnvironmentWebAppSettingRepo, basedata.EnterpriseClient) {
	return newWebAppPublicTestServiceWithFileResolver(
		t,
		setting,
		activeTenantMember,
		&webAppPublicFileGrantRepo{url: "https://files.example.com/content"},
	)
}

func newWebAppPublicTestServiceWithFileResolver(
	t *testing.T,
	setting *biz.EnvironmentWebAppSetting,
	activeTenantMember bool,
	fileURLs biz.DifyFileGrantRepo,
) (*WebAppPublicService, *biz.WebAppPassportUsecase, biz.EnvironmentWebAppSettingRepo, basedata.EnterpriseClient) {
	t.Helper()
	passports, err := biz.NewWebAppPassportUsecase(
		biz.WebAppPassportSigningKey(webAppPublicTestPassportKey),
		biz.DifyWebAppLoginSigningKey(webAppPublicTestDifyKey),
		biz.WebAppPassportTTL(time.Hour),
		webAppPublicEndUserRepo{},
	)
	require.NoError(t, err)
	ds := testdb.NewUniqueTestDataSource()
	enterprise, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*enterpriseent.Client)(enterprise).Close()) })
	settings := appdeploydata.NewEnvironmentWebAppSettingRepo(enterprise)
	setting.CreatedAt = time.Now().UTC()
	setting.UpdatedAt = setting.CreatedAt
	createDefaultEnvironmentWebAppSettingInTx(t, settings, setting)
	if len(setting.Subjects) > 0 {
		require.NoError(t, basedata.WithTx(t.Context(), settings, func(ctx context.Context, txSettings biz.EnvironmentWebAppSettingTxRepo) error {
			return txSettings.Update(ctx, setting)
		}))
	}
	access := biz.NewWebAppAccessUsecase(settings, passports, webAppPublicAuthorizer{active: activeTenantMember})
	service := NewWebAppPublicService(
		access,
		webAppPublicCredentialReader{},
		nil,
		nil,
		biz.NewChatQueryUsecase(
			appdeploydata.NewConversationRepo(enterprise),
			appdeploydata.NewConversationPinRepo(enterprise),
			appdeploydata.NewChatMessageRepo(enterprise),
			fileURLs,
		),
		WebAppUploadLimits{
			FileSizeLimit:           15,
			ImageFileSizeLimit:      10,
			AudioFileSizeLimit:      50,
			VideoFileSizeLimit:      100,
			WorkflowFileUploadLimit: 10,
		},
	)
	return service, passports, settings, enterprise
}

type webAppPublicEndUserRepo struct{}

func (webAppPublicEndUserRepo) GetEndUserByID(
	_ context.Context,
	tenantID, appID, endUserID uuid.UUID,
) (*biz.WebAppEndUser, error) {
	return &biz.WebAppEndUser{
		ID: endUserID, TenantID: tenantID, AppID: appID, Type: biz.EndUserTypeBrowser,
	}, nil
}

func (webAppPublicEndUserRepo) GetOrCreateEndUserByType(
	_ context.Context,
	params biz.GetOrCreateEndUserByTypeParams,
) (*biz.WebAppEndUser, error) {
	return &biz.WebAppEndUser{
		ID: uuid.New(), TenantID: params.TenantID, AppID: params.AppID,
		Type: params.Type, SessionID: params.UserID, IsAnonymous: params.IsAnonymous,
	}, nil
}

type webAppPublicFileGrantRepo struct {
	biz.DifyFileGrantRepo
	url      string
	err      error
	requests []biz.ChatMessageFileResolveQuery
}

func (r *webAppPublicFileGrantRepo) ResolveChatMessageFileURL(
	_ context.Context,
	req biz.ChatMessageFileResolveQuery,
) (string, error) {
	r.requests = append(r.requests, req)
	return r.url, r.err
}

func newWebAppPublicTestSetting(mode access.Mode) *biz.EnvironmentWebAppSetting {
	return &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
		AppCode:       "web-app",
		Enabled:       true,
		Mode:          mode,
	}
}

func signWebAppPublicLoginToken(t *testing.T, accountID uuid.UUID) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id":      accountID.String(),
		"session_id":   "account@example.com",
		"auth_type":    "internal",
		"token_source": "webapp_login_token",
		"exp":          time.Now().Add(time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte(webAppPublicTestDifyKey))
	require.NoError(t, err)
	return signed
}

func signWebAppPublicExternalLoginToken(t *testing.T, endUserID string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id":      "sso_external_user",
		"session_id":   "external@example.com",
		"end_user_id":  endUserID,
		"auth_type":    "external",
		"token_source": "webapp_login_token",
		"exp":          time.Now().Add(time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte(webAppPublicTestDifyKey))
	require.NoError(t, err)
	return signed
}

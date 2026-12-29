package apprunner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

func TestAdmitRunNamesEachGrantFileOnce(t *testing.T) {
	controlPlane := newFakeControlPlane()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	uploadID := "11111111-1111-4111-8111-111111111111"
	toolID := "22222222-2222-4222-8222-222222222222"
	request := WorkflowRunRequest{
		UserID:      "end-user-id",
		Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
		Inputs: map[string]any{
			"document": testRunFile(uploadID, "document", localFileTransfer),
			"nested": []any{
				map[string]any{"report": map[string]any{
					"type":            "document",
					"transfer_method": toolFileTransfer,
					"tool_file_id":    toolID,
				}},
				testRunFile(uploadID, "document", localFileTransfer),
			},
			"direct": map[string]any{
				"type":            "image",
				"transfer_method": remoteFileTransfer,
				"url":             "https://example.com/logo.png",
			},
		},
		Files: []any{testRunFile(uploadID, "document", localFileTransfer)},
	}
	target := WorkflowTarget{
		DeploymentID: "33333333-3333-4333-8333-333333333333",
		RevisionID:   "44444444-4444-4444-8444-444444444444",
		Generation:   7,
	}

	admitted, err := runner.admitRun(context.Background(), target, PreparedRevision{}, request, time.Minute)
	require.NoError(t, err)
	fileContext := admitted.fileContext
	require.Len(t, controlPlane.beginRuns, 1)
	admission := controlPlane.beginRuns[0]
	require.Equal(t, target.DeploymentID, admission.Revision.DeploymentID)
	require.Equal(t, target.RevisionID, admission.Revision.RevisionID)
	require.Equal(t, int64(7), admission.Revision.Generation)
	require.Equal(t, enterpriseclient.RunPrincipalWebAppEndUser, admission.Principal.Type)
	require.Equal(t, "end-user-id", admission.Principal.EndUserID)
	require.Empty(t, admission.Principal.ServiceAPIUser)
	require.False(t, admission.Deadline.IsZero())
	require.ElementsMatch(t, []enterpriseclient.RunFileRef{
		{ID: uploadID, Kind: enterpriseclient.RunFileKindUpload},
		{ID: toolID, Kind: enterpriseclient.RunFileKindTool},
	}, admission.Files)

	require.NotNil(t, fileContext)
	require.Equal(t, "grant-token", fileContext.Grant)
	require.Len(t, fileContext.Files, 2)
	require.Equal(t, int64(50), fileContext.ProduceLimits.MaxOutputFiles)
}

func TestAdmitRunMapsWebAppTiersToPrincipals(t *testing.T) {
	tests := map[runtimeidentity.UserAuthType]string{
		runtimeidentity.UserAuthTypePublic:   enterpriseclient.RunPrincipalWebAppEndUser,
		runtimeidentity.UserAuthTypeInternal: enterpriseclient.RunPrincipalWebAppEndUser,
		runtimeidentity.UserAuthTypeExternal: enterpriseclient.RunPrincipalWebAppEndUser,
	}
	for tier, principal := range tests {
		t.Run(string(tier), func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)
			attribution, err := NewWorkflowRunAttribution(
				"end-user-id", runtimeidentity.UserFromEndUser, runtimeidentity.InvokeFromWebApp, tier)
			require.NoError(t, err)

			_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
				UserID:      "end-user-id",
				Attribution: attribution,
			}, time.Minute)
			require.NoError(t, err)
			require.Len(t, controlPlane.beginRuns, 1)
			require.Equal(t, principal, controlPlane.beginRuns[0].Principal.Type)
		})
	}
}

func TestAdmitRunSendsServiceAPIUser(t *testing.T) {
	controlPlane := newFakeControlPlane()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)

	_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
		UserID:      "alice",
		Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromServiceAPI, "alice", runtimeidentity.UserFromEndUser),
		Inputs: map[string]any{
			"document": testRunFile("11111111-1111-4111-8111-111111111111", "document", localFileTransfer),
		},
	}, time.Minute)
	require.NoError(t, err)
	require.Len(t, controlPlane.beginRuns, 1)
	admission := controlPlane.beginRuns[0]
	require.Equal(t, enterpriseclient.RunPrincipalServiceAPIUser, admission.Principal.Type)
	require.Equal(t, "alice", admission.Principal.ServiceAPIUser)
	require.Empty(t, admission.Principal.EndUserID)
}

func TestAdmitRunFailsClosedWithoutIdentity(t *testing.T) {
	controlPlane := newFakeControlPlane()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)

	_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
		UserID: "end-user-id",
		Inputs: map[string]any{
			"document": testRunFile("11111111-1111-4111-8111-111111111111", "document", localFileTransfer),
		},
	}, time.Minute)
	requireRunError(t, err, RunFailureInvalidRequest)
	require.ErrorContains(t, err, "identity is invalid")
	require.Empty(t, controlPlane.beginRuns)
}

func TestAdmitRunSkipsAdmissionForDebugRuns(t *testing.T) {
	controlPlane := newFakeControlPlane()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	attribution := testWorkflowRunAttribution(t, runtimeidentity.InvokeFromDebugger, "debug", runtimeidentity.UserFromAccount)

	admitted, err := runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
		UserID:      "debug",
		Attribution: attribution,
	}, time.Minute)
	require.NoError(t, err)
	fileContext := admitted.fileContext
	require.Nil(t, fileContext)
	require.Empty(t, controlPlane.beginRuns)

	_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
		UserID:      "debug",
		Attribution: attribution,
		Inputs: map[string]any{
			"document": testRunFile("11111111-1111-4111-8111-111111111111", "document", localFileTransfer),
		},
	}, time.Minute)
	requireRunError(t, err, RunFailureInvalidRequest)
	require.ErrorContains(t, err, "debug runs do not support workflow files")
	require.Empty(t, controlPlane.beginRuns)
}

func TestAdmitRunRejectsMalformedFileDescriptors(t *testing.T) {
	tests := map[string]map[string]any{
		"missing type": {
			"transfer_method": localFileTransfer,
			"upload_file_id":  "11111111-1111-4111-8111-111111111111",
		},
		"unsupported type": {
			"type":            "archive",
			"transfer_method": localFileTransfer,
			"upload_file_id":  "11111111-1111-4111-8111-111111111111",
		},
		"unsupported transfer": {
			"type":            "document",
			"transfer_method": "carrier_pigeon",
			"upload_file_id":  "11111111-1111-4111-8111-111111111111",
		},
		"non-uuid upload id": {
			"type":            "document",
			"transfer_method": localFileTransfer,
			"upload_file_id":  "not-a-uuid",
		},
		"remote url without url or id": {
			"type":            "image",
			"transfer_method": remoteFileTransfer,
		},
		"non-uuid tool id": {
			"type":            "document",
			"transfer_method": toolFileTransfer,
			"tool_file_id":    "not-a-uuid",
		},
	}
	for name, descriptor := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)

			_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
				UserID:      "end-user-id",
				Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
				Inputs:      map[string]any{"document": descriptor},
			}, time.Minute)

			requireRunError(t, err, RunFailureInvalidRequest)
			require.Empty(t, controlPlane.beginRuns)
		})
	}
}

func TestAdmitRunFailsClosedForFilelessRunsOnAdmissionOutage(t *testing.T) {
	controlPlane := newFakeControlPlane()
	controlPlane.beginRunErr = &enterpriseclient.BeginRunError{
		Kind:  enterpriseclient.BeginRunUnavailable,
		Cause: errors.New("control plane unavailable"),
	}
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)

	_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
		UserID:      "end-user-id",
		Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
	}, time.Minute)
	requireRunError(t, err, RunFailureServiceNotReady)
	require.ErrorContains(t, err, "run admission is temporarily unavailable")
	require.ErrorIs(t, err, controlPlane.beginRunErr)
}

func TestAdmitRunFailsFileRunsOnAdmissionErrors(t *testing.T) {
	tests := map[string]struct {
		beginErr *enterpriseclient.BeginRunError
		code     RunFailureCode
		message  string
	}{
		"invalid argument": {
			beginErr: &enterpriseclient.BeginRunError{Kind: enterpriseclient.BeginRunInvalidArgument, Cause: errors.New("bad file")},
			code:     RunFailureInvalidRequest,
			message:  "workflow file is invalid",
		},
		"not found": {
			beginErr: &enterpriseclient.BeginRunError{Kind: enterpriseclient.BeginRunNotFound, Cause: errors.New("no file")},
			code:     RunFailureNotFound,
			message:  "workflow file was not found",
		},
		"revision retired": {
			beginErr: &enterpriseclient.BeginRunError{Kind: enterpriseclient.BeginRunRevisionRetired, Cause: errors.New("revision retired")},
			code:     RunFailureServiceNotReady,
			message:  "deployment changed; retry against the current deployment",
		},
		"unavailable": {
			beginErr: &enterpriseclient.BeginRunError{Kind: enterpriseclient.BeginRunUnavailable, Cause: errors.New("outage with secret-token")},
			code:     RunFailureServiceNotReady,
			message:  "run admission is temporarily unavailable",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			controlPlane.beginRunErr = tt.beginErr
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)

			_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
				UserID:      "end-user-id",
				Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
				Inputs: map[string]any{
					"document": testRunFile("11111111-1111-4111-8111-111111111111", "document", localFileTransfer),
				},
			}, time.Minute)

			requireRunError(t, err, tt.code)
			require.ErrorIs(t, err, tt.beginErr)
			require.Equal(t, tt.message, err.Error())
			require.NotContains(t, err.Error(), "secret-token")
		})
	}
}

func testWorkflowRunAttribution(t *testing.T, invokeFrom runtimeidentity.InvokeFrom, userID string, userFrom runtimeidentity.UserFrom) WorkflowRunAttribution {
	t.Helper()
	authType := runtimeidentity.UserAuthType("")
	if invokeFrom == runtimeidentity.InvokeFromWebApp {
		authType = runtimeidentity.UserAuthTypePublic
	}
	attribution, err := NewWorkflowRunAttribution(userID, userFrom, invokeFrom, authType)
	require.NoError(t, err)
	return attribution
}

func testRunFile(id, fileType, transfer string) map[string]any {
	return map[string]any{
		"type":            fileType,
		"transfer_method": transfer,
		"upload_file_id":  id,
	}
}

func TestAdmitRunChecksFilesAgainstTheFrozenPolicy(t *testing.T) {
	uploadID := "11111111-1111-4111-8111-111111111111"
	imageID := "22222222-2222-4222-8222-222222222222"
	tests := map[string]struct {
		policy  *appdeploy.FilePolicy
		request WorkflowRunRequest
		wantErr string
	}{
		"a system file of an unlisted type is refused": {
			policy: &appdeploy.FilePolicy{Enabled: true, ImageNumberLimits: 3, AllowedTypes: []string{"image"}},
			request: WorkflowRunRequest{
				Files: []any{testRunFile(uploadID, "document", localFileTransfer)},
			},
			wantErr: "file type is not allowed",
		},
		"a system file arriving by an unlisted method is refused": {
			policy: &appdeploy.FilePolicy{Enabled: true, ImageNumberLimits: 3, AllowedMethods: []string{"local_file"}},
			request: WorkflowRunRequest{
				Files: []any{map[string]any{
					"type": "document", "transfer_method": remoteFileTransfer, "url": "https://example.com/a.pdf",
				}},
			},
			wantErr: "file transfer method is not allowed",
		},
		"more system files than the app allows are refused": {
			policy: &appdeploy.FilePolicy{Enabled: true, NumberLimits: 1, ImageNumberLimits: 3},
			request: WorkflowRunRequest{Files: []any{
				testRunFile(uploadID, "document", localFileTransfer),
				testRunFile(imageID, "document", localFileTransfer),
			}},
			wantErr: "too many files",
		},
		"more system images than the app allows are refused": {
			policy: &appdeploy.FilePolicy{Enabled: true, ImageNumberLimits: 1},
			request: WorkflowRunRequest{Files: []any{
				testRunFile(uploadID, "image", localFileTransfer),
				testRunFile(imageID, "image", localFileTransfer),
			}},
			wantErr: "too many image files",
		},
		"a tool file is exempt from the upload rules": {
			policy: &appdeploy.FilePolicy{Enabled: true, ImageNumberLimits: 3, AllowedTypes: []string{"image"}},
			request: WorkflowRunRequest{Files: []any{map[string]any{
				"type": "document", "transfer_method": toolFileTransfer, "tool_file_id": uploadID,
			}}},
		},
		"a file under a variable that cannot hold one is refused": {
			policy: &appdeploy.FilePolicy{PlainVariables: []string{"topic"}},
			request: WorkflowRunRequest{Inputs: map[string]any{
				"topic": testRunFile(uploadID, "document", localFileTransfer),
			}},
			wantErr: "input variable cannot hold a file",
		},
		"a file under a name the form never declared is left alone": {
			policy: &appdeploy.FilePolicy{PlainVariables: []string{"topic"}},
			request: WorkflowRunRequest{Inputs: map[string]any{
				"stray": testRunFile(uploadID, "document", localFileTransfer),
			}},
		},
		"a single file variable refuses a list": {
			policy: &appdeploy.FilePolicy{FileVariables: []appdeploy.FileVariablePolicy{{Name: "cover"}}},
			request: WorkflowRunRequest{Inputs: map[string]any{
				"cover": []any{testRunFile(uploadID, "image", localFileTransfer)},
			}},
			wantErr: "file input takes a single file",
		},
		"a file list variable refuses more files than it declares": {
			policy: &appdeploy.FilePolicy{FileVariables: []appdeploy.FileVariablePolicy{
				{Name: "attachments", List: true, MaxLength: 1},
			}},
			request: WorkflowRunRequest{Inputs: map[string]any{
				"attachments": []any{
					testRunFile(uploadID, "document", localFileTransfer),
					testRunFile(imageID, "document", localFileTransfer),
				},
			}},
			wantErr: "too many files for a file list input",
		},
		"a file variable holds its own type rules": {
			policy: &appdeploy.FilePolicy{FileVariables: []appdeploy.FileVariablePolicy{
				{Name: "cover", AllowedTypes: []string{"image"}},
			}},
			request: WorkflowRunRequest{Inputs: map[string]any{
				"cover": testRunFile(uploadID, "document", localFileTransfer),
			}},
			wantErr: "file type is not allowed",
		},
		"an app-level rule does not govern a file variable": {
			policy: &appdeploy.FilePolicy{
				AllowedTypes:  []string{"image"},
				FileVariables: []appdeploy.FileVariablePolicy{{Name: "cover"}},
			},
			request: WorkflowRunRequest{Inputs: map[string]any{
				"cover": testRunFile(uploadID, "document", localFileTransfer),
			}},
		},
		"a revision that froze no policy leaves every file alone": {
			request: WorkflowRunRequest{
				Files: []any{testRunFile(uploadID, "document", localFileTransfer)},
				Inputs: map[string]any{
					"topic": testRunFile(imageID, "document", localFileTransfer),
				},
			},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)
			request := test.request
			request.UserID = "end-user-id"
			request.Attribution = testWorkflowRunAttribution(
				t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser)

			_, err = runner.admitRun(
				context.Background(),
				WorkflowTarget{},
				PreparedRevision{Kind: appdeploy.KindWorkflow, FilePolicy: test.policy},
				request,
				time.Minute,
			)

			if test.wantErr == "" {
				require.NoError(t, err)
				return
			}
			requireRunError(t, err, RunFailureInvalidRequest)
			require.ErrorContains(t, err, test.wantErr)
			require.Empty(t, controlPlane.beginRuns)
		})
	}
}

func TestAdmitRunChecksTheStoredFileAgainstTheExtensionWhitelist(t *testing.T) {
	uploadID := "11111111-1111-4111-8111-111111111111"
	tests := map[string]struct {
		extension string
		wantErr   bool
	}{
		"an extension on the whitelist passes":        {extension: ".zip"},
		"an extension the whitelist omits is refused": {extension: ".exe", wantErr: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			controlPlane.beginRunContext = &enterpriseclient.RunFileContext{
				Grant: "grant-token",
				Files: []enterpriseclient.RunFile{{
					ID:        uploadID,
					Kind:      enterpriseclient.RunFileKindUpload,
					Extension: test.extension,
					MIMEType:  "application/octet-stream",
				}},
			}
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)

			_, err = runner.admitRun(
				context.Background(),
				WorkflowTarget{},
				PreparedRevision{
					Kind: appdeploy.KindWorkflow,
					FilePolicy: &appdeploy.FilePolicy{
						Enabled:           true,
						ImageNumberLimits: 3,
						AllowedTypes:      []string{"custom"},
						AllowedExtensions: []string{".zip"},
					},
				},
				WorkflowRunRequest{
					UserID:      "end-user-id",
					Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
					Files:       []any{testRunFile(uploadID, "custom", localFileTransfer)},
				},
				time.Minute,
			)

			// The whitelist answers to what Dify stored, so the call reaches
			// the control plane before it can be checked at all.
			require.Len(t, controlPlane.beginRuns, 1)
			if !test.wantErr {
				require.NoError(t, err)
				return
			}
			requireRunError(t, err, RunFailureInvalidRequest)
			require.ErrorContains(t, err, "file extension is not allowed")
		})
	}
}

func TestAdmitRunHoldsAServiceAPIWorkflowToTheDetectedFileType(t *testing.T) {
	uploadID := "11111111-1111-4111-8111-111111111111"
	tests := map[string]struct {
		kind       appdeploy.Kind
		invokeFrom runtimeidentity.InvokeFrom
		wantErr    bool
	}{
		"a workflow over the service api is held to the detected type": {
			kind:       appdeploy.KindWorkflow,
			invokeFrom: runtimeidentity.InvokeFromServiceAPI,
			wantErr:    true,
		},
		"a workflow reached from the webapp keeps dify's lenient reading": {
			kind:       appdeploy.KindWorkflow,
			invokeFrom: runtimeidentity.InvokeFromWebApp,
		},
		"a chatflow keeps dify's lenient reading over the service api too": {
			kind:       appdeploy.KindChatflow,
			invokeFrom: runtimeidentity.InvokeFromServiceAPI,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			controlPlane.beginRunContext = &enterpriseclient.RunFileContext{
				Grant: "grant-token",
				Files: []enterpriseclient.RunFile{{
					ID:        uploadID,
					Kind:      enterpriseclient.RunFileKindUpload,
					Extension: ".pdf",
					MIMEType:  "application/pdf",
				}},
			}
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)

			_, err = runner.admitRun(
				context.Background(),
				WorkflowTarget{},
				PreparedRevision{
					Kind:       test.kind,
					FilePolicy: &appdeploy.FilePolicy{Enabled: true, ImageNumberLimits: 3},
				},
				WorkflowRunRequest{
					UserID:      "end-user-id",
					Attribution: testWorkflowRunAttribution(t, test.invokeFrom, "end-user-id", runtimeidentity.UserFromEndUser),
					Files:       []any{testRunFile(uploadID, "image", localFileTransfer)},
					Chat:        testFilePolicyChat(test.kind),
				},
				time.Minute,
			)

			if !test.wantErr {
				require.NoError(t, err)
				return
			}
			requireRunError(t, err, RunFailureInvalidRequest)
			require.ErrorContains(t, err, "declared file type does not match the file")
		})
	}
}

func testFilePolicyChat(kind appdeploy.Kind) *ChatRequest {
	if kind != appdeploy.KindChatflow {
		return nil
	}
	return &ChatRequest{Query: "hi"}
}

func TestRunWorkflowDropsSystemFilesWhenUploadsAreOff(t *testing.T) {
	systemFileID := "11111111-1111-4111-8111-111111111111"
	inputFileID := "22222222-2222-4222-8222-222222222222"
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	controlPlane := runner.controlPlane.(*fakeControlPlane)
	bundle := testRevisionBundle(deployment, appdeploy.KindWorkflow)
	bundle.FilePolicy = &appdeploy.FilePolicy{
		FileVariables: []appdeploy.FileVariablePolicy{{Name: "cover"}},
	}
	controlPlane.bundles[deployment.Serving.RevisionID] = bundle
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))
	request := testServiceAPIWorkflowRunRequest()
	request.Files = []any{testRunFile(systemFileID, "document", localFileTransfer)}
	request.Inputs = map[string]any{"cover": testRunFile(inputFileID, "document", localFileTransfer)}

	session, err := runner.RunWorkflow(context.Background(), testWorkflowTarget(deployment), request)
	require.NoError(t, err)
	waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	terminal, err := session.Wait(waitCtx)
	require.NoError(t, err)
	require.Nil(t, terminal.Failure)

	// The fake worker echoes the run payload it was handed back as its outputs.
	require.NotContains(t, string(terminal.Payload), systemFileID)
	require.Contains(t, string(terminal.Payload), inputFileID)
	require.Len(t, controlPlane.beginRuns, 1)
	require.Equal(t,
		[]enterpriseclient.RunFileRef{{ID: inputFileID, Kind: enterpriseclient.RunFileKindUpload}},
		controlPlane.beginRuns[0].Files,
		"a dropped system file is never granted either")
}

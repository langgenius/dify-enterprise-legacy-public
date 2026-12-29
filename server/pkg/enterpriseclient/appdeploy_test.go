package enterpriseclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

const (
	testTenantID          = "ab5379c7-7856-407e-86a8-2ab1389201e9"
	testAppID             = "9bd7fea3-9993-4f17-9f88-e086960dd7d3"
	testEnvironmentID     = "15fcad42-e309-4b17-bfa6-9b86a29e9c0b"
	testDeploymentID      = "00d6b302-96c8-4e7e-b5de-7c9db9d2f577"
	testRevisionID        = "1377fb7b-5cbd-4d6e-a81d-03d778864c5e"
	testRetiredRevisionID = "bb54827e-1f21-40d6-a344-97e95efbbcb6"
	testRetirementID      = "2ce79b0b-7680-443b-95a5-b73af47a2c71"
	testCredentialID      = "6818c319-e535-4188-866d-1161134a194a"
)

func TestAppDeployDialTargetUsesEndpointTransport(t *testing.T) {
	t.Setenv("APP_RUNNER_CONTROL_TLS_CLIENT_CERT", "")
	t.Setenv("APP_RUNNER_CONTROL_TLS_CLIENT_KEY", "")
	for _, test := range []struct {
		scheme   string
		protocol string
	}{
		{scheme: "grpc://", protocol: "insecure"},
		{scheme: "http://", protocol: "insecure"},
		{scheme: "grpcs://", protocol: "tls"},
		{scheme: "https://", protocol: "tls"},
		{scheme: "", protocol: "tls"},
	} {
		t.Run(test.scheme, func(t *testing.T) {
			target, transport, err := appDeployDialTarget(test.scheme + "enterprise:9000")
			require.NoError(t, err)
			require.Equal(t, "enterprise:9000", target)
			require.Equal(t, test.protocol, transport.Info().SecurityProtocol)
		})
	}
}

func TestReconcileReauthenticatesOnce(t *testing.T) {
	t.Parallel()

	var exchangeCalls, reconcileCalls int
	rpc := &testRunnerControlClient{
		exchange: func(context.Context, *appdeployv1.ExchangeTokenRequest) (*appdeployv1.ExchangeTokenResponse, error) {
			exchangeCalls++
			return &appdeployv1.ExchangeTokenResponse{
				AccessToken: "token-" + string(rune('0'+exchangeCalls)),
				ExpiresAt:   timestamppb.New(time.Now().Add(time.Hour)),
			}, nil
		},
		reconcile: func(ctx context.Context, _ *appdeployv1.ReconcileRequest) (*appdeployv1.ReconcileResponse, error) {
			reconcileCalls++
			values, _ := metadata.FromOutgoingContext(ctx)
			_, hasDeadline := ctx.Deadline()
			require.True(t, hasDeadline)
			if reconcileCalls == 1 {
				require.Equal(t, []string{"Bearer token-1"}, values.Get("authorization"))
				return nil, status.Error(codes.Unauthenticated, "expired")
			}
			require.Equal(t, []string{"Bearer token-2"}, values.Get("authorization"))
			return testApplyResponse(1, nil), nil
		},
	}
	client := testAppDeployClient(rpc)

	response, err := client.Reconcile(context.Background(), AppliedRunnerState{}, RunnerReceiptBatch{})
	require.NoError(t, err)
	require.Equal(t, ReconcileDirectiveApply, response.Directive)
	require.Equal(t, 2, exchangeCalls)
	require.Equal(t, 2, reconcileCalls)
}

func TestReconcileDoesNotRetryTransportOrBusinessErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		err  error
	}{
		{name: "transport", err: status.Error(codes.Unavailable, "unavailable")},
		{name: "business", err: status.Error(codes.FailedPrecondition, "assignment revision ahead")},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var calls int
			client := testAppDeployClient(&testRunnerControlClient{
				exchange: validExchange,
				reconcile: func(context.Context, *appdeployv1.ReconcileRequest) (*appdeployv1.ReconcileResponse, error) {
					calls++
					return nil, test.err
				},
			})

			_, err := client.Reconcile(context.Background(), AppliedRunnerState{}, RunnerReceiptBatch{})
			require.Error(t, err)
			require.Equal(t, 1, calls)
		})
	}
}

func TestReconcileRetriesUnauthenticatedOnlyOnce(t *testing.T) {
	t.Parallel()

	var exchangeCalls, reconcileCalls int
	client := testAppDeployClient(&testRunnerControlClient{
		exchange: func(context.Context, *appdeployv1.ExchangeTokenRequest) (*appdeployv1.ExchangeTokenResponse, error) {
			exchangeCalls++
			return validExchange(context.Background(), nil)
		},
		reconcile: func(context.Context, *appdeployv1.ReconcileRequest) (*appdeployv1.ReconcileResponse, error) {
			reconcileCalls++
			return nil, status.Error(codes.Unauthenticated, "expired")
		},
	})

	_, err := client.Reconcile(context.Background(), AppliedRunnerState{}, RunnerReceiptBatch{})
	require.Error(t, err)
	require.Equal(t, 2, exchangeCalls)
	require.Equal(t, 2, reconcileCalls)
}

func TestReconcileMapsResultsAndDesiredAssignments(t *testing.T) {
	t.Parallel()

	ref := testAssignedRevisionRef()
	failure := appdeploy.PreparationFailureRuntimeUnavailable
	rpc := &testRunnerControlClient{
		exchange: validExchange,
		reconcile: func(_ context.Context, request *appdeployv1.ReconcileRequest) (*appdeployv1.ReconcileResponse, error) {
			require.Equal(t, int64(8), request.GetApplied().GetAssignmentRevision())
			require.Equal(t, int64((20 * time.Minute).Milliseconds()), request.GetApplied().GetRuntimePolicy().GetMaxExecutionTimeMs())
			require.Len(t, request.GetReceipts(), 2)
			require.NotNil(t, request.GetReceipts()[0].GetPreparation().GetSucceeded())
			failed := request.GetReceipts()[1].GetPreparation().GetFailed()
			require.Equal(t, appdeployv1.PreparationFailureKind_PREPARATION_FAILURE_KIND_RUNTIME_UNAVAILABLE, failed.GetKind())
			serverTime := time.Now().UTC()
			return &appdeployv1.ReconcileResponse{
				ServerTime:           timestamppb.New(serverTime),
				RuntimePolicy:        testRuntimePolicyProto(),
				ReceiptsAcknowledged: true,
				Desired: &appdeployv1.ReconcileResponse_Apply{
					Apply: &appdeployv1.DesiredAssignments{
						AssignmentRevision: 9,
						Deployments: []*appdeployv1.DeploymentAssignment{{
							TenantId:          testTenantID,
							AppId:             testAppID,
							EnvironmentId:     testEnvironmentID,
							DeploymentId:      testDeploymentID,
							ControlGeneration: 9,
							Preparing: &appdeployv1.RevisionAssignment{
								RevisionId: testRevisionID,
								Generation: 9,
							},
							Retirements: []*appdeployv1.RevisionRetirement{{
								RetirementId:         testRetirementID,
								RevisionId:           testRetiredRevisionID,
								AssignmentGeneration: 4,
							}},
						}},
					},
				},
			}, nil
		},
	}

	response, err := testAppDeployClient(rpc).Reconcile(t.Context(), AppliedRunnerState{
		AssignmentRevision: 8,
		RuntimePolicy:      &appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute},
	}, RunnerReceiptBatch{
		Preparations: []PreparationReceipt{
			{Revision: ref},
			{Revision: AssignedRevisionRef{
				TenantID:      ref.TenantID,
				AppID:         ref.AppID,
				EnvironmentID: ref.EnvironmentID,
				DeploymentID:  ref.DeploymentID,
				RevisionID:    ref.RevisionID,
				Generation:    2,
			}, Failure: &failure},
		},
	})
	require.NoError(t, err)
	require.Equal(t, ReconcileDirectiveApply, response.Directive)
	require.True(t, response.ReceiptsAcknowledged)
	require.Equal(t, int64(9), response.Assignments.AssignmentRevision)
	require.Len(t, response.Assignments.Deployments, 1)
}

func TestReconcileDefaultsStepsAnOlderEnterpriseLeavesUnset(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		steps int64
		want  int64
	}{
		{steps: 0, want: appdeploy.DefaultWorkflowMaxExecutionSteps},
		{steps: 12, want: 12},
	} {
		policy := testRuntimePolicyProto()
		policy.MaxExecutionSteps = test.steps
		response, err := reconcileResponseFromProto(&appdeployv1.ReconcileResponse{
			ServerTime:    timestamppb.Now(),
			RuntimePolicy: policy,
			Desired:       &appdeployv1.ReconcileResponse_Drain{Drain: &appdeployv1.DrainDirective{}},
		})
		require.NoError(t, err)
		require.Equal(t, test.want, response.RuntimePolicy.WorkflowMaxExecutionSteps)
	}
}

func TestReconcileRejectsDuplicateResultsBeforeAuthentication(t *testing.T) {
	t.Parallel()

	client := testAppDeployClient(&testRunnerControlClient{})
	ref := testAssignedRevisionRef()
	_, err := client.Reconcile(t.Context(), AppliedRunnerState{}, RunnerReceiptBatch{
		Preparations: []PreparationReceipt{{Revision: ref}, {Revision: ref}},
	})
	require.ErrorIs(t, err, ErrInvalidAppDeployInput)
}

func TestReconcileDistinguishesEmptyAssignmentsAndDrain(t *testing.T) {
	t.Parallel()

	empty, err := reconcileResponseFromProto(&appdeployv1.ReconcileResponse{
		ServerTime:    timestamppb.Now(),
		RuntimePolicy: testRuntimePolicyProto(),
		Desired: &appdeployv1.ReconcileResponse_Apply{
			Apply: &appdeployv1.DesiredAssignments{AssignmentRevision: 3},
		},
	})
	require.NoError(t, err)
	require.Equal(t, ReconcileDirectiveApply, empty.Directive)
	require.Equal(t, int64(3), empty.Assignments.AssignmentRevision)
	require.Empty(t, empty.Assignments.Deployments)

	drain, err := reconcileResponseFromProto(&appdeployv1.ReconcileResponse{
		ServerTime:    timestamppb.Now(),
		RuntimePolicy: testRuntimePolicyProto(),
		Desired: &appdeployv1.ReconcileResponse_Drain{
			Drain: &appdeployv1.DrainDirective{},
		},
	})
	require.NoError(t, err)
	require.Equal(t, ReconcileDirectiveDrain, drain.Directive)

	_, err = reconcileResponseFromProto(&appdeployv1.ReconcileResponse{})
	require.ErrorIs(t, err, ErrInvalidAppDeployData)
}

func TestBeginRunUsesGenerationFencedRevision(t *testing.T) {
	t.Parallel()

	fileID := testCredentialID
	ref := testAssignedRevisionRef()
	expiresAt := time.Now().Add(time.Hour).Truncate(time.Second)
	rpc := &testRunnerControlClient{
		exchange: validExchange,
		beginRun: func(ctx context.Context, request *appdeployv1.BeginRunRequest) (*appdeployv1.BeginRunResponse, error) {
			values, _ := metadata.FromOutgoingContext(ctx)
			require.Equal(t, []string{"Bearer token"}, values.Get("authorization"))
			require.Equal(t, testDeploymentID, request.GetRevision().GetDeploymentId())
			require.Equal(t, testRevisionID, request.GetRevision().GetRevisionId())
			require.Equal(t, int64(1), request.GetRevision().GetAssignmentGeneration())
			require.Equal(t, RunPrincipalWebAppEndUser, request.GetPrincipalType())
			require.Equal(t, "11111111-1111-4111-8111-111111111111", request.GetPrincipalId())
			require.Empty(t, request.GetUser())
			require.Positive(t, request.GetDeadlineUnix())
			require.Len(t, request.GetFiles(), 1)
			require.Equal(t, fileID, request.GetFiles()[0].GetId())
			require.Equal(t, RunFileKindUpload, request.GetFiles()[0].GetKind())
			return &appdeployv1.BeginRunResponse{FileContext: &appdeployv1.RunFileContext{
				Grant:         "grant-token",
				ExpiresAt:     expiresAt.Unix(),
				Limits:        &appdeployv1.RunFileLimits{FileSizeLimit: 15, BatchCountLimit: 5},
				ProduceLimits: &appdeployv1.RunProduceLimits{MaxOutputFiles: 50},
				Files: []*appdeployv1.RunFile{{
					Id:        fileID,
					Kind:      RunFileKindUpload,
					Name:      "input.txt",
					Size:      5,
					Extension: ".txt",
					MimeType:  "text/plain",
				}},
			}}, nil
		},
	}

	admission, err := testAppDeployClient(rpc).BeginRun(context.Background(), BeginRunRequest{
		Revision:  ref,
		Principal: RunPrincipal{Type: RunPrincipalWebAppEndUser, EndUserID: "11111111-1111-4111-8111-111111111111"},
		Files:     []RunFileRef{{ID: fileID, Kind: RunFileKindUpload}},
		Deadline:  time.Now().Add(time.Minute),
	})
	require.NoError(t, err)
	require.Equal(t, RunFileContext{
		Grant:         "grant-token",
		ExpiresAt:     time.Unix(expiresAt.Unix(), 0).UTC(),
		Limits:        RunFileLimits{FileSizeLimit: 15, BatchCountLimit: 5},
		ProduceLimits: RunProduceLimits{MaxOutputFiles: 50},
		Files: []RunFile{{
			ID:        fileID,
			Kind:      RunFileKindUpload,
			Name:      "input.txt",
			Extension: ".txt",
			MIMEType:  "text/plain",
			Size:      5,
		}},
	}, admission.Files)
	require.Nil(t, admission.Chat)
}

func TestBeginRunRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	valid := func() BeginRunRequest {
		return BeginRunRequest{
			Revision:  testAssignedRevisionRef(),
			Principal: RunPrincipal{Type: RunPrincipalWebAppEndUser, EndUserID: "11111111-1111-4111-8111-111111111111"},
			Files:     []RunFileRef{{ID: testCredentialID, Kind: RunFileKindUpload}},
			Deadline:  time.Now().Add(time.Minute),
		}
	}
	tests := map[string]func(*BeginRunRequest){
		"unknown principal type":   func(r *BeginRunRequest) { r.Principal.Type = "console" },
		"webapp non-uuid subject":  func(r *BeginRunRequest) { r.Principal.EndUserID = "alice" },
		"service api missing user": func(r *BeginRunRequest) { r.Principal.Type = RunPrincipalServiceAPIUser; r.Principal.EndUserID = "" },
		"unknown file kind":        func(r *BeginRunRequest) { r.Files[0].Kind = "attachment" },
		"non-uuid file id":         func(r *BeginRunRequest) { r.Files[0].ID = "file" },
		"duplicate file id": func(r *BeginRunRequest) {
			r.Files = append(r.Files, RunFileRef{ID: testCredentialID, Kind: RunFileKindTool})
		},
		"zero deadline": func(r *BeginRunRequest) { r.Deadline = time.Time{} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			request := valid()
			mutate(&request)

			_, err := testAppDeployClient(&testRunnerControlClient{exchange: validExchange}).
				BeginRun(t.Context(), request)

			require.ErrorIs(t, err, ErrInvalidAppDeployInput)
		})
	}
}

func TestBeginRunRejectsMismatchedFileMetadata(t *testing.T) {
	t.Parallel()

	tests := map[string]*appdeployv1.RunFileContext{
		"missing context": nil,
		"grantless context": {
			ProduceLimits: &appdeployv1.RunProduceLimits{MaxOutputFiles: 50},
		},
		"missing file metadata": {
			Grant:     "grant-token",
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		},
		"unrequested file": {
			Grant:     "grant-token",
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
			Files: []*appdeployv1.RunFile{{
				Id:       testDeploymentID,
				Kind:     RunFileKindUpload,
				Name:     "other.txt",
				MimeType: "text/plain",
			}},
		},
		"kind mismatch": {
			Grant:     "grant-token",
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
			Files: []*appdeployv1.RunFile{{
				Id:       testCredentialID,
				Kind:     RunFileKindTool,
				Name:     "input.txt",
				MimeType: "text/plain",
			}},
		},
	}
	for name, fileContext := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := testAppDeployClient(&testRunnerControlClient{
				exchange: validExchange,
				beginRun: func(context.Context, *appdeployv1.BeginRunRequest) (*appdeployv1.BeginRunResponse, error) {
					return &appdeployv1.BeginRunResponse{FileContext: fileContext}, nil
				},
			})

			_, err := client.BeginRun(t.Context(), BeginRunRequest{
				Revision:  testAssignedRevisionRef(),
				Principal: RunPrincipal{Type: RunPrincipalWebAppEndUser, EndUserID: "11111111-1111-4111-8111-111111111111"},
				Files:     []RunFileRef{{ID: testCredentialID, Kind: RunFileKindUpload}},
				Deadline:  time.Now().Add(time.Minute),
			})

			var beginErr *BeginRunError
			require.ErrorAs(t, err, &beginErr)
			require.Equal(t, BeginRunUnavailable, beginErr.Kind)
			require.ErrorIs(t, err, ErrInvalidAppDeployData)
		})
	}
}

func TestBeginRunClassifiesFinalError(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		cause error
		kind  BeginRunErrorKind
	}{
		"invalid argument": {
			cause: status.Error(codes.InvalidArgument, "invalid file"),
			kind:  BeginRunInvalidArgument,
		},
		"not found": {
			cause: status.Error(codes.NotFound, "file not found"),
			kind:  BeginRunNotFound,
		},
		"revision retired": {
			cause: kerrors.New(
				412,
				appdeployv1.ErrorReason_APPDEPLOY_REVISION_RETIRED.String(),
				"deployment revision retired",
			).GRPCStatus().Err(),
			kind: BeginRunRevisionRetired,
		},
		"other failed precondition": {
			cause: status.Error(codes.FailedPrecondition, "chat context too large"),
			kind:  BeginRunUnavailable,
		},
		"unavailable": {
			cause: status.Error(codes.Unavailable, "control plane unavailable"),
			kind:  BeginRunUnavailable,
		},
		"deadline exceeded": {
			cause: status.Error(codes.DeadlineExceeded, "control plane timeout"),
			kind:  BeginRunUnavailable,
		},
		"context deadline exceeded": {
			cause: context.DeadlineExceeded,
			kind:  BeginRunUnavailable,
		},
		"other": {
			cause: errors.New("begin run failed"),
			kind:  BeginRunUnavailable,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := testAppDeployClient(&testRunnerControlClient{
				exchange: validExchange,
				beginRun: func(context.Context, *appdeployv1.BeginRunRequest) (*appdeployv1.BeginRunResponse, error) {
					return nil, tt.cause
				},
			})

			_, err := client.BeginRun(t.Context(), BeginRunRequest{
				Revision:  testAssignedRevisionRef(),
				Principal: RunPrincipal{Type: RunPrincipalServiceAPIUser, ServiceAPIUser: "alice"},
				Deadline:  time.Now().Add(time.Minute),
			})

			var beginErr *BeginRunError
			require.ErrorAs(t, err, &beginErr)
			require.Equal(t, tt.kind, beginErr.Kind)
			require.ErrorIs(t, err, tt.cause)
			require.Equal(t, tt.cause.Error(), err.Error())
		})
	}
}

func TestBeginRunErrorZeroValueIsSafe(t *testing.T) {
	var nilErr *BeginRunError
	require.Equal(t, "begin run failed", nilErr.Error())
	require.NoError(t, nilErr.Unwrap())

	err := &BeginRunError{Kind: BeginRunNotFound}
	require.Equal(t, "begin run failed", err.Error())
	require.NoError(t, err.Unwrap())
}

func TestBeginRunClassifiesAfterReauthentication(t *testing.T) {
	t.Parallel()

	var exchangeCalls, beginCalls int
	finalCause := status.Error(codes.NotFound, "file not found")
	client := testAppDeployClient(&testRunnerControlClient{
		exchange: func(context.Context, *appdeployv1.ExchangeTokenRequest) (*appdeployv1.ExchangeTokenResponse, error) {
			exchangeCalls++
			return &appdeployv1.ExchangeTokenResponse{
				AccessToken: "token",
				ExpiresAt:   timestamppb.New(time.Now().Add(time.Hour)),
			}, nil
		},
		beginRun: func(context.Context, *appdeployv1.BeginRunRequest) (*appdeployv1.BeginRunResponse, error) {
			beginCalls++
			if beginCalls == 1 {
				return nil, status.Error(codes.Unauthenticated, "expired")
			}
			return nil, finalCause
		},
	})

	_, err := client.BeginRun(t.Context(), BeginRunRequest{
		Revision:  testAssignedRevisionRef(),
		Principal: RunPrincipal{Type: RunPrincipalServiceAPIUser, ServiceAPIUser: "alice"},
		Deadline:  time.Now().Add(time.Minute),
	})

	var beginErr *BeginRunError
	require.ErrorAs(t, err, &beginErr)
	require.Equal(t, BeginRunNotFound, beginErr.Kind)
	require.ErrorIs(t, err, finalCause)
	require.Equal(t, 2, exchangeCalls)
	require.Equal(t, 2, beginCalls)
}

func TestResolveRevisionSecretsUsesGenerationFencedRevision(t *testing.T) {
	t.Parallel()

	ref := testAssignedRevisionRef()
	rpc := &testRunnerControlClient{
		exchange: validExchange,
		resolveRevisionSecrets: func(_ context.Context, request *appdeployv1.ResolveRevisionSecretsRequest) (*appdeployv1.ResolveRevisionSecretsResponse, error) {
			require.Equal(t, testDeploymentID, request.GetRevision().GetDeploymentId())
			require.Equal(t, testRevisionID, request.GetRevision().GetRevisionId())
			require.Equal(t, int64(1), request.GetRevision().GetAssignmentGeneration())
			return &appdeployv1.ResolveRevisionSecretsResponse{
				SecretEnv: map[string]string{"API_KEY": "secret"},
				Credentials: []*appdeployv1.Credential{{
					ProviderId: "openai",
					Category:   appdeployv1.PluginCategory_PLUGIN_CATEGORY_MODEL,
					Payload:    []byte(`{"api_key":"secret"}`),
				}},
			}, nil
		},
	}

	secrets, err := testAppDeployClient(rpc).ResolveRevisionSecrets(t.Context(), ref)
	require.NoError(t, err)
	require.Equal(t, "secret", secrets.SecretEnv["API_KEY"])
	require.Len(t, secrets.Credentials, 1)
	require.Equal(t, "openai", secrets.Credentials[0].ProviderID)
	require.Equal(t, []byte(`{"api_key":"secret"}`), secrets.Credentials[0].Payload)
}

func TestTokenWaitHonorsCallerCancellation(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	client := testAppDeployClient(&testRunnerControlClient{
		exchange: func(context.Context, *appdeployv1.ExchangeTokenRequest) (*appdeployv1.ExchangeTokenResponse, error) {
			close(started)
			<-release
			return validExchange(context.Background(), nil)
		},
	})

	first := make(chan error, 1)
	go func() {
		_, err := client.accessToken(context.Background())
		first <- err
	}()
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.accessToken(ctx)
	require.ErrorIs(t, err, context.Canceled)

	close(release)
	require.NoError(t, <-first)
}

func TestRevisionBundleRejectsMismatchedIdentity(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	header := testBundleHeader(assigned)
	header.AssignmentGeneration++
	_, err := revisionBundleFromHeader(header, assigned, []byte("dsl"), nil)
	require.ErrorIs(t, err, ErrInvalidAppDeployData)
}

func TestRevisionBundleRejectsMissingSourceVersion(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	dsl := []byte("dsl")
	for _, sourceVersion := range []string{"", "  "} {
		header := testBundleHeader(assigned)
		header.SourceVersion = sourceVersion
		header.DslHash = dslHash(dsl)
		_, err := revisionBundleFromHeader(header, assigned, dsl, nil)
		require.ErrorIs(t, err, ErrInvalidAppDeployData)
	}
}

func TestRevisionBundleRequiresHeaderBeforeDSL(t *testing.T) {
	t.Parallel()

	_, err := revisionBundleFromStream(&testBundleStream{chunks: []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: []byte("dsl")}},
	}}, testAssignedRevisionRef())
	require.ErrorIs(t, err, ErrInvalidAppDeployData)
}

func TestRevisionBundleCombinesDSLChunks(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	dsl := []byte("first-second")
	header := testBundleHeader(assigned)
	header.DslHash = dslHash(dsl)
	bundle, err := revisionBundleFromStream(&testBundleStream{chunks: []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Header{Header: header}},
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: []byte("first-")}},
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: []byte("second")}},
	}}, assigned)
	require.NoError(t, err)
	require.Equal(t, dsl, bundle.DSL)
	require.Equal(t, assigned.TenantID, bundle.TenantID)
	require.Equal(t, assigned.AppID, bundle.AppID)
	require.Equal(t, assigned.EnvironmentID, bundle.EnvironmentID)
	require.Equal(t, assigned.DeploymentID, bundle.DeploymentID)
	require.Equal(t, assigned.RevisionID, bundle.RevisionID)
	require.Equal(t, "test-version", bundle.SourceVersion)
}

func TestRevisionBundleCarriesLLMPluginDependency(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	dsl := []byte("dsl")
	header := testBundleHeader(assigned)
	header.DslHash = dslHash(dsl)
	header.Env = []*appdeployv1.RuntimeEnvValue{
		{
			Key:                    "MODEL",
			Value:                  `{"provider":"langgenius/openai/openai","model":"gpt-5"}`,
			ValueType:              appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_LLM,
			PluginUniqueIdentifier: "langgenius/openai:0.3.8@test",
		},
		{
			Key:       "UNUSED_MODEL",
			Value:     `{"provider":"langgenius/openai/openai","model":"gpt-4"}`,
			ValueType: appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_LLM,
		},
	}

	bundle, err := revisionBundleFromHeader(header, assigned, dsl, nil)

	require.NoError(t, err)
	require.Equal(t, "langgenius/openai:0.3.8@test", bundle.Environment[0].PluginUniqueIdentifier)
	require.Empty(t, bundle.Environment[1].PluginUniqueIdentifier)
}

func TestRevisionBundleRejectsMismatchedEnvironmentPluginDependency(t *testing.T) {
	t.Parallel()

	tests := map[string]*appdeployv1.RuntimeEnvValue{
		"string with plugin": {
			Key:                    "REGION",
			Value:                  "us",
			ValueType:              appdeployv1.EnvVarValueType_ENV_VAR_VALUE_TYPE_STRING,
			PluginUniqueIdentifier: "langgenius/openai:0.3.8@test",
		},
	}
	for name, value := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assigned := testAssignedRevisionRef()
			dsl := []byte("dsl")
			header := testBundleHeader(assigned)
			header.DslHash = dslHash(dsl)
			header.Env = []*appdeployv1.RuntimeEnvValue{value}

			_, err := revisionBundleFromHeader(header, assigned, dsl, nil)

			require.ErrorIs(t, err, ErrInvalidAppDeployData)
		})
	}
}

func TestRevisionBundleCombinesDSLAbovePreviousLimit(t *testing.T) {
	assigned := testAssignedRevisionRef()
	dsl := make([]byte, (10<<20)+1)
	header := testBundleHeader(assigned)
	header.DslHash = dslHash(dsl)
	chunks := []*appdeployv1.BundleChunk{{Value: &appdeployv1.BundleChunk_Header{Header: header}}}
	for offset := 0; offset < len(dsl); offset += 64 * 1024 {
		end := min(offset+64*1024, len(dsl))
		chunks = append(chunks, &appdeployv1.BundleChunk{Value: &appdeployv1.BundleChunk_Dsl{Dsl: dsl[offset:end]}})
	}

	bundle, err := revisionBundleFromStream(&testBundleStream{chunks: chunks}, assigned)
	require.NoError(t, err)
	require.Equal(t, dsl, bundle.DSL)
}

func TestRevisionBundleRejectsCorruptedOrMissingHash(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	header := testBundleHeader(assigned)
	header.DslHash = dslHash([]byte("expected"))
	_, err := revisionBundleFromStream(&testBundleStream{chunks: []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Header{Header: header}},
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: []byte("tampered")}},
	}}, assigned)
	require.ErrorIs(t, err, ErrBundleCorrupted)

	_, err = revisionBundleFromStream(&testBundleStream{chunks: []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Header{Header: testBundleHeader(assigned)}},
	}}, assigned)
	require.ErrorIs(t, err, ErrBundleCorrupted)
}

func TestNewAppDeployValidatesJoinTokenSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  AppDeployConfig
		want error
	}{
		{name: "missing endpoint", cfg: AppDeployConfig{JoinToken: "token"}, want: ErrInvalidAppDeployConfig},
		{name: "no join token source", cfg: AppDeployConfig{Endpoint: "http://localhost:8080"}, want: ErrInvalidAppDeployConfig},
		{name: "both join token sources", cfg: AppDeployConfig{Endpoint: "http://localhost:8080", JoinToken: "token", JoinTokenFile: "/token"}, want: ErrInvalidAppDeployConfig},
		{name: "inline join token", cfg: AppDeployConfig{Endpoint: "http://localhost:8080", JoinToken: "token"}},
		{name: "file join token", cfg: AppDeployConfig{Endpoint: "http://localhost:8080", JoinTokenFile: "/token"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			client, err := NewAppDeploy(test.cfg)
			if test.want != nil {
				require.ErrorIs(t, err, test.want)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, client)
			t.Cleanup(client.Close)
		})
	}
}

func TestIsTransient(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil"},
		{name: "unavailable", err: status.Error(codes.Unavailable, "unavailable"), want: true},
		{name: "grpc deadline", err: status.Error(codes.DeadlineExceeded, "timeout"), want: true},
		{name: "context deadline", err: context.DeadlineExceeded, want: true},
		{name: "unauthenticated", err: status.Error(codes.Unauthenticated, "expired")},
		{name: "invalid configuration", err: ErrInvalidAppDeployConfig},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, IsTransient(test.err))
		})
	}
}

func TestIsCredentialGone(t *testing.T) {
	t.Parallel()

	gone := kerrors.New(
		422,
		appdeployv1.ErrorReason_APPDEPLOY_CREDENTIAL_GONE.String(),
		"credential no longer exists",
	).GRPCStatus().Err()

	require.True(t, IsCredentialGone(gone))
	require.False(t, IsCredentialGone(nil))
	require.False(t, IsCredentialGone(errors.New("credential no longer exists")))
}

func TestClosePreventsFurtherCalls(t *testing.T) {
	t.Parallel()

	client := testAppDeployClient(&testRunnerControlClient{exchange: validExchange})
	client.Close()
	client.Close()
	_, err := client.Reconcile(context.Background(), AppliedRunnerState{}, RunnerReceiptBatch{})
	require.ErrorIs(t, err, ErrClientClosed)
}

func testAppDeployClient(rpc appdeployv1.RunnerControlServiceClient) *AppDeployClient {
	return &AppDeployClient{
		joinToken: "join-token",
		timeout:   time.Second,
		rpc:       rpc,
	}
}

func testAssignedRevisionRef() AssignedRevisionRef {
	return AssignedRevisionRef{
		TenantID:      testTenantID,
		AppID:         testAppID,
		EnvironmentID: testEnvironmentID,
		DeploymentID:  testDeploymentID,
		RevisionID:    testRevisionID,
		Generation:    1,
	}
}

func testBundleHeader(assigned AssignedRevisionRef) *appdeployv1.BundleHeader {
	return &appdeployv1.BundleHeader{
		TenantId:             assigned.TenantID,
		WorkspaceName:        "Workspace",
		AppId:                assigned.AppID,
		AppName:              "App",
		EnvironmentId:        assigned.EnvironmentID,
		DeploymentId:         assigned.DeploymentID,
		RevisionId:           assigned.RevisionID,
		AssignmentGeneration: assigned.Generation,
		SourceVersionId:      testRevisionID,
		SourceVersion:        "test-version",
		Kind:                 string(appdeploy.KindWorkflow),
	}
}

func testApplyResponse(
	revision int64,
	deployments []*appdeployv1.DeploymentAssignment,
) *appdeployv1.ReconcileResponse {
	return &appdeployv1.ReconcileResponse{
		ServerTime:           timestamppb.Now(),
		RuntimePolicy:        testRuntimePolicyProto(),
		ReceiptsAcknowledged: true,
		Desired: &appdeployv1.ReconcileResponse_Apply{
			Apply: &appdeployv1.DesiredAssignments{
				AssignmentRevision: revision,
				Deployments:        deployments,
			},
		},
	}
}

func testRuntimePolicyProto() *appdeployv1.RuntimePolicy {
	return &appdeployv1.RuntimePolicy{MaxExecutionTimeMs: (20 * time.Minute).Milliseconds()}
}

func dslHash(dsl []byte) string {
	sum := sha256.Sum256(dsl)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validExchange(context.Context, *appdeployv1.ExchangeTokenRequest) (*appdeployv1.ExchangeTokenResponse, error) {
	return &appdeployv1.ExchangeTokenResponse{
		AccessToken: "token",
		ExpiresAt:   timestamppb.New(time.Now().Add(time.Hour)),
	}, nil
}

type testRunnerControlClient struct {
	exchange               func(context.Context, *appdeployv1.ExchangeTokenRequest) (*appdeployv1.ExchangeTokenResponse, error)
	reconcile              func(context.Context, *appdeployv1.ReconcileRequest) (*appdeployv1.ReconcileResponse, error)
	resolveRevisionSecrets func(context.Context, *appdeployv1.ResolveRevisionSecretsRequest) (*appdeployv1.ResolveRevisionSecretsResponse, error)
	beginRun               func(context.Context, *appdeployv1.BeginRunRequest) (*appdeployv1.BeginRunResponse, error)
	commitChatTurn         func(context.Context, *appdeployv1.CommitChatTurnRequest) (*appdeployv1.CommitChatTurnResponse, error)
}

type testBundleStream struct {
	chunks []*appdeployv1.BundleChunk
	next   int
}

func (s *testBundleStream) Recv() (*appdeployv1.BundleChunk, error) {
	if s.next == len(s.chunks) {
		return nil, io.EOF
	}
	chunk := s.chunks[s.next]
	s.next++
	return chunk, nil
}

func (c *testRunnerControlClient) ExchangeToken(
	ctx context.Context,
	request *appdeployv1.ExchangeTokenRequest,
	_ ...grpc.CallOption,
) (*appdeployv1.ExchangeTokenResponse, error) {
	if c.exchange == nil {
		return nil, errors.New("unexpected ExchangeToken")
	}
	return c.exchange(ctx, request)
}

func (c *testRunnerControlClient) Reconcile(
	ctx context.Context,
	request *appdeployv1.ReconcileRequest,
	_ ...grpc.CallOption,
) (*appdeployv1.ReconcileResponse, error) {
	if c.reconcile == nil {
		return nil, errors.New("unexpected Reconcile")
	}
	return c.reconcile(ctx, request)
}

func (c *testRunnerControlClient) FetchRevisionBundle(
	context.Context,
	*appdeployv1.FetchRevisionBundleRequest,
	...grpc.CallOption,
) (grpc.ServerStreamingClient[appdeployv1.BundleChunk], error) {
	return nil, errors.New("unexpected FetchRevisionBundle")
}

func (c *testRunnerControlClient) ResolveRevisionSecrets(
	ctx context.Context,
	request *appdeployv1.ResolveRevisionSecretsRequest,
	_ ...grpc.CallOption,
) (*appdeployv1.ResolveRevisionSecretsResponse, error) {
	if c.resolveRevisionSecrets == nil {
		return nil, errors.New("unexpected ResolveRevisionSecrets")
	}
	return c.resolveRevisionSecrets(ctx, request)
}

func (c *testRunnerControlClient) BeginRun(
	ctx context.Context,
	request *appdeployv1.BeginRunRequest,
	_ ...grpc.CallOption,
) (*appdeployv1.BeginRunResponse, error) {
	if c.beginRun == nil {
		return nil, errors.New("unexpected BeginRun")
	}
	return c.beginRun(ctx, request)
}

func (c *testRunnerControlClient) CommitChatTurn(
	ctx context.Context,
	request *appdeployv1.CommitChatTurnRequest,
	_ ...grpc.CallOption,
) (*appdeployv1.CommitChatTurnResponse, error) {
	if c.commitChatTurn == nil {
		return nil, errors.New("unexpected CommitChatTurn")
	}
	return c.commitChatTurn(ctx, request)
}

func TestRevisionBundleCarriesTheFilePolicy(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	dsl := []byte("app_id: app-1\n")
	header := testBundleHeader(assigned)
	header.DslHash = dslHash(dsl)
	header.FilePolicy = &appdeployv1.FilePolicy{
		Enabled:                  true,
		NumberLimits:             5,
		ImageNumberLimits:        5,
		AllowedFileTypes:         []string{"image"},
		AllowedFileUploadMethods: []string{"local_file"},
		FileVariables: []*appdeployv1.FileVariablePolicy{{
			Name:                  "attachments",
			List:                  true,
			MaxLength:             2,
			AllowedFileExtensions: []string{".zip"},
		}},
		PlainVariables: []string{"topic"},
	}

	bundle, err := revisionBundleFromStream(&testBundleStream{chunks: []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Header{Header: header}},
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: dsl}},
	}}, assigned)

	require.NoError(t, err)
	require.Equal(t, &appdeploy.FilePolicy{
		Enabled:           true,
		NumberLimits:      5,
		ImageNumberLimits: 5,
		AllowedTypes:      []string{"image"},
		AllowedMethods:    []string{"local_file"},
		FileVariables: []appdeploy.FileVariablePolicy{{
			Name:              "attachments",
			List:              true,
			MaxLength:         2,
			AllowedExtensions: []string{".zip"},
		}},
		PlainVariables: []string{"topic"},
	}, bundle.FilePolicy)
}

func TestRevisionBundleLeavesAnUnsetFilePolicyUnset(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	dsl := []byte("app_id: app-1\n")
	header := testBundleHeader(assigned)
	header.DslHash = dslHash(dsl)

	bundle, err := revisionBundleFromStream(&testBundleStream{chunks: []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Header{Header: header}},
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: dsl}},
	}}, assigned)

	require.NoError(t, err)
	require.Nil(t, bundle.FilePolicy)
}

func TestReconcileCarriesServingObservations(t *testing.T) {
	t.Parallel()

	rpc := &testRunnerControlClient{
		exchange: validExchange,
		reconcile: func(_ context.Context, request *appdeployv1.ReconcileRequest) (*appdeployv1.ReconcileResponse, error) {
			states := request.GetObserved()
			require.Len(t, states, 2)
			require.Equal(t, testDeploymentID, states[0].GetDeploymentId())
			require.Equal(t, testRevisionID, states[0].GetRevisionId())
			require.Equal(t, appdeployv1.AssignmentResidency_ASSIGNMENT_RESIDENCY_RESIDENT, states[0].GetState())
			require.Empty(t, states[0].GetFailureStage())
			require.Equal(t, testRetiredRevisionID, states[1].GetRevisionId())
			require.Equal(t, appdeployv1.AssignmentResidency_ASSIGNMENT_RESIDENCY_FAILED, states[1].GetState())
			require.Equal(t, "graphon_load", states[1].GetFailureStage())
			require.Equal(t, "graphon refused the dsl", states[1].GetMessage())
			return testApplyResponse(1, nil), nil
		},
	}

	_, err := testAppDeployClient(rpc).Reconcile(t.Context(), AppliedRunnerState{
		Observed: []ServingObservation{
			{
				DeploymentID: testDeploymentID,
				RevisionID:   testRevisionID,
				Residency:    AssignmentResidencyResident,
			},
			{
				DeploymentID: testDeploymentID,
				RevisionID:   testRetiredRevisionID,
				Residency:    AssignmentResidencyFailed,
				FailureStage: "graphon_load",
				Message:      "graphon refused the dsl",
			},
		},
	}, RunnerReceiptBatch{})
	require.NoError(t, err)
}

func TestReconcileRejectsInvalidServingObservationsBeforeAuthentication(t *testing.T) {
	t.Parallel()

	client := testAppDeployClient(&testRunnerControlClient{})
	for name, observations := range map[string][]ServingObservation{
		"invalid deployment id": {
			{DeploymentID: "not-a-uuid", RevisionID: testRevisionID, Residency: AssignmentResidencyResident},
		},
		"unknown residency": {
			{DeploymentID: testDeploymentID, RevisionID: testRevisionID, Residency: "HELD"},
		},
		"duplicate entry": {
			{DeploymentID: testDeploymentID, RevisionID: testRevisionID, Residency: AssignmentResidencyResident},
			{DeploymentID: testDeploymentID, RevisionID: testRevisionID, Residency: AssignmentResidencyLoading},
		},
	} {
		_, err := client.Reconcile(t.Context(), AppliedRunnerState{Observed: observations}, RunnerReceiptBatch{})
		require.ErrorIs(t, err, ErrInvalidAppDeployInput, name)
	}
}

func testWorkflowTemplateChunks(
	assigned AssignedRevisionRef,
	dsl []byte,
	templateDSL []byte,
) ([]*appdeployv1.BundleChunk, string) {
	header := testBundleHeader(assigned)
	header.DslHash = dslHash(dsl)
	templateID := appdeploy.NewWorkflowTemplateID("app-1", "workflow-1", dslHash(templateDSL))
	header.WorkflowTemplates = []*appdeployv1.WorkflowTemplateRef{{
		Id:               templateID,
		SourceAppId:      "app-1",
		SourceAppName:    "Child App",
		SourceWorkflowId: "workflow-1",
		SourceVersion:    "v1",
		DslHash:          dslHash(templateDSL),
	}}
	header.WorkflowToolBindings = []*appdeployv1.WorkflowToolBinding{{
		ToolNodeId:       "tool-1",
		CalleeTemplateId: templateID,
	}}
	return []*appdeployv1.BundleChunk{
		{Value: &appdeployv1.BundleChunk_Header{Header: header}},
		{Value: &appdeployv1.BundleChunk_Dsl{Dsl: dsl}},
		{Value: &appdeployv1.BundleChunk_WorkflowTemplate{WorkflowTemplate: &appdeployv1.WorkflowTemplateChunk{
			TemplateId: templateID, Dsl: templateDSL[:2],
		}}},
		{Value: &appdeployv1.BundleChunk_WorkflowTemplate{WorkflowTemplate: &appdeployv1.WorkflowTemplateChunk{
			TemplateId: templateID, Dsl: templateDSL[2:],
		}}},
	}, templateID
}

func TestRevisionBundleCombinesWorkflowTemplateChunks(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	templateDSL := []byte("app:\n  name: order\n")
	chunks, templateID := testWorkflowTemplateChunks(assigned, []byte("root"), templateDSL)

	bundle, err := revisionBundleFromStream(&testBundleStream{chunks: chunks}, assigned)

	require.NoError(t, err)
	require.Equal(t, []appdeploy.WorkflowTemplate{{
		ID:               templateID,
		SourceAppID:      "app-1",
		SourceAppName:    "Child App",
		SourceWorkflowID: "workflow-1",
		SourceVersion:    "v1",
		DSL:              templateDSL,
		DSLHash:          dslHash(templateDSL),
	}}, bundle.WorkflowTemplates)
	require.Equal(t, []appdeploy.WorkflowToolBinding{
		{ToolNodeID: "tool-1", CalleeTemplateID: templateID},
	}, bundle.WorkflowToolBindings)
}

func TestRevisionBundleRejectsATamperedWorkflowTemplate(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	chunks, _ := testWorkflowTemplateChunks(assigned, []byte("root"), []byte("app:\n  name: order\n"))
	chunks[3].GetWorkflowTemplate().Dsl = []byte("tampered")

	_, err := revisionBundleFromStream(&testBundleStream{chunks: chunks}, assigned)

	require.ErrorIs(t, err, ErrBundleCorrupted)
}

func TestRevisionBundleRejectsAWorkflowTemplateTheHeaderNeverDeclared(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	chunks, _ := testWorkflowTemplateChunks(assigned, []byte("root"), []byte("app:\n  name: order\n"))
	chunks[2].GetWorkflowTemplate().TemplateId = "smuggled"

	_, err := revisionBundleFromStream(&testBundleStream{chunks: chunks}, assigned)

	require.ErrorIs(t, err, ErrInvalidAppDeployData)
}

func TestRevisionBundleRejectsADeclaredWorkflowTemplateThatNeverArrived(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	chunks, _ := testWorkflowTemplateChunks(assigned, []byte("root"), []byte("app:\n  name: order\n"))

	_, err := revisionBundleFromStream(&testBundleStream{chunks: chunks[:2]}, assigned)

	require.ErrorIs(t, err, ErrBundleCorrupted)
}

func TestRevisionBundleRejectsAWorkflowTemplateWhoseIDIsNotItsOwn(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	chunks, _ := testWorkflowTemplateChunks(assigned, []byte("root"), []byte("app:\n  name: order\n"))
	chunks[0].GetHeader().WorkflowTemplates[0].SourceAppId = "app-2"

	_, err := revisionBundleFromStream(&testBundleStream{chunks: chunks}, assigned)

	require.ErrorIs(t, err, ErrInvalidAppDeployData)
}

func TestRevisionBundleRejectsABindingWhoseCallerWasNeverDeclared(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	chunks, _ := testWorkflowTemplateChunks(assigned, []byte("root"), []byte("app:\n  name: order\n"))
	chunks[0].GetHeader().WorkflowToolBindings[0].CallerTemplateId = "absent"

	_, err := revisionBundleFromStream(&testBundleStream{chunks: chunks}, assigned)

	require.ErrorIs(t, err, ErrInvalidAppDeployData)
}

func TestRevisionBundleAcceptsAWorkflowTemplateWithNoBytes(t *testing.T) {
	t.Parallel()

	assigned := testAssignedRevisionRef()
	chunks, templateID := testWorkflowTemplateChunks(assigned, []byte("root"), []byte("ab"))
	chunks[0].GetHeader().WorkflowTemplates[0].DslHash = dslHash(nil)
	chunks[0].GetHeader().WorkflowTemplates[0].Id = appdeploy.NewWorkflowTemplateID("app-1", "workflow-1", dslHash(nil))
	chunks[0].GetHeader().WorkflowToolBindings[0].CalleeTemplateId = chunks[0].GetHeader().WorkflowTemplates[0].GetId()
	require.NotEqual(t, templateID, chunks[0].GetHeader().WorkflowTemplates[0].GetId())

	bundle, err := revisionBundleFromStream(&testBundleStream{chunks: chunks[:2]}, assigned)

	require.NoError(t, err)
	require.Len(t, bundle.WorkflowTemplates, 1)
	require.Empty(t, bundle.WorkflowTemplates[0].DSL)
}

package service

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
)

func TestRuntimePolicyProtoMappingRoundTrips(t *testing.T) {
	t.Parallel()

	want := appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute, WorkflowMaxExecutionSteps: 12}

	require.Equal(t, want, runtimePolicyFromProto(runtimePolicyToProto(want)))
}

func TestReconcileReplyToProtoPreservesReceiptsAcknowledged(t *testing.T) {
	t.Parallel()

	response := reconcileReplyToProto(biz.ReconcileReply{
		ServerTime:           time.Unix(1, 0).UTC(),
		RuntimePolicy:        appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute},
		ReceiptsAcknowledged: true,
		Desired:              biz.NewDesiredAssignments(biz.DesiredAssignments{AssignmentRevision: 1}),
	})

	require.True(t, response.GetReceiptsAcknowledged())
	require.Equal(t, int64(1), response.GetApply().GetAssignmentRevision())
}

func TestReconcileReplyToProtoMapsDrain(t *testing.T) {
	t.Parallel()

	response := reconcileReplyToProto(biz.ReconcileReply{
		ServerTime:    time.Unix(1, 0).UTC(),
		RuntimePolicy: appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: 20 * time.Minute},
		Desired:       biz.NewDesiredDrain(),
	})

	require.NotNil(t, response.GetDrain())
	require.Nil(t, response.GetApply())
}

func TestRunnerScopeReadsAuthenticatedScope(t *testing.T) {
	t.Parallel()

	want := biz.RunnerScope{
		TenantID:      uuid.New(),
		EnvironmentID: uuid.New(),
		RunnerID:      uuid.New(),
		DeploymentID:  uuid.New(),
	}
	got, err := runnerScope(controltoken.ContextWithRunnerScope(t.Context(), &want))
	require.NoError(t, err)
	require.Equal(t, want, got)

	_, err = runnerScope(t.Context())
	require.ErrorIs(t, err, controltoken.ErrMissingBearerToken)
}

func TestAssignedRevisionRefFromProtoContainsOnlyGenerationFencedIdentity(t *testing.T) {
	t.Parallel()

	deploymentID := uuid.New()
	revisionID := uuid.New()
	ref, err := assignedRevisionRefFromProto(&v1.AssignedRevisionRef{
		DeploymentId:         deploymentID.String(),
		RevisionId:           revisionID.String(),
		AssignmentGeneration: 7,
	})
	require.NoError(t, err)
	require.Equal(t, deploymentID, ref.DeploymentID)
	require.Equal(t, revisionID, ref.RevisionID)
	require.Equal(t, int64(7), ref.AssignmentGeneration)
}

func TestBundleHeaderOmitsSecrets(t *testing.T) {
	t.Parallel()

	secretDefault := "secret-default-sentinel"
	artifact := appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL:  []byte("app_id: app-1\n"),
		EnvVars: []appdeploy.EnvVarDeclaration{{
			Key: "SECRET", ValueType: appdeploy.EnvVarValueTypeSecret,
		}},
		CredentialSlots: []appdeploy.CredentialSlot{{ProviderID: "provider-1", Category: appdeploy.PluginCategoryModel}},
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	bundle := &biz.RevisionBundle{
		TenantID:             uuid.New(),
		AppID:                uuid.New(),
		EnvironmentID:        uuid.New(),
		DeploymentID:         uuid.New(),
		SourceVersionID:      uuid.MustParse("11111111-1111-4111-8111-111111111111"),
		SourceVersion:        "test-version",
		Kind:                 appdeploy.KindWorkflow,
		AssignmentGeneration: 7,
		Artifact:             artifact,
		SecretEnvNames:       []string{"SECRET"},
		Env: []biz.RuntimeEnvValue{{
			Key:                    "MODEL",
			Value:                  `{"provider":"langgenius/openai/openai","model":"gpt-5"}`,
			Type:                   appdeploy.EnvVarValueTypeLLM,
			PluginUniqueIdentifier: "langgenius/openai:0.3.8@test",
		}},
	}

	header := bundleHeaderToProto(bundle)
	require.Equal(t, "11111111-1111-4111-8111-111111111111", header.GetSourceVersionId())
	require.Equal(t, "test-version", header.GetSourceVersion())
	require.Equal(t, string(appdeploy.KindWorkflow), header.GetKind())
	require.Equal(t, artifact.DSLHash, header.GetDslHash())
	require.Equal(t, "langgenius/openai:0.3.8@test", header.GetEnv()[0].GetPluginUniqueIdentifier())
	raw, err := proto.Marshal(header)
	require.NoError(t, err)
	require.False(t, bytes.Contains(raw, []byte(secretDefault)))
	require.False(t, bytes.Contains(raw, artifact.DSL))
}

func TestSendBundleWritesHeaderThenBoundedDSLChunks(t *testing.T) {
	t.Parallel()

	dslBytes := bytes.Repeat([]byte("a"), bundleDSLChunkSize*2+17)
	artifact := appdeploy.Artifact{DSL: dslBytes}
	artifact.DSLHash = artifact.ComputeDSLHash()
	bundle := &biz.RevisionBundle{
		TenantID:             uuid.New(),
		AppID:                uuid.New(),
		EnvironmentID:        uuid.New(),
		DeploymentID:         uuid.New(),
		SourceVersion:        "test-version",
		AssignmentGeneration: 1,
		Artifact:             artifact,
	}
	recorder := &bundleChunkRecorder{}

	require.NoError(t, sendBundle(recorder, bundle))
	require.Len(t, recorder.chunks, 4)
	require.NotNil(t, recorder.chunks[0].GetHeader())
	var reconstructed []byte
	for _, chunk := range recorder.chunks[1:] {
		require.Nil(t, chunk.GetHeader())
		require.LessOrEqual(t, len(chunk.GetDsl()), bundleDSLChunkSize)
		reconstructed = append(reconstructed, chunk.GetDsl()...)
	}
	require.Equal(t, dslBytes, reconstructed)
}

func TestPreparationFailureKindFromProto(t *testing.T) {
	t.Parallel()

	tests := map[v1.PreparationFailureKind]appdeploy.PreparationFailureKind{
		v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_REVISION_INVALID:       appdeploy.PreparationFailureRevisionInvalid,
		v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_INPUT_INVALID:          appdeploy.PreparationFailureInputInvalid,
		v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_CREDENTIAL_UNAVAILABLE: appdeploy.PreparationFailureCredentialUnavailable,
		v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_RUNTIME_UNAVAILABLE:    appdeploy.PreparationFailureRuntimeUnavailable,
		v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_INTERNAL:               appdeploy.PreparationFailureInternal,
	}
	for reported, want := range tests {
		t.Run(reported.String(), func(t *testing.T) {
			t.Parallel()
			got, err := preparationFailureKindFromProto(reported)
			require.NoError(t, err)
			require.Equal(t, want, got)
		})
	}

	_, err := preparationFailureKindFromProto(v1.PreparationFailureKind_PREPARATION_FAILURE_KIND_UNSPECIFIED)
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

type bundleChunkRecorder struct {
	chunks []*v1.BundleChunk
}

func (r *bundleChunkRecorder) Send(chunk *v1.BundleChunk) error {
	r.chunks = append(r.chunks, chunk)
	return nil
}

func TestServingObservationFromProtoMapsEveryResidency(t *testing.T) {
	t.Parallel()

	deploymentID, revisionID := uuid.New(), uuid.New()
	for reported, want := range map[v1.AssignmentResidency]biz.RevisionResidency{
		v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_RESIDENT: biz.RevisionResidencyResident,
		v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_LOADING:  biz.RevisionResidencyLoading,
		v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_FAILED:   biz.RevisionResidencyFailed,
	} {
		observation, err := servingObservationFromProto(&v1.ServingObservation{
			DeploymentId: deploymentID.String(),
			RevisionId:   revisionID.String(),
			State:        reported,
			FailureStage: "graphon_load",
			Message:      "graphon refused the dsl",
		})
		require.NoError(t, err)
		require.Equal(t, biz.ServingObservation{
			DeploymentID: deploymentID,
			RevisionID:   revisionID,
			Residency:    want,
			FailureStage: "graphon_load",
			Message:      "graphon refused the dsl",
		}, observation)
	}

	_, err := servingObservationFromProto(&v1.ServingObservation{
		DeploymentId: deploymentID.String(),
		RevisionId:   revisionID.String(),
		State:        v1.AssignmentResidency_ASSIGNMENT_RESIDENCY_UNSPECIFIED,
	})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
	_, err = servingObservationFromProto(nil)
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestRunFileRefsFromProtoRejectsUnparseableIDs(t *testing.T) {
	t.Parallel()

	fileID := uuid.New()
	files, err := runFileRefsFromProto([]*v1.RunFileRef{{Id: fileID.String(), Kind: "upload"}})
	require.NoError(t, err)
	require.Equal(t, []biz.RunFileRef{{ID: fileID, Kind: biz.RunFileKindUpload}}, files)

	_, err = runFileRefsFromProto([]*v1.RunFileRef{{Id: "not-a-uuid", Kind: "upload"}})
	require.Equal(t, int32(400), kratoserrors.FromError(err).Code)

	_, err = runFileRefsFromProto([]*v1.RunFileRef{nil})
	require.Equal(t, int32(400), kratoserrors.FromError(err).Code)
}

func TestRunFileContextToProtoCarriesTheGrantAndLimits(t *testing.T) {
	t.Parallel()

	fileID := uuid.New()
	expiresAt := time.Unix(1754800000, 0).UTC()
	fileContext := runFileContextToProto(biz.RunFileContext{
		Grant:     "grant-token",
		ExpiresAt: expiresAt,
		Limits: biz.RunFileLimits{
			FileSizeLimit:           15,
			ImageFileSizeLimit:      10,
			AudioFileSizeLimit:      50,
			VideoFileSizeLimit:      100,
			WorkflowFileUploadLimit: 10,
			BatchCountLimit:         5,
		},
		ProduceLimits: biz.RunProduceLimits{MaxOutputFiles: 50},
		Files: []biz.RunFile{{
			ID:        fileID,
			Kind:      biz.RunFileKindTool,
			Name:      "chart.png",
			Extension: "png",
			MIMEType:  "image/png",
			Size:      2048,
		}},
	})

	require.Equal(t, "grant-token", fileContext.GetGrant())
	require.Equal(t, expiresAt.Unix(), fileContext.GetExpiresAt())
	require.Equal(t, int64(10), fileContext.GetLimits().GetWorkflowFileUploadLimit())
	require.Equal(t, int64(50), fileContext.GetProduceLimits().GetMaxOutputFiles())
	require.Equal(t, []*v1.RunFile{{
		Id:        fileID.String(),
		Kind:      "tool",
		Name:      "chart.png",
		Size:      2048,
		Extension: "png",
		MimeType:  "image/png",
	}}, fileContext.GetFiles())
}

func TestFileGrantUnavailableMapsToUnavailable(t *testing.T) {
	t.Parallel()

	mapped := kratoserrors.FromError(mapError(biz.ErrFileGrantUnavailable))

	require.Equal(t, int32(503), mapped.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_FILE_GRANT_UNAVAILABLE.String(), mapped.Reason)
	require.Equal(t, codes.Unavailable, status.Code(mapRunnerControlError(biz.ErrFileGrantUnavailable)))
}

func TestRevisionRetiredMapsToFailedPrecondition(t *testing.T) {
	t.Parallel()

	mapped := kratoserrors.FromError(mapError(biz.ErrRevisionRetired))

	require.Equal(t, int32(422), mapped.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_REVISION_RETIRED.String(), mapped.Reason)
	require.Equal(t, codes.FailedPrecondition, status.Code(mapRunnerControlError(biz.ErrRevisionRetired)))
}

func TestBeginChatTurnCmdFromProtoReadsTheWholeSegment(t *testing.T) {
	t.Parallel()

	conversationID := uuid.New()
	parentID := uuid.New()
	parent := parentID.String()
	inputs, err := structpb.NewStruct(map[string]any{"locale": "en", "retries": float64(2)})
	require.NoError(t, err)

	cmd, err := beginChatTurnCmdFromProto(&v1.BeginRunChat{
		ConversationId:  conversationID.String(),
		ParentMessageId: &parent,
		Query:           "how do I reset my password",
		Inputs:          inputs,
		TaskId:          "task-1",
	})

	require.NoError(t, err)
	require.Equal(t, &conversationID, cmd.ConversationID)
	require.Equal(t, &parentID, cmd.ParentMessageID)
	require.Equal(t, "how do I reset my password", cmd.Query)
	require.Equal(t, map[string]any{"locale": "en", "retries": float64(2)}, cmd.Inputs)
	require.Equal(t, "task-1", cmd.TaskID)
}

func TestBeginChatTurnCmdFromProtoLeavesAnAbsentSegmentAbsent(t *testing.T) {
	t.Parallel()

	cmd, err := beginChatTurnCmdFromProto(nil)

	require.NoError(t, err)
	require.Nil(t, cmd)
}

func TestBeginChatTurnCmdFromProtoTreatsAnEmptyConversationAsNew(t *testing.T) {
	t.Parallel()

	cmd, err := beginChatTurnCmdFromProto(&v1.BeginRunChat{Query: "hello"})

	require.NoError(t, err)
	require.Nil(t, cmd.ConversationID)
}

func TestChatTurnContextToProtoCarriesHistoryAndVariables(t *testing.T) {
	t.Parallel()

	conversationID, messageID, fileID := uuid.New(), uuid.New(), uuid.New()

	chat := chatTurnContextToProto(&biz.ChatTurnContext{
		ConversationID: conversationID,
		MessageID:      messageID,
		DialogueCount:  3,
		History: []biz.ChatHistoryTurn{{
			Query:  "look at this",
			Answer: "sure",
			Files: []biz.ChatMessageFile{{
				FileID:    fileID,
				Kind:      "upload",
				Name:      "contract.pdf",
				Size:      1024,
				MIMEType:  "application/pdf",
				Extension: "pdf",
				BelongsTo: biz.ChatMessageFileBelongsToUser,
			}},
		}},
		Variables: []biz.ConversationVariable{{Name: "topic", ValueType: "string", Data: `"billing"`}},
	})

	require.Equal(t, conversationID.String(), chat.GetConversationId())
	require.Equal(t, messageID.String(), chat.GetMessageId())
	require.Equal(t, int64(3), chat.GetDialogueCount())
	require.Equal(t, []*v1.ChatHistoryTurn{{
		Query:  "look at this",
		Answer: "sure",
		Files: []*v1.ChatMessageFile{{
			Id:        fileID.String(),
			Kind:      "upload",
			Name:      "contract.pdf",
			Size:      1024,
			Extension: "pdf",
			MimeType:  "application/pdf",
			BelongsTo: "user",
		}},
	}}, chat.GetHistory())
	require.Equal(t, []*v1.ChatVariable{{
		Name: "topic", ValueType: "string", Data: `"billing"`,
	}}, chat.GetConversationVariables())
}

func TestChatTurnContextToProtoLeavesAWorkflowRunWithoutAChatSegment(t *testing.T) {
	t.Parallel()

	require.Nil(t, chatTurnContextToProto(nil))
}

func TestChatFilesFromProtoRejectsAnUnparseableFileID(t *testing.T) {
	t.Parallel()

	_, err := chatFilesFromProto([]*v1.ChatMessageFile{{Id: "not-a-uuid", Kind: "upload"}})

	require.Equal(t, codes.InvalidArgument, status.Code(err))
}

func TestChatLedgerNotFoundMapsToNotFound(t *testing.T) {
	t.Parallel()

	tests := map[error]v1.ErrorReason{
		biz.ErrConversationNotFound: v1.ErrorReason_APPDEPLOY_CONVERSATION_NOT_FOUND,
		biz.ErrChatMessageNotFound:  v1.ErrorReason_APPDEPLOY_CHAT_MESSAGE_NOT_FOUND,
	}
	for err, reason := range tests {
		mapped := kratoserrors.FromError(mapError(err))

		require.Equal(t, int32(404), mapped.Code)
		require.Equal(t, reason.String(), mapped.Reason)
		require.Equal(t, codes.NotFound, status.Code(mapRunnerControlError(err)))
	}
}

func TestBundleHeaderCarriesTheFilePolicy(t *testing.T) {
	t.Parallel()

	artifact := appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("app_id: app-1\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()
	bundle := &biz.RevisionBundle{
		Kind:          appdeploy.KindWorkflow,
		SourceVersion: "test-version",
		Artifact:      artifact,
		FilePolicy: &appdeploy.FilePolicy{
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
		},
	}

	policy := bundleHeaderToProto(bundle).GetFilePolicy()

	require.True(t, policy.GetEnabled())
	require.Equal(t, int64(5), policy.GetNumberLimits())
	require.Equal(t, int64(5), policy.GetImageNumberLimits())
	require.Equal(t, []string{"image"}, policy.GetAllowedFileTypes())
	require.Equal(t, []string{"local_file"}, policy.GetAllowedFileUploadMethods())
	require.Equal(t, []string{"topic"}, policy.GetPlainVariables())
	require.Len(t, policy.GetFileVariables(), 1)
	require.Equal(t, "attachments", policy.GetFileVariables()[0].GetName())
	require.True(t, policy.GetFileVariables()[0].GetList())
	require.Equal(t, int64(2), policy.GetFileVariables()[0].GetMaxLength())
	require.Equal(t, []string{".zip"}, policy.GetFileVariables()[0].GetAllowedFileExtensions())
}

func TestBundleHeaderLeavesAnUnsetFilePolicyUnset(t *testing.T) {
	t.Parallel()

	artifact := appdeploy.Artifact{Kind: appdeploy.KindWorkflow, DSL: []byte("app_id: app-1\n")}
	artifact.DSLHash = artifact.ComputeDSLHash()

	header := bundleHeaderToProto(&biz.RevisionBundle{
		Kind:          appdeploy.KindWorkflow,
		SourceVersion: "test-version",
		Artifact:      artifact,
	})

	require.Nil(t, header.GetFilePolicy())
}

func TestFitBeginRunResponseDropsTheOldestTurnsItCannotCarry(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		turns     int
		turnBytes int
		want      []string
	}{
		"a history that already fits is left alone": {
			turns:     4,
			turnBytes: 1024,
			want:      []string{"q1", "q2", "q3", "q4"},
		},
		"only the newest turns a response can carry survive": {
			turns:     6,
			turnBytes: 1024 * 1024,
			want:      []string{"q4", "q5", "q6"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			response := beginRunResponseWithHistory(test.turns, test.turnBytes, 0)

			require.NoError(t, fitBeginRunResponse(response))
			require.Equal(t, test.want, historyQueriesOf(response))
			require.LessOrEqual(t, proto.Size(response), maxBeginRunResponseBytes)
		})
	}
}

func TestFitBeginRunResponseReportsAConversationTooLargeToCarry(t *testing.T) {
	t.Parallel()

	response := beginRunResponseWithHistory(2, 1024, 5*1024*1024)

	err := fitBeginRunResponse(response)

	require.ErrorIs(t, err, biz.ErrChatContextTooLarge)
	require.Equal(t, int32(412), kratoserrors.FromError(mapRunnerControlError(err)).Code)
}

func beginRunResponseWithHistory(turns, turnBytes, variableBytes int) *v1.BeginRunResponse {
	chat := &v1.ChatTurnContext{ConversationId: uuid.NewString(), MessageId: uuid.NewString()}
	for turn := 1; turn <= turns; turn++ {
		chat.History = append(chat.History, &v1.ChatHistoryTurn{
			Query:  "q" + strconv.Itoa(turn),
			Answer: strings.Repeat("a", turnBytes),
		})
	}
	if variableBytes > 0 {
		chat.ConversationVariables = []*v1.ChatVariable{{
			Name:      "notes",
			ValueType: "string",
			Data:      strings.Repeat("v", variableBytes),
		}}
	}
	return &v1.BeginRunResponse{FileContext: &v1.RunFileContext{}, Chat: chat}
}

func historyQueriesOf(response *v1.BeginRunResponse) []string {
	queries := make([]string, 0, len(response.GetChat().GetHistory()))
	for _, turn := range response.GetChat().GetHistory() {
		queries = append(queries, turn.GetQuery())
	}
	return queries
}

func TestSendBundleWritesEachWorkflowTemplateAfterTheRootDSL(t *testing.T) {
	t.Parallel()

	template := appdeploy.WorkflowTemplate{
		SourceAppID:      "app-1",
		SourceWorkflowID: "workflow-1",
		SourceVersion:    "v1",
		DSL:              bytes.Repeat([]byte("b"), bundleDSLChunkSize+3),
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	artifact := appdeploy.Artifact{
		Kind:                 appdeploy.KindWorkflow,
		DSL:                  []byte("app_id: app-1\n"),
		WorkflowTemplates:    []appdeploy.WorkflowTemplate{template},
		WorkflowToolBindings: []appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-1", CalleeTemplateID: template.ID}},
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	recorder := &bundleChunkRecorder{}

	require.NoError(t, sendBundle(recorder, &biz.RevisionBundle{
		Kind:          appdeploy.KindWorkflow,
		SourceVersion: "test-version",
		Artifact:      artifact,
	}))

	header := recorder.chunks[0].GetHeader()
	require.Len(t, header.GetWorkflowTemplates(), 1)
	require.Equal(t, template.ID, header.GetWorkflowTemplates()[0].GetId())
	require.Equal(t, template.DSLHash, header.GetWorkflowTemplates()[0].GetDslHash())
	require.Equal(t, "v1", header.GetWorkflowTemplates()[0].GetSourceVersion())
	require.Len(t, header.GetWorkflowToolBindings(), 1)
	require.Equal(t, "tool-1", header.GetWorkflowToolBindings()[0].GetToolNodeId())

	var root, reconstructed []byte
	for _, chunk := range recorder.chunks[1:] {
		if templateChunk := chunk.GetWorkflowTemplate(); templateChunk != nil {
			require.Equal(t, template.ID, templateChunk.GetTemplateId())
			require.LessOrEqual(t, len(templateChunk.GetDsl()), bundleDSLChunkSize)
			reconstructed = append(reconstructed, templateChunk.GetDsl()...)
			continue
		}
		require.Empty(t, reconstructed, "the root dsl must be finished before a template starts")
		root = append(root, chunk.GetDsl()...)
	}
	require.Equal(t, artifact.DSL, root)
	require.Equal(t, template.DSL, reconstructed)
}

package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
)

type serviceAPIChatFixture struct {
	service      *ServiceAPIService
	ctx          context.Context
	ref          biz.DeploymentRef
	user         string
	conversation *biz.Conversation
	message      *biz.ChatMessage
	repos        *serviceTestRepos
}

func TestServiceAPIService_ConversationLifecycleMatchesDifyContract(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)
	limit := int32(20)

	listed, err := fixture.service.ListServiceAPIConversations(fixture.ctx, &v1.ListServiceAPIConversationsRequest{
		User: fixture.user, Limit: &limit, SortBy: "-updated_at",
	})
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"limit":    float64(20),
		"has_more": false,
		"data": []any{map[string]any{
			"id":           fixture.conversation.ID.String(),
			"name":         "first question",
			"inputs":       map[string]any{"topic": "billing"},
			"status":       "normal",
			"introduction": "",
			"created_at":   float64(fixture.conversation.CreatedAt.Unix()),
			"updated_at":   float64(fixture.conversation.UpdatedAt.Unix()),
		}},
	}, listed.AsMap())

	name := "billing dispute"
	renamed, err := fixture.service.RenameServiceAPIConversation(fixture.ctx, &v1.RenameServiceAPIConversationRequest{
		ConversationId: fixture.conversation.ID.String(), User: fixture.user, Name: &name,
	})
	require.NoError(t, err)
	require.Equal(t, name, renamed.AsMap()["name"])

	messages, err := fixture.service.ListServiceAPIMessages(fixture.ctx, &v1.ListServiceAPIMessagesRequest{
		User: fixture.user, ConversationId: fixture.conversation.ID.String(), Limit: &limit,
	})
	require.NoError(t, err)
	require.Equal(t, float64(20), messages.AsMap()["limit"])
	require.Equal(t, false, messages.AsMap()["has_more"])
	data := messages.AsMap()["data"].([]any)
	require.Len(t, data, 1)
	require.Equal(t, map[string]any{
		"id":                  fixture.message.ID.String(),
		"conversation_id":     fixture.conversation.ID.String(),
		"parent_message_id":   nil,
		"inputs":              map[string]any{"locale": "en"},
		"query":               "where is my invoice?",
		"answer":              "Your invoice is attached.",
		"feedback":            nil,
		"retriever_resources": []any{},
		"created_at":          float64(fixture.message.CreatedAt.Unix()),
		"agent_thoughts":      []any{},
		"message_files": []any{map[string]any{
			"id":              fixture.message.Files[0].RelationID(fixture.message.ID, 0).String(),
			"filename":        "invoice.pdf",
			"type":            "document",
			"url":             fmt.Sprintf("/v2/files/%s/preview?user=customer-1", fixture.message.Files[0].FileID),
			"mime_type":       "application/pdf",
			"size":            float64(2048),
			"transfer_method": "local_file",
			"belongs_to":      biz.ChatMessageFileBelongsToAssistant,
			"upload_file_id":  fixture.message.Files[0].FileID.String(),
		}},
		"message_tokens":            float64(11),
		"answer_tokens":             float64(7),
		"total_tokens":              float64(18),
		"provider_response_latency": 0.25,
		"total_price":               "0.0018",
		"currency":                  "USD",
		"status":                    biz.ChatMessageStatusNormal,
		"error":                     nil,
		"extra_contents":            []any{},
	}, data[0])

	_, err = fixture.service.DeleteServiceAPIConversation(fixture.ctx, &v1.DeleteServiceAPIConversationRequest{
		ConversationId: fixture.conversation.ID.String(), User: fixture.user,
	})
	require.NoError(t, err)

	listed, err = fixture.service.ListServiceAPIConversations(fixture.ctx, &v1.ListServiceAPIConversationsRequest{
		User: fixture.user,
	})
	require.NoError(t, err)
	require.Empty(t, listed.AsMap()["data"])
}

func TestServiceAPIService_ListMessagesIncludesCreatedTurn(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)
	now := time.Now().UTC().Add(time.Second)
	message := &biz.ChatMessage{
		ID:             uuid.New(),
		ConversationID: fixture.conversation.ID,
		TenantID:       fixture.ref.TenantID,
		AppID:          fixture.ref.AppID,
		EnvironmentID:  fixture.ref.EnvironmentID,
		Query:          "still streaming",
		TaskID:         uuid.NewString(),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	repo := appdeploydata.NewChatMessageRepo(fixture.repos.enterprise)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.ChatMessageTxRepo) error {
		return tx.Create(ctx, message)
	}))

	response, err := fixture.service.ListServiceAPIMessages(fixture.ctx, &v1.ListServiceAPIMessagesRequest{
		User: fixture.user, ConversationId: fixture.conversation.ID.String(),
	})
	require.NoError(t, err)
	data := response.AsMap()["data"].([]any)
	require.Len(t, data, 2)
	require.Equal(t, message.ID.String(), data[1].(map[string]any)["id"])
	require.Equal(t, biz.ChatMessageStatusNormal, data[1].(map[string]any)["status"])
}

func TestServiceAPIChatMessageFilePayloadUsesExplicitToolKind(t *testing.T) {
	t.Parallel()

	file := biz.ChatMessageFile{
		FileID:   uuid.New(),
		Kind:     string(biz.RunFileKindTool),
		Name:     "result.csv",
		MIMEType: "text/csv",
	}

	messageID := uuid.New()
	payload := serviceAPIChatMessageFilePayload("customer-1", messageID, 0, file)

	require.Equal(t, file.RelationID(messageID, 0).String(), payload["id"])
	require.Equal(t,
		fmt.Sprintf("/v2/files/%s/preview?user=customer-1&kind=tool", file.FileID),
		payload["url"],
	)
	require.Equal(t, file.FileID.String(), payload["upload_file_id"])
}

func TestRefreshServiceAPIAnswerFileURLs(t *testing.T) {
	t.Parallel()

	uploadID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	toolID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	files := []biz.ChatMessageFile{
		{FileID: uploadID, Kind: string(biz.RunFileKindUpload)},
		{FileID: toolID, Kind: string(biz.RunFileKindTool)},
	}
	tests := map[string]struct {
		answer string
		want   string
	}{
		"upload": {
			answer: fmt.Sprintf("[invoice](https://files.example.com/files/appdeploy/%s/content?token=signed&as_attachment=true)", uploadID),
			want:   fmt.Sprintf("[invoice](/v2/files/%s/preview?user=customer+one&as_attachment=true)", uploadID),
		},
		"tool": {
			answer: fmt.Sprintf("![result](/files/appdeploy/%s/content?token=signed)", toolID),
			want:   fmt.Sprintf("![result](/v2/files/%s/preview?user=customer+one&kind=tool)", toolID),
		},
		"false attachment remains false": {
			answer: fmt.Sprintf("[invoice](/files/appdeploy/%s/content?token=signed&as_attachment=false)", uploadID),
			want:   fmt.Sprintf("[invoice](/v2/files/%s/preview?user=customer+one&as_attachment=false)", uploadID),
		},
		"unrelated url": {
			answer: "[source](https://example.com/report.pdf)",
			want:   "[source](https://example.com/report.pdf)",
		},
		"malformed uuid": {
			answer: "[file](/files/appdeploy/not-a-uuid/content?token=signed)",
			want:   "[file](/files/appdeploy/not-a-uuid/content?token=signed)",
		},
		"unrecorded file": {
			answer: "[file](/files/appdeploy/33333333-3333-4333-8333-333333333333/content?token=signed)",
			want:   "[file](/files/appdeploy/33333333-3333-4333-8333-333333333333/content?token=signed)",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, signAnswerFileURLs("customer one", test.answer, files))
		})
	}
}

func TestServiceAPIService_ListConversationsMapsMissingCursor(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)

	_, err := fixture.service.ListServiceAPIConversations(fixture.ctx, &v1.ListServiceAPIConversationsRequest{
		User:   fixture.user,
		LastId: uuid.NewString(),
	})

	require.Equal(t, http.StatusNotFound, int(kratoserrors.Code(err)))
	require.Equal(t, "not_found", kratoserrors.Reason(err))
	require.Equal(t, "Last Conversation Not Exists.", kratoserrors.FromError(err).Message)
}

func TestServiceAPIService_ConversationEndpointsHideAnotherUser(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)

	_, err := fixture.service.ListServiceAPIMessages(fixture.ctx, &v1.ListServiceAPIMessagesRequest{
		User: "customer-2", ConversationId: fixture.conversation.ID.String(),
	})
	require.Equal(t, http.StatusNotFound, int(kratoserrors.Code(err)))
	require.Equal(t, "not_found", kratoserrors.Reason(err))
	require.Equal(t, "Conversation Not Exists.", kratoserrors.FromError(err).Message)

	_, err = fixture.service.DeleteServiceAPIConversation(fixture.ctx, &v1.DeleteServiceAPIConversationRequest{
		ConversationId: fixture.conversation.ID.String(), User: "customer-2",
	})
	require.Equal(t, http.StatusNotFound, int(kratoserrors.Code(err)))
	require.Equal(t, "not_found", kratoserrors.Reason(err))
}

func TestServiceAPIService_RejectsInvalidBearerToken(t *testing.T) {
	fixture := newServiceAPIChatFixture(t)
	ctx := webAppPublicContext(t.Context(), "Bearer invalid", "")

	_, err := fixture.service.ListServiceAPIConversations(ctx, &v1.ListServiceAPIConversationsRequest{User: fixture.user})

	require.Equal(t, http.StatusUnauthorized, int(kratoserrors.Code(err)))
	require.Equal(t, "unauthorized", kratoserrors.Reason(err))
}

func TestServiceAPIService_ChatEndpointsRejectWorkflowToken(t *testing.T) {
	fixture := newServiceAPIChatFixtureOfKind(t, appdeploy.KindWorkflow)
	tests := map[string]func() error{
		"list conversations": func() error {
			_, err := fixture.service.ListServiceAPIConversations(fixture.ctx, &v1.ListServiceAPIConversationsRequest{User: fixture.user})
			return err
		},
		"delete conversation": func() error {
			_, err := fixture.service.DeleteServiceAPIConversation(fixture.ctx, &v1.DeleteServiceAPIConversationRequest{User: fixture.user})
			return err
		},
		"rename conversation": func() error {
			_, err := fixture.service.RenameServiceAPIConversation(fixture.ctx, &v1.RenameServiceAPIConversationRequest{User: fixture.user})
			return err
		},
		"list messages": func() error {
			_, err := fixture.service.ListServiceAPIMessages(fixture.ctx, &v1.ListServiceAPIMessagesRequest{User: fixture.user})
			return err
		},
		"list variables": func() error {
			_, err := fixture.service.ListServiceAPIConversationVariables(fixture.ctx, &v1.ListServiceAPIConversationVariablesRequest{User: fixture.user})
			return err
		},
		"update variable": func() error {
			_, err := fixture.service.UpdateServiceAPIConversationVariable(fixture.ctx, &v1.UpdateServiceAPIConversationVariableRequest{User: fixture.user})
			return err
		},
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
			require.Equal(t, "not_chat_app", kratoserrors.Reason(err))
			require.Equal(t, "Please check if your app mode matches the right API route.", kratoserrors.FromError(err).Message)
		})
	}
}

func TestServiceAPIBearerToken(t *testing.T) {
	tests := map[string]struct {
		authorization string
		want          string
	}{
		"bearer":           {authorization: "Bearer app-token", want: "app-token"},
		"case insensitive": {authorization: "bearer app-token", want: "app-token"},
		"missing":          {},
		"wrong scheme":     {authorization: "Basic app-token"},
		"multiple tokens":  {authorization: "Bearer first second"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, serviceAPIBearerToken(tt.authorization))
		})
	}
}

func newServiceAPIChatFixture(t *testing.T) *serviceAPIChatFixture {
	return newServiceAPIChatFixtureOfKind(t, appdeploy.KindChatflow)
}

func newServiceAPIChatFixtureOfKind(t *testing.T, kind appdeploy.Kind) *serviceAPIChatFixture {
	t.Helper()
	repos := newServiceTestRepos(t)
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	seedServingDeployment(t, repos, ref.TenantID, ref.AppID, ref.EnvironmentID, kind)
	apiSettings := appdeploydata.NewEnvironmentAPISettingRepo(repos.enterprise)
	setEnvironmentAPISettingInTx(t, apiSettings, ref, true)
	cache := newConsoleAccessRouteCache()
	apiKeys := biz.NewAPIKeyUsecase(repos.apiKeys, repos.environments, cache, slog.New(slog.DiscardHandler))
	key, err := apiKeys.Create(t.Context(), biz.CreateAPIKeyCmd{Ref: ref, Name: "test", CreatedBy: uuid.New()})
	require.NoError(t, err)
	routes := biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		APIKeys:     apiKeys,
		APISettings: apiSettings,
		Deployments: repos.deployments,
		Revisions:   repos.revisions,
		Routes:      biz.NewDeploymentRouteProjector(repos.environments, repos.deployments, repos.revisions, nil),
		RouteCache:  cache,
		Logger:      slog.New(slog.DiscardHandler),
	})
	conversations := appdeploydata.NewConversationRepo(repos.enterprise)
	variables := appdeploydata.NewConversationVariableRepo(repos.enterprise)
	chats := biz.NewChatQueryUsecase(
		conversations,
		appdeploydata.NewConversationPinRepo(repos.enterprise),
		appdeploydata.NewChatMessageRepo(repos.enterprise),
		nil,
	)
	service := NewServiceAPIService(
		routes,
		chats,
		biz.NewConversationVariableUsecase(conversations, variables),
		nil,
		webAppPublicCredentialReader{},
	)
	fixture := &serviceAPIChatFixture{
		service: service,
		ctx:     webAppPublicContext(t.Context(), "Bearer "+key.Token, ""),
		ref:     ref,
		user:    "customer-1",
		repos:   repos,
	}
	fixture.conversation = fixture.seedConversation(t)
	fixture.message = fixture.seedMessage(t)
	return fixture
}

func (f *serviceAPIChatFixture) seedConversation(t *testing.T) *biz.Conversation {
	t.Helper()
	deployment, err := f.repos.deployments.GetByRef(t.Context(), f.ref)
	require.NoError(t, err)
	now := time.Now().UTC()
	conversation := &biz.Conversation{
		ID:              uuid.New(),
		TenantID:        f.ref.TenantID,
		AppID:           f.ref.AppID,
		EnvironmentID:   f.ref.EnvironmentID,
		DeploymentID:    deployment.ID,
		Name:            "first question",
		Inputs:          map[string]any{"topic": "billing"},
		FromEndUserID:   f.user,
		FromSubjectType: string(biz.RunPrincipalServiceAPIUser),
		FromChannel:     biz.ChatChannelServiceAPI,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	repo := appdeploydata.NewConversationRepo(f.repos.enterprise)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.ConversationTxRepo) error {
		return tx.Create(ctx, conversation)
	}))
	return conversation
}

func (f *serviceAPIChatFixture) seedMessage(t *testing.T) *biz.ChatMessage {
	t.Helper()
	now := time.Now().UTC()
	message := &biz.ChatMessage{
		ID:             uuid.New(),
		ConversationID: f.conversation.ID,
		TenantID:       f.ref.TenantID,
		AppID:          f.ref.AppID,
		EnvironmentID:  f.ref.EnvironmentID,
		Query:          "where is my invoice?",
		Inputs:         map[string]any{"locale": "en"},
		TaskID:         uuid.NewString(),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	repo := appdeploydata.NewChatMessageRepo(f.repos.enterprise)
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.ChatMessageTxRepo) error {
		return tx.Create(ctx, message)
	}))
	message.Status = biz.ChatMessageStatusNormal
	message.Answer = "Your invoice is attached."
	message.Usage = map[string]any{
		"prompt_tokens": float64(11), "completion_tokens": float64(7),
		"provider_response_latency": 0.25, "total_price": "0.0018", "currency": "USD",
	}
	message.Files = []biz.ChatMessageFile{{
		FileID: uuid.New(), Kind: string(biz.RunFileKindUpload), Name: "invoice.pdf", Size: 2048,
		MIMEType: "application/pdf", Extension: ".pdf", BelongsTo: biz.ChatMessageFileBelongsToAssistant,
	}}
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(ctx context.Context, tx biz.ChatMessageTxRepo) error {
		return tx.Commit(ctx, biz.ChatMessageCommitCmd{
			ID: message.ID, Status: message.Status, Answer: message.Answer, TotalTokens: 18,
			Usage: message.Usage, Files: message.Files, UpdatedAt: now,
		})
	}))
	return message
}

func TestChatMessagePayloadPreservesParentIdentity(t *testing.T) {
	parent := uuid.New()
	for _, id := range []*uuid.UUID{nil, &uuid.Nil, &parent} {
		message := &biz.ChatMessage{ID: uuid.New(), ConversationID: uuid.New(), ParentMessageID: id}
		for name, payload := range map[string]map[string]any{
			"webapp":      webAppChatMessagePayload("app-code", message),
			"service api": serviceAPIChatMessagePayload("user", message),
		} {
			t.Run(name, func(t *testing.T) {
				wire, err := structpb.NewStruct(payload)
				require.NoError(t, err)
				if id == nil {
					require.Nil(t, wire.AsMap()["parent_message_id"])
				} else {
					require.Equal(t, id.String(), wire.AsMap()["parent_message_id"])
				}
			})
		}
	}
}

package service

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entpin "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/pinnedconversation"
)

type webAppChatFixture struct {
	service      *WebAppPublicService
	setting      *biz.EnvironmentWebAppSetting
	ctx          context.Context
	subjectID    string
	conversation *biz.Conversation
	messages     []*biz.ChatMessage
	enterprise   basedata.EnterpriseClient
	fileURLs     *webAppPublicFileGrantRepo
}

func TestWebAppPublicService_ListWebAppConversationsReturnsDifyEnvelope(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)

	response, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
		Limit:   20,
	})

	require.NoError(t, err)
	payload := response.AsMap()
	require.Equal(t, float64(20), payload["limit"])
	require.Equal(t, false, payload["has_more"])
	data := payload["data"].([]any)
	require.Len(t, data, 1)
	require.Equal(t, map[string]any{
		"id":           fixture.conversation.ID.String(),
		"name":         fixture.conversation.Name,
		"inputs":       map[string]any{"topic": "billing"},
		"status":       "normal",
		"introduction": "",
		"created_at":   float64(fixture.conversation.CreatedAt.Unix()),
		"updated_at":   float64(fixture.conversation.UpdatedAt.Unix()),
	}, data[0])
}

func TestWebAppPublicService_ListWebAppConversationsPagesWithLastID(t *testing.T) {
	fixture := newWebAppChatFixture(t, 0)
	older := fixture.conversation
	newer := fixture.seedConversation(t, fixture.subjectID, older.UpdatedAt.Add(time.Minute))

	first, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
		Limit:   1,
	})
	require.NoError(t, err)
	require.Equal(t, true, first.AsMap()["has_more"])
	require.Equal(t, newer.ID.String(), first.AsMap()["data"].([]any)[0].(map[string]any)["id"])

	second, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
		Limit:   1,
		LastId:  newer.ID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, false, second.AsMap()["has_more"])
	require.Equal(t, older.ID.String(), second.AsMap()["data"].([]any)[0].(map[string]any)["id"])
}

func TestWebAppPublicService_ListWebAppConversationsHidesOtherSubjects(t *testing.T) {
	fixture := newWebAppChatFixture(t, 0)
	fixture.seedConversation(t, uuid.NewString(), time.Now().UTC())

	response, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
	})

	require.NoError(t, err)
	require.Equal(t, float64(20), response.AsMap()["limit"], "an omitted limit reports the served default")
	data := response.AsMap()["data"].([]any)
	require.Len(t, data, 1)
	require.Equal(t, fixture.conversation.ID.String(), data[0].(map[string]any)["id"])
}

func TestWebAppPublicService_PinConversationMovesItBetweenRecentAndPinned(t *testing.T) {
	fixture := newWebAppChatFixture(t, 0)

	response, err := fixture.service.PinWebAppConversation(fixture.ctx, &v1.UpdateWebAppConversationPinRequest{
		AppCode: fixture.setting.AppCode, ConversationId: fixture.conversation.ID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, map[string]any{"result": "success"}, response.AsMap())

	pinned, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode, Pinned: true,
	})
	require.NoError(t, err)
	require.Equal(t, fixture.conversation.ID.String(), pinned.AsMap()["data"].([]any)[0].(map[string]any)["id"])
	recent, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
	})
	require.NoError(t, err)
	require.Empty(t, recent.AsMap()["data"])

	response, err = fixture.service.UnpinWebAppConversation(fixture.ctx, &v1.UpdateWebAppConversationPinRequest{
		AppCode: fixture.setting.AppCode, ConversationId: fixture.conversation.ID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, map[string]any{"result": "success"}, response.AsMap())
	recent, err = fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
	})
	require.NoError(t, err)
	require.Len(t, recent.AsMap()["data"], 1)
}

func TestWebAppPublicService_DeleteWebAppConversationHidesItFromTheList(t *testing.T) {
	fixture := newWebAppChatFixture(t, 0)
	_, err := fixture.service.PinWebAppConversation(fixture.ctx, &v1.UpdateWebAppConversationPinRequest{
		AppCode: fixture.setting.AppCode, ConversationId: fixture.conversation.ID.String(),
	})
	require.NoError(t, err)

	response, err := fixture.service.DeleteWebAppConversation(fixture.ctx, &v1.DeleteWebAppConversationRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
	})

	require.NoError(t, err)
	require.Equal(t, map[string]any{"result": "success"}, response.AsMap())
	listed, err := fixture.service.ListWebAppConversations(fixture.ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
	})
	require.NoError(t, err)
	require.Empty(t, listed.AsMap()["data"])
	count, err := (*enterprise_ent.Client)(fixture.enterprise).PinnedConversation.Query().
		Where(entpin.ConversationID(fixture.conversation.ID)).
		Count(t.Context())
	require.NoError(t, err)
	require.Zero(t, count)
}

func TestWebAppPublicService_ConversationEndpointsRejectForeignConversation(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	foreign := fixture.seedConversation(t, uuid.NewString(), time.Now().UTC())

	tests := map[string]func(string) error{
		"delete": func(id string) error {
			_, err := fixture.service.DeleteWebAppConversation(fixture.ctx, &v1.DeleteWebAppConversationRequest{
				AppCode: fixture.setting.AppCode, ConversationId: id,
			})
			return err
		},
		"rename": func(id string) error {
			_, err := fixture.service.RenameWebAppConversation(fixture.ctx, &v1.RenameWebAppConversationRequest{
				AppCode: fixture.setting.AppCode, ConversationId: id, Name: "mine now",
			})
			return err
		},
		"pin": func(id string) error {
			_, err := fixture.service.PinWebAppConversation(fixture.ctx, &v1.UpdateWebAppConversationPinRequest{
				AppCode: fixture.setting.AppCode, ConversationId: id,
			})
			return err
		},
		"unpin": func(id string) error {
			_, err := fixture.service.UnpinWebAppConversation(fixture.ctx, &v1.UpdateWebAppConversationPinRequest{
				AppCode: fixture.setting.AppCode, ConversationId: id,
			})
			return err
		},
		"messages": func(id string) error {
			_, err := fixture.service.ListWebAppMessages(fixture.ctx, &v1.ListWebAppMessagesRequest{
				AppCode: fixture.setting.AppCode, ConversationId: id,
			})
			return err
		},
	}

	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			err := call(foreign.ID.String())

			require.Error(t, err)
			mapped := kratoserrors.FromError(err)
			require.Equal(t, int32(404), mapped.Code)
			require.Equal(t, v1.ErrorReason_APPDEPLOY_CONVERSATION_NOT_FOUND.String(), mapped.Reason)
		})
	}
}

func TestWebAppPublicService_RenameWebAppConversation(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)

	response, err := fixture.service.RenameWebAppConversation(fixture.ctx, &v1.RenameWebAppConversationRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
		Name:           "billing dispute",
	})

	require.NoError(t, err)
	require.Equal(t, "billing dispute", response.AsMap()["name"])
}

func TestWebAppPublicService_RenameWebAppConversationAutoGenerateUsesFirstQuery(t *testing.T) {
	fixture := newWebAppChatFixture(t, 2)

	response, err := fixture.service.RenameWebAppConversation(fixture.ctx, &v1.RenameWebAppConversationRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
		Name:           "ignored",
		AutoGenerate:   true,
	})

	require.NoError(t, err)
	require.Equal(t, fixture.messages[0].Query, response.AsMap()["name"])
}

func TestWebAppPublicService_RenameWebAppConversationRejectsBlankName(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)

	_, err := fixture.service.RenameWebAppConversation(fixture.ctx, &v1.RenameWebAppConversationRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
	})

	require.Error(t, err)
	require.Equal(t, int32(400), kratoserrors.FromError(err).Code)
}

func TestWebAppPublicService_ListWebAppMessagesReturnsDifyEnvelope(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	message := fixture.messages[0]

	response, err := fixture.service.ListWebAppMessages(fixture.ctx, &v1.ListWebAppMessagesRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
		Limit:          20,
	})

	require.NoError(t, err)
	payload := response.AsMap()
	require.Equal(t, float64(20), payload["limit"])
	require.Equal(t, false, payload["has_more"])
	data := payload["data"].([]any)
	require.Len(t, data, 1)
	require.Equal(t, map[string]any{
		"id":                message.ID.String(),
		"conversation_id":   fixture.conversation.ID.String(),
		"parent_message_id": nil,
		"inputs":            map[string]any{"locale": "en"},
		"query":             message.Query,
		"answer":            "answer 0",
		"message_files": []any{map[string]any{
			"id":       message.Files[0].RelationID(message.ID, 0).String(),
			"filename": "receipt.png",
			"type":     "image",
			"url": fmt.Sprintf(
				"/api/environment/%s/messages/%s/files/%s",
				fixture.setting.AppCode,
				message.ID,
				message.Files[0].FileID,
			),
			"mime_type":       "image/png",
			"size":            float64(2048),
			"transfer_method": "local_file",
			"belongs_to":      biz.ChatMessageFileBelongsToUser,
		}},
		"feedback":            nil,
		"retriever_resources": []any{},
		"agent_thoughts":      []any{},
		"metadata":            map[string]any{},
		"status":              biz.ChatMessageStatusNormal,
		"error":               nil,
		"created_at":          float64(message.CreatedAt.Unix()),
	}, data[0])
	require.Empty(t, fixture.fileURLs.requests)
}

func TestWebAppPublicService_GetWebAppMessageFileRedirectsToFreshURL(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	message := fixture.messages[0]

	_, err := fixture.service.GetWebAppMessageFile(fixture.ctx, &v1.GetWebAppMessageFileRequest{
		AppCode:   fixture.setting.AppCode,
		MessageId: message.ID.String(),
		FileId:    message.Files[0].FileID.String(),
	})

	var redirect kratoshttp.Redirector
	require.ErrorAs(t, err, &redirect)
	location, status := redirect.Redirect()
	require.Equal(t, http.StatusFound, status)
	require.Equal(t, fixture.fileURLs.url, location)
	require.Len(t, fixture.fileURLs.requests, 1)
	request := fixture.fileURLs.requests[0]
	require.Equal(t, fixture.setting.TenantID, request.TenantID)
	require.Equal(t, fixture.setting.AppID, request.AppID)
	require.Equal(t, fixture.messages[0].Files[0].FileID, request.File.ID)
	require.Equal(t, biz.RunFileKindUpload, request.File.Kind)
	require.Equal(t, 5*time.Minute, request.TTL)
}

func TestWebAppPublicService_GetWebAppMessageFileHidesUnownedAndMissingFiles(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	foreignConversation := fixture.seedConversation(t, uuid.NewString(), time.Now().UTC())
	foreignMessage := fixture.seedMessage(t, foreignConversation.ID, 2, true)

	tests := map[string]struct {
		messageID uuid.UUID
		fileID    uuid.UUID
	}{
		"missing message": {
			messageID: uuid.New(),
			fileID:    uuid.New(),
		},
		"file not attached to message": {
			messageID: fixture.messages[0].ID,
			fileID:    uuid.New(),
		},
		"message owned by another subject": {
			messageID: foreignMessage.ID,
			fileID:    foreignMessage.Files[0].FileID,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := fixture.service.GetWebAppMessageFile(fixture.ctx, &v1.GetWebAppMessageFileRequest{
				AppCode:   fixture.setting.AppCode,
				MessageId: test.messageID.String(),
				FileId:    test.fileID.String(),
			})

			require.Error(t, err)
			mapped := kratoserrors.FromError(err)
			require.Equal(t, int32(http.StatusNotFound), mapped.Code)
			require.Equal(t, v1.ErrorReason_APPDEPLOY_RUN_FILE_NOT_FOUND.String(), mapped.Reason)
			require.Equal(t, "file not found", mapped.Message)
		})
	}
	require.Empty(t, fixture.fileURLs.requests)
}

func TestWebAppPublicService_GetWebAppMessageFileMapsDifyFailureToUnavailable(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	fixture.fileURLs.err = biz.ErrFileGrantUnavailable
	message := fixture.messages[0]

	_, err := fixture.service.GetWebAppMessageFile(fixture.ctx, &v1.GetWebAppMessageFileRequest{
		AppCode:   fixture.setting.AppCode,
		MessageId: message.ID.String(),
		FileId:    message.Files[0].FileID.String(),
	})

	require.Error(t, err)
	require.Equal(t, int32(http.StatusServiceUnavailable), kratoserrors.FromError(err).Code)
}

func TestWebAppPublicService_GetWebAppMessageFileRequiresPassport(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	message := fixture.messages[0]

	_, err := fixture.service.GetWebAppMessageFile(
		webAppPublicContext(t.Context(), "", ""),
		&v1.GetWebAppMessageFileRequest{
			AppCode:   fixture.setting.AppCode,
			MessageId: message.ID.String(),
			FileId:    message.Files[0].FileID.String(),
		},
	)

	require.Error(t, err)
	require.Equal(t, int32(http.StatusUnauthorized), kratoserrors.FromError(err).Code)
	require.Empty(t, fixture.fileURLs.requests)
}

func TestWebAppPublicService_ListWebAppMessagesPagesOldestLastWithFirstID(t *testing.T) {
	fixture := newWebAppChatFixture(t, 3)

	first, err := fixture.service.ListWebAppMessages(fixture.ctx, &v1.ListWebAppMessagesRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
		Limit:          2,
	})
	require.NoError(t, err)
	require.Equal(t, true, first.AsMap()["has_more"])
	page := first.AsMap()["data"].([]any)
	require.Equal(t, fixture.messages[1].ID.String(), page[0].(map[string]any)["id"])
	require.Equal(t, fixture.messages[2].ID.String(), page[1].(map[string]any)["id"])

	second, err := fixture.service.ListWebAppMessages(fixture.ctx, &v1.ListWebAppMessagesRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
		Limit:          2,
		FirstId:        fixture.messages[1].ID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, false, second.AsMap()["has_more"])
	require.Len(t, second.AsMap()["data"], 1)
	require.Equal(t, fixture.messages[0].ID.String(), second.AsMap()["data"].([]any)[0].(map[string]any)["id"])
}

func TestWebAppPublicService_ListWebAppMessagesSkipsTurnsStillInFlight(t *testing.T) {
	fixture := newWebAppChatFixture(t, 1)
	fixture.seedMessage(t, fixture.conversation.ID, 1, false)

	response, err := fixture.service.ListWebAppMessages(fixture.ctx, &v1.ListWebAppMessagesRequest{
		AppCode:        fixture.setting.AppCode,
		ConversationId: fixture.conversation.ID.String(),
	})

	require.NoError(t, err)
	require.Len(t, response.AsMap()["data"], 1)
}

func TestWebAppPublicService_ChatEndpointsRejectMissingPassport(t *testing.T) {
	fixture := newWebAppChatFixture(t, 0)
	ctx := webAppPublicContext(t.Context(), "", "")

	_, err := fixture.service.ListWebAppConversations(ctx, &v1.ListWebAppConversationsRequest{
		AppCode: fixture.setting.AppCode,
	})

	require.Error(t, err)
	require.Equal(t, int32(401), kratoserrors.FromError(err).Code)
}

func newWebAppChatFixture(t *testing.T, messages int) *webAppChatFixture {
	t.Helper()
	setting := newWebAppPublicTestSetting(access.ModePublic)
	fileURLs := &webAppPublicFileGrantRepo{url: "https://files.example.com/content?token=fresh"}
	service, passports, _, enterprise := newWebAppPublicTestServiceWithFileResolver(t, setting, false, fileURLs)
	passport := issueWebAppPublicPassport(t, service, setting, "")
	claims, err := passports.Verify(passport, setting.ID)
	require.NoError(t, err)

	fixture := &webAppChatFixture{
		service:    service,
		setting:    setting,
		ctx:        webAppPublicContext(t.Context(), "", passport),
		subjectID:  claims.EndUserID.String(),
		enterprise: enterprise,
		fileURLs:   fileURLs,
	}
	fixture.conversation = fixture.seedConversation(t, claims.EndUserID.String(), time.Now().UTC())
	for i := range messages {
		fixture.messages = append(fixture.messages, fixture.seedMessage(t, fixture.conversation.ID, i, true))
	}
	return fixture
}

func (f *webAppChatFixture) seedConversation(t *testing.T, subjectID string, updatedAt time.Time) *biz.Conversation {
	t.Helper()
	conversation := &biz.Conversation{
		ID:              uuid.New(),
		TenantID:        f.setting.TenantID,
		AppID:           f.setting.AppID,
		EnvironmentID:   f.setting.EnvironmentID,
		DeploymentID:    uuid.New(),
		Name:            "first question",
		Inputs:          map[string]any{"topic": "billing"},
		FromEndUserID:   subjectID,
		FromSubjectType: string(biz.RunPrincipalWebAppEndUser),
		FromChannel:     biz.ChatChannelWebApp,
		CreatedAt:       updatedAt,
		UpdatedAt:       updatedAt,
	}
	require.NoError(t, basedata.WithTx(t.Context(), f.conversationRepo(), func(
		ctx context.Context,
		txConversations biz.ConversationTxRepo,
	) error {
		return txConversations.Create(ctx, conversation)
	}))
	return conversation
}

func (f *webAppChatFixture) seedMessage(
	t *testing.T,
	conversationID uuid.UUID,
	position int,
	committed bool,
) *biz.ChatMessage {
	t.Helper()
	now := time.Now().UTC().Add(time.Duration(position) * time.Second)
	message := &biz.ChatMessage{
		ID:             uuid.New(),
		ConversationID: conversationID,
		TenantID:       f.setting.TenantID,
		AppID:          f.setting.AppID,
		EnvironmentID:  f.setting.EnvironmentID,
		Query:          "question " + uuid.NewString(),
		Inputs:         map[string]any{"locale": "en"},
		TaskID:         uuid.NewString(),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	repo := f.messageRepo()
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(
		ctx context.Context,
		txMessages biz.ChatMessageTxRepo,
	) error {
		return txMessages.Create(ctx, message)
	}))
	if !committed {
		message.Status = biz.ChatMessageStatusCreated
		return message
	}
	message.Status = biz.ChatMessageStatusNormal
	message.Answer = "answer " + strconv.Itoa(position)
	message.Files = []biz.ChatMessageFile{{
		FileID:    uuid.New(),
		Kind:      string(biz.RunFileKindUpload),
		Name:      "receipt.png",
		Size:      2048,
		MIMEType:  "image/png",
		Extension: ".png",
		BelongsTo: biz.ChatMessageFileBelongsToUser,
	}}
	require.NoError(t, basedata.WithTx(t.Context(), repo, func(
		ctx context.Context,
		txMessages biz.ChatMessageTxRepo,
	) error {
		return txMessages.Commit(ctx, biz.ChatMessageCommitCmd{
			ID:        message.ID,
			Status:    message.Status,
			Answer:    message.Answer,
			Files:     message.Files,
			UpdatedAt: now,
		})
	}))
	return message
}

func (f *webAppChatFixture) conversationRepo() biz.ConversationRepo {
	return appdeploydata.NewConversationRepo(f.enterprise)
}

func (f *webAppChatFixture) messageRepo() biz.ChatMessageRepo {
	return appdeploydata.NewChatMessageRepo(f.enterprise)
}

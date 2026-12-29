package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/url"
	"strings"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func (s *ServiceAPIService) ListServiceAPIConversations(
	ctx context.Context,
	req *v1.ListServiceAPIConversationsRequest,
) (*structpb.Struct, error) {
	ref, err := s.authenticateChat(ctx)
	if err != nil {
		return nil, err
	}
	lastID, err := optionalUUID(req.GetLastId())
	if err != nil {
		return nil, mapError(err)
	}
	page, err := s.chats.ListServiceAPIConversations(
		ctx,
		ref,
		req.GetUser(),
		lastID,
		int(req.GetLimit()),
		biz.ConversationSortBy(req.GetSortBy()),
	)
	if err != nil {
		return nil, mapServiceAPIChatError(err)
	}
	data := make([]any, len(page.Conversations))
	for i, conversation := range page.Conversations {
		data[i] = webAppConversationPayload(conversation)
	}
	return webAppChatPage(page.Limit, page.HasMore, data)
}

func (s *ServiceAPIService) DeleteServiceAPIConversation(
	ctx context.Context,
	req *v1.DeleteServiceAPIConversationRequest,
) (*v1.DeleteServiceAPIConversationResponse, error) {
	ref, err := s.authenticateChat(ctx)
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	if err := s.chats.DeleteServiceAPIConversation(ctx, ref, req.GetUser(), conversationID); err != nil {
		return nil, mapServiceAPIChatError(err)
	}
	return &v1.DeleteServiceAPIConversationResponse{}, nil
}

func (s *ServiceAPIService) RenameServiceAPIConversation(
	ctx context.Context,
	req *v1.RenameServiceAPIConversationRequest,
) (*structpb.Struct, error) {
	ref, err := s.authenticateChat(ctx)
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	conversation, err := s.chats.RenameServiceAPIConversation(
		ctx,
		ref,
		req.GetUser(),
		conversationID,
		req.GetName(),
		req.GetAutoGenerate(),
	)
	if err != nil {
		return nil, mapServiceAPIChatError(err)
	}
	response, err := structpb.NewStruct(webAppConversationPayload(conversation))
	if err != nil {
		return nil, mapError(fmt.Errorf("build service api conversation response: %w", err))
	}
	return response, nil
}

func (s *ServiceAPIService) ListServiceAPIMessages(
	ctx context.Context,
	req *v1.ListServiceAPIMessagesRequest,
) (*structpb.Struct, error) {
	ref, err := s.authenticateChat(ctx)
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	firstID, err := optionalUUID(req.GetFirstId())
	if err != nil {
		return nil, mapError(err)
	}
	page, err := s.chats.ListServiceAPIMessages(
		ctx,
		ref,
		req.GetUser(),
		conversationID,
		firstID,
		int(req.GetLimit()),
	)
	if err != nil {
		return nil, mapServiceAPIChatError(err)
	}
	data := make([]any, len(page.Messages))
	for i, message := range page.Messages {
		data[i] = serviceAPIChatMessagePayload(req.GetUser(), message)
	}
	return webAppChatPage(page.Limit, page.HasMore, data)
}

func mapServiceAPIChatError(err error) error {
	switch {
	case stderrors.Is(err, biz.ErrConversationCursorNotFound):
		return kratoserrors.NotFound("not_found", "Last Conversation Not Exists.")
	case stderrors.Is(err, biz.ErrConversationNotFound):
		return kratoserrors.NotFound("not_found", "Conversation Not Exists.")
	case stderrors.Is(err, biz.ErrChatMessageNotFound):
		return kratoserrors.NotFound("not_found", "First Message Not Exists.")
	default:
		return mapError(err)
	}
}

func serviceAPIChatMessagePayload(user string, message *biz.ChatMessage) map[string]any {
	messageTokens := serviceAPIUsageNumber(message.Usage, "prompt_tokens")
	answerTokens := serviceAPIUsageNumber(message.Usage, "completion_tokens")
	status := message.Status
	if status == biz.ChatMessageStatusCreated {
		status = biz.ChatMessageStatusNormal
	}
	files := make([]any, len(message.Files))
	for i, file := range message.Files {
		files[i] = serviceAPIChatMessageFilePayload(user, message.ID, i, file)
	}
	payload := map[string]any{
		"id":                        message.ID.String(),
		"conversation_id":           message.ConversationID.String(),
		"parent_message_id":         nil,
		"inputs":                    nonNilObject(message.Inputs),
		"query":                     message.Query,
		"answer":                    signAnswerFileURLs(user, message.Answer, message.Files),
		"feedback":                  nil,
		"retriever_resources":       []any{},
		"created_at":                float64(message.CreatedAt.Unix()),
		"agent_thoughts":            []any{},
		"message_files":             files,
		"message_tokens":            messageTokens,
		"answer_tokens":             answerTokens,
		"total_tokens":              messageTokens + answerTokens,
		"provider_response_latency": serviceAPIUsageNumber(message.Usage, "provider_response_latency"),
		"total_price":               serviceAPIUsageValue(message.Usage, "total_price"),
		"currency":                  serviceAPIUsageValue(message.Usage, "currency"),
		"status":                    status,
		"error":                     nil,
		"extra_contents":            []any{},
	}
	if message.ParentMessageID != nil {
		payload["parent_message_id"] = message.ParentMessageID.String()
	}

	if message.Error != nil {
		payload["error"] = *message.Error
	}
	return payload
}

func signAnswerFileURLs(user, answer string, files []biz.ChatMessageFile) string {
	if answer == "" || len(files) == 0 {
		return answer
	}

	var result strings.Builder
	cursor := 0
	for cursor < len(answer) {
		open := strings.Index(answer[cursor:], "](")
		if open < 0 {
			break
		}
		destinationStart := cursor + open + 2
		close := strings.IndexByte(answer[destinationStart:], ')')
		if close < 0 {
			break
		}
		destinationEnd := destinationStart + close
		replacement, ok := serviceAPIAnswerFilePreviewURL(user, answer[destinationStart:destinationEnd], files)
		if ok {
			result.WriteString(answer[cursor:destinationStart])
			result.WriteString(replacement)
		} else {
			result.WriteString(answer[cursor:destinationEnd])
		}
		cursor = destinationEnd
	}
	result.WriteString(answer[cursor:])
	return result.String()
}

func serviceAPIAnswerFilePreviewURL(user, rawURL string, files []biz.ChatMessageFile) (string, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", false
	}
	const prefix = "/files/appdeploy/"
	const suffix = "/content"
	if !strings.HasPrefix(parsed.Path, prefix) || !strings.HasSuffix(parsed.Path, suffix) || parsed.Query().Get("token") == "" {
		return "", false
	}
	fileID, err := uuid.Parse(parsed.Path[len(prefix) : len(parsed.Path)-len(suffix)])
	if err != nil {
		return "", false
	}
	for _, file := range files {
		if file.FileID != fileID || (file.Kind != string(biz.RunFileKindUpload) && file.Kind != string(biz.RunFileKindTool)) {
			continue
		}
		previewURL := fmt.Sprintf("/v2/files/%s/preview?user=%s", fileID, url.QueryEscape(user))
		if file.Kind == string(biz.RunFileKindTool) {
			previewURL += "&kind=tool"
		}
		if attachment := parsed.Query().Get("as_attachment"); attachment == "true" || attachment == "false" {
			previewURL += "&as_attachment=" + attachment
		}
		return previewURL, true
	}
	return "", false
}

func serviceAPIChatMessageFilePayload(
	user string,
	messageID uuid.UUID,
	index int,
	file biz.ChatMessageFile,
) map[string]any {
	previewURL := fmt.Sprintf("/v2/files/%s/preview?user=%s", file.FileID, url.QueryEscape(user))
	if file.Kind == string(biz.RunFileKindTool) {
		previewURL += "&kind=tool"
	}
	return map[string]any{
		"id":              file.RelationID(messageID, index).String(),
		"filename":        file.Name,
		"type":            webAppChatFileType(file.MIMEType),
		"url":             previewURL,
		"mime_type":       file.MIMEType,
		"size":            float64(file.Size),
		"transfer_method": webAppChatFileTransferMethod(file.Kind),
		"belongs_to":      file.BelongsTo,
		"upload_file_id":  file.FileID.String(),
	}
}

func serviceAPIUsageNumber(usage map[string]any, key string) float64 {
	value, _ := usage[key].(float64)
	return value
}

func serviceAPIUsageValue(usage map[string]any, key string) any {
	if value, ok := usage[key]; ok {
		return value
	}
	return nil
}

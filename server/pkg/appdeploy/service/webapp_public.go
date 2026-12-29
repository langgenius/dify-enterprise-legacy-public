package service

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type WebAppPublicService struct {
	v1.UnimplementedWebAppPublicServiceServer

	access       *biz.WebAppAccessUsecase
	credentials  PublicCredentialReader
	sites        biz.AppSiteRepo
	metadata     *biz.WebAppMetadataUsecase
	chats        *biz.ChatQueryUsecase
	uploadLimits WebAppUploadLimits
}

type PublicCredentials struct {
	Authorization string
	Passport      string
}

type PublicCredentialReader interface {
	Credentials(context.Context) (PublicCredentials, error)
}

var _ v1.WebAppPublicServiceServer = (*WebAppPublicService)(nil)

func NewWebAppPublicService(
	access *biz.WebAppAccessUsecase,
	credentials PublicCredentialReader,
	sites biz.AppSiteRepo,
	metadata *biz.WebAppMetadataUsecase,
	chats *biz.ChatQueryUsecase,
	uploadLimits WebAppUploadLimits,
) *WebAppPublicService {
	return &WebAppPublicService{
		access:       access,
		credentials:  credentials,
		sites:        sites,
		metadata:     metadata,
		chats:        chats,
		uploadLimits: uploadLimits,
	}
}

func (s *WebAppPublicService) GetWebAppAccessMode(ctx context.Context, req *v1.GetWebAppAccessModeRequest) (*v1.GetWebAppAccessModeResponse, error) {
	setting, err := s.access.LoadSetting(ctx, req.GetAppCode())
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.GetWebAppAccessModeResponse{AccessMode: setting.Mode.String()}, nil
}

func (s *WebAppPublicService) GetWebAppPermission(ctx context.Context, req *v1.GetWebAppPermissionRequest) (*v1.GetWebAppPermissionResponse, error) {
	appID, err := uuid.Parse(req.GetAppId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	if access.Setting.AppID != appID {
		return nil, webAppDecisionError(apprunnerroute.WebAppAccessDenied)
	}
	return &v1.GetWebAppPermissionResponse{Result: true}, nil
}

func (s *WebAppPublicService) CreateWebAppPassport(ctx context.Context, req *v1.GetWebAppPassportRequest) (*structpb.Struct, error) {
	setting, err := s.access.LoadSetting(ctx, req.GetAppCode())
	if err != nil {
		return nil, mapError(err)
	}

	credentials, err := s.credentialsFor(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	issued, err := s.access.IssuePassport(ctx, setting, biz.WebAppVisitorCredentials{
		DifyLoginToken: bearerToken(credentials.Authorization),
		Passport:       credentials.Passport,
	}, req.GetUserId())
	if err != nil {
		return nil, mapError(err)
	}
	if err := webAppDecisionError(issued.Decision); err != nil {
		return nil, err
	}

	return structpb.NewStruct(map[string]any{"access_token": issued.Token})
}

func (s *WebAppPublicService) GetWebAppLoginStatus(
	ctx context.Context,
	req *v1.GetWebAppLoginStatusRequest,
) (*v1.GetWebAppLoginStatusResponse, error) {
	credentials, err := s.credentialsFor(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	status, err := s.access.ResolveLoginStatus(ctx, req.GetAppCode(), biz.WebAppVisitorCredentials{
		DifyLoginToken: bearerToken(credentials.Authorization),
		Passport:       credentials.Passport,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.GetWebAppLoginStatusResponse{
		LoggedIn:    status.LoggedIn,
		AppLoggedIn: status.AppLoggedIn,
	}, nil
}

func (s *WebAppPublicService) GetWebAppSite(ctx context.Context, req *v1.GetWebAppSiteRequest) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	setting := access.Setting
	site, err := s.sites.Get(ctx, setting.TenantID, setting.AppID)
	if err != nil {
		return nil, mapError(err)
	}
	policy := biz.WebAppChannelPolicy
	return structpb.NewStruct(map[string]any{
		"app_id":      setting.AppID.String(),
		"end_user_id": access.Claims.EndUserID.String(),
		"enable_site": setting.Enabled,
		"site": map[string]any{
			"title":                   site.Title,
			"icon_type":               site.IconType,
			"icon":                    site.Icon,
			"icon_background":         site.IconBackground,
			"icon_url":                site.IconURL,
			"description":             site.Description,
			"copyright":               site.Copyright,
			"privacy_policy":          site.PrivacyPolicy,
			"custom_disclaimer":       site.CustomDisclaimer,
			"default_language":        site.DefaultLanguage,
			"show_workflow_steps":     site.ShowWorkflowSteps,
			"use_icon_as_answer_icon": site.UseIconAsAnswerIcon,
		},
		"plan":             policy.Plan,
		"can_replace_logo": policy.CanReplaceLogo,
		"custom_config": map[string]any{
			"remove_webapp_brand": policy.RemoveWebAppBrand,
			"replace_webapp_logo": policy.ReplaceWebAppLogo,
		},
	})
}

// WebAppUploadLimits is what the web client shows in its upload dialogs. Dify
// alone enforces the real ceilings, when it mints a file grant and again at the
// upload endpoint, so nothing here gates an upload. Helm therefore has to hand
// the same values to Dify and to enterprise, or the dialog offers a size that
// Dify then refuses.
type WebAppUploadLimits struct {
	FileSizeLimit           int
	ImageFileSizeLimit      int
	AudioFileSizeLimit      int
	VideoFileSizeLimit      int
	WorkflowFileUploadLimit int
}

func (s *WebAppPublicService) GetWebAppParameters(ctx context.Context, req *v1.GetWebAppParametersRequest) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	parameters, err := s.metadata.GetParameters(ctx, access.Setting.DeploymentRef())
	if err != nil {
		return nil, mapError(err)
	}
	userInputForm := make([]any, len(parameters.UserInputForm))
	for i, control := range parameters.UserInputForm {
		userInputForm[i] = control
	}
	payload := map[string]any{
		"user_input_form": userInputForm,
		"file_upload":     webAppFeature(parameters.Features, "file_upload"),
		"system_parameters": map[string]any{
			"file_size_limit":            s.uploadLimits.FileSizeLimit,
			"image_file_size_limit":      s.uploadLimits.ImageFileSizeLimit,
			"audio_file_size_limit":      s.uploadLimits.AudioFileSizeLimit,
			"video_file_size_limit":      s.uploadLimits.VideoFileSizeLimit,
			"workflow_file_upload_limit": s.uploadLimits.WorkflowFileUploadLimit,
		},
		"opening_statement":   webAppOpeningStatement(parameters.Features),
		"suggested_questions": webAppSuggestedQuestions(parameters.Features),
	}
	for _, feature := range biz.WebAppChannelPolicy.DisabledFeatures {
		payload[feature] = webAppDisabledFeature()
	}
	response, err := structpb.NewStruct(payload)
	if err != nil {
		return nil, mapError(fmt.Errorf("build webapp parameters response: %w", err))
	}
	return response, nil
}

func (s *WebAppPublicService) GetWebAppMeta(ctx context.Context, req *v1.GetWebAppMetaRequest) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	providerIDs, err := s.metadata.GetToolProviderIDs(ctx, access.Setting.DeploymentRef())
	if err != nil {
		return nil, mapError(err)
	}
	// The Dify web client reads tool_icons by provider key; an empty value is no icon.
	toolIcons := make(map[string]any, len(providerIDs))
	for _, providerID := range providerIDs {
		toolIcons[providerID] = ""
	}
	response, err := structpb.NewStruct(map[string]any{"tool_icons": toolIcons})
	if err != nil {
		return nil, mapError(fmt.Errorf("build webapp metadata response: %w", err))
	}
	return response, nil
}

func (s *WebAppPublicService) ListWebAppConversations(
	ctx context.Context,
	req *v1.ListWebAppConversationsRequest,
) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	lastID, err := optionalUUID(req.GetLastId())
	if err != nil {
		return nil, mapError(err)
	}
	page, err := s.chats.ListConversations(ctx, access, lastID, int(req.GetLimit()), req.GetPinned())
	if err != nil {
		return nil, mapError(err)
	}
	data := make([]any, len(page.Conversations))
	for i, conversation := range page.Conversations {
		data[i] = webAppConversationPayload(conversation)
	}
	return webAppChatPage(page.Limit, page.HasMore, data)
}

func (s *WebAppPublicService) PinWebAppConversation(
	ctx context.Context,
	req *v1.UpdateWebAppConversationPinRequest,
) (*structpb.Struct, error) {
	return s.updateConversationPin(ctx, req, true)
}

func (s *WebAppPublicService) UnpinWebAppConversation(
	ctx context.Context,
	req *v1.UpdateWebAppConversationPinRequest,
) (*structpb.Struct, error) {
	return s.updateConversationPin(ctx, req, false)
}

func (s *WebAppPublicService) updateConversationPin(
	ctx context.Context,
	req *v1.UpdateWebAppConversationPinRequest,
	pinned bool,
) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	if pinned {
		err = s.chats.PinConversation(ctx, access, conversationID)
	} else {
		err = s.chats.UnpinConversation(ctx, access, conversationID)
	}
	if err != nil {
		return nil, mapError(err)
	}
	return structpb.NewStruct(map[string]any{"result": "success"})
}

func (s *WebAppPublicService) DeleteWebAppConversation(
	ctx context.Context,
	req *v1.DeleteWebAppConversationRequest,
) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	if err := s.chats.DeleteConversation(ctx, access, conversationID); err != nil {
		return nil, mapError(err)
	}
	return structpb.NewStruct(map[string]any{"result": "success"})
}

func (s *WebAppPublicService) RenameWebAppConversation(
	ctx context.Context,
	req *v1.RenameWebAppConversationRequest,
) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	conversationID, err := uuid.Parse(req.GetConversationId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	conversation, err := s.chats.RenameConversation(
		ctx,
		access,
		conversationID,
		req.GetName(),
		req.GetAutoGenerate(),
	)
	if err != nil {
		return nil, mapError(err)
	}
	return structpb.NewStruct(webAppConversationPayload(conversation))
}

func (s *WebAppPublicService) ListWebAppMessages(
	ctx context.Context,
	req *v1.ListWebAppMessagesRequest,
) (*structpb.Struct, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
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
	page, err := s.chats.ListMessages(ctx, access, conversationID, firstID, int(req.GetLimit()))
	if err != nil {
		return nil, mapError(err)
	}
	data := make([]any, len(page.Messages))
	for i, message := range page.Messages {
		data[i] = webAppChatMessagePayload(req.GetAppCode(), message)
	}
	return webAppChatPage(page.Limit, page.HasMore, data)
}

func (s *WebAppPublicService) GetWebAppMessageFile(
	ctx context.Context,
	req *v1.GetWebAppMessageFileRequest,
) (*emptypb.Empty, error) {
	access, err := s.authorizeVisitor(ctx, req.GetAppCode())
	if err != nil {
		return nil, err
	}
	messageID, err := uuid.Parse(req.GetMessageId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	fileID, err := uuid.Parse(req.GetFileId())
	if err != nil {
		return nil, mapError(biz.ErrInvalidArgument)
	}
	location, err := s.chats.ResolveMessageFileURL(ctx, access, messageID, fileID)
	if err != nil {
		return nil, mapError(err)
	}
	return nil, kratoshttp.NewRedirect(location, http.StatusFound)
}

func (s *WebAppPublicService) authorizeVisitor(ctx context.Context, appCode string) (*biz.WebAppAccess, error) {
	credentials, err := s.credentialsFor(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	if strings.TrimSpace(credentials.Passport) == "" {
		return nil, errors.Unauthorized(v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String(), "valid webapp passport is required")
	}
	access, err := s.access.Authorize(ctx, appCode, credentials.Passport)
	if err != nil {
		return nil, mapError(err)
	}
	if err := webAppDecisionError(access.Decision); err != nil {
		return nil, err
	}
	return access, nil
}

func webAppDecisionError(decision apprunnerroute.WebAppDecision) error {
	switch decision {
	case apprunnerroute.WebAppAllow:
		return nil
	case apprunnerroute.WebAppPassportInvalid:
		return errors.Unauthorized(v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String(), "valid webapp passport is required")
	case apprunnerroute.WebAppAccessDenied:
		return errors.Unauthorized(
			v1.ErrorReason_APPDEPLOY_WEB_APP_ACCESS_DENIED.String(),
			"You do not have permission to access this web app.",
		)
	case apprunnerroute.WebAppDisabled:
		return errors.NotFound(v1.ErrorReason_APPDEPLOY_APPLICATION_UNAVAILABLE.String(), "application unavailable")
	default:
		return errors.InternalServer(
			v1.ErrorReason_APPDEPLOY_INTERNAL.String(),
			"internal error",
		).WithCause(fmt.Errorf("unsupported webapp decision %q", decision))
	}
}

func (s *WebAppPublicService) credentialsFor(ctx context.Context) (PublicCredentials, error) {
	credentials, err := s.credentials.Credentials(ctx)
	if err != nil {
		return PublicCredentials{}, errors.InternalServer(
			v1.ErrorReason_APPDEPLOY_INTERNAL.String(),
			"internal error",
		).WithCause(fmt.Errorf("read webapp public credentials: %w", err))
	}
	return credentials, nil
}

func bearerToken(authorization string) string {
	return strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))
}

func webAppFeature(features map[string]any, name string) map[string]any {
	feature, ok := features[name].(map[string]any)
	if !ok || feature == nil || feature["enabled"] != true {
		return webAppDisabledFeature()
	}
	return feature
}

func webAppOpeningStatement(features map[string]any) string {
	statement, _ := features["opening_statement"].(string)
	return statement
}

func webAppSuggestedQuestions(features map[string]any) []any {
	raw, _ := features["suggested_questions"].([]any)
	questions := make([]any, 0, len(raw))
	for _, question := range raw {
		if text, ok := question.(string); ok {
			questions = append(questions, text)
		}
	}
	return questions
}

func webAppDisabledFeature() map[string]any {
	return map[string]any{"enabled": false}
}

func optionalUUID(raw string) (*uuid.UUID, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parsed, err := uuid.Parse(raw)
	if err != nil {
		return nil, biz.ErrInvalidArgument
	}
	return &parsed, nil
}

func webAppChatPage(limit int, hasMore bool, data []any) (*structpb.Struct, error) {
	response, err := structpb.NewStruct(map[string]any{
		"limit":    float64(limit),
		"has_more": hasMore,
		"data":     data,
	})
	if err != nil {
		return nil, mapError(fmt.Errorf("build webapp chat page response: %w", err))
	}
	return response, nil
}

// status is fixed because a conversation of ours has no lifecycle of its own:
// only its turns carry one. introduction comes from the turn ledger, which
// the Dify web client falls back from to the DSL opening statement.
func webAppConversationPayload(conversation *biz.Conversation) map[string]any {
	return map[string]any{
		"id":           conversation.ID.String(),
		"name":         conversation.Name,
		"inputs":       nonNilObject(conversation.Inputs),
		"status":       "normal",
		"introduction": conversation.Introduction,
		"created_at":   float64(conversation.CreatedAt.Unix()),
		"updated_at":   float64(conversation.UpdatedAt.Unix()),
	}
}

// feedback, retriever_resources and agent_thoughts have no counterpart here
// and are answered empty: the Dify web client reads all three off every
// message, and a missing key reads as a broken response rather than an absent
// feature.
func webAppChatMessagePayload(appCode string, message *biz.ChatMessage) map[string]any {
	files := make([]any, len(message.Files))
	for i, file := range message.Files {
		files[i] = webAppChatMessageFilePayload(appCode, message.ID, i, file)
	}
	payload := map[string]any{
		"id":                  message.ID.String(),
		"conversation_id":     message.ConversationID.String(),
		"parent_message_id":   nil,
		"inputs":              nonNilObject(message.Inputs),
		"query":               message.Query,
		"answer":              message.Answer,
		"message_files":       files,
		"feedback":            nil,
		"retriever_resources": []any{},
		"agent_thoughts":      []any{},
		"metadata":            nonNilObject(message.MessageMetadata),
		"status":              message.Status,
		"error":               nil,
		"created_at":          float64(message.CreatedAt.Unix()),
	}
	if message.ParentMessageID != nil {
		payload["parent_message_id"] = message.ParentMessageID.String()
	}

	if message.Error != nil {
		payload["error"] = *message.Error
	}
	return payload
}

func webAppChatMessageFilePayload(
	appCode string,
	messageID uuid.UUID,
	index int,
	file biz.ChatMessageFile,
) map[string]any {
	return map[string]any{
		"id":              file.RelationID(messageID, index).String(),
		"filename":        file.Name,
		"type":            webAppChatFileType(file.MIMEType),
		"url":             webAppChatMessageFileURL(appCode, messageID, file.FileID),
		"mime_type":       file.MIMEType,
		"size":            float64(file.Size),
		"transfer_method": webAppChatFileTransferMethod(file.Kind),
		"belongs_to":      file.BelongsTo,
	}
}

func webAppChatMessageFileURL(appCode string, messageID, fileID uuid.UUID) string {
	return fmt.Sprintf(
		"/api/environment/%s/messages/%s/files/%s",
		url.PathEscape(appCode),
		messageID,
		fileID,
	)
}

func webAppChatFileType(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	default:
		return "document"
	}
}

func webAppChatFileTransferMethod(kind string) string {
	if kind == string(biz.RunFileKindTool) {
		return "tool_file"
	}
	return "local_file"
}

func nonNilObject(object map[string]any) map[string]any {
	if object == nil {
		return map[string]any{}
	}
	return object
}

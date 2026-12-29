package biz

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

const (
	defaultChatPageSize = 20
	maxChatPageSize     = 100
)

type ChatQueryUsecase struct {
	conversations ConversationRepo
	pins          ConversationPinRepo
	messages      ChatMessageRepo
	fileURLs      DifyFileGrantRepo
}

type ChatMessageFileResolveQuery struct {
	TenantID    uuid.UUID
	AppID       uuid.UUID
	Subject     string
	IsAnonymous bool
	File        RunFileRef
	TTL         time.Duration
}

func NewChatQueryUsecase(
	conversations ConversationRepo,
	pins ConversationPinRepo,
	messages ChatMessageRepo,
	fileURLs DifyFileGrantRepo,
) *ChatQueryUsecase {
	return &ChatQueryUsecase{conversations: conversations, pins: pins, messages: messages, fileURLs: fileURLs}
}

type ConversationPage struct {
	Conversations []*Conversation
	// Limit is the page size actually served, which a caller that asked for
	// none or for more than the ceiling needs reported back.
	Limit   int
	HasMore bool
}

type ChatMessagePage struct {
	Messages []*ChatMessage
	Limit    int
	HasMore  bool
}

func (uc *ChatQueryUsecase) ListConversations(
	ctx context.Context,
	access *WebAppAccess,
	lastID *uuid.UUID,
	limit int,
	pinned bool,
) (*ConversationPage, error) {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return nil, err
	}
	return uc.listConversations(ctx, chatAccess, lastID, limit, pinned, ConversationSortUpdatedAtDesc)
}

func (uc *ChatQueryUsecase) ListServiceAPIConversations(
	ctx context.Context,
	ref DeploymentRef,
	user string,
	lastID *uuid.UUID,
	limit int,
	sortBy ConversationSortBy,
) (*ConversationPage, error) {
	access, err := serviceAPIChatAccess(ref, user)
	if err != nil {
		return nil, err
	}
	if sortBy == "" {
		sortBy = ConversationSortUpdatedAtDesc
	}
	if !sortBy.Valid() {
		return nil, ErrInvalidArgument
	}
	page, err := uc.listConversations(ctx, access, lastID, limit, false, sortBy)
	if lastID != nil && errors.Is(err, ErrConversationNotFound) {
		return nil, ErrConversationCursorNotFound
	}
	return page, err
}

func (uc *ChatQueryUsecase) listConversations(
	ctx context.Context,
	access chatAccess,
	lastID *uuid.UUID,
	limit int,
	pinned bool,
	sortBy ConversationSortBy,
) (*ConversationPage, error) {
	limit = chatPageSize(limit)
	var rows []*Conversation
	var err error
	if pinned {
		rows, err = uc.pins.ListConversations(ctx, ConversationPinListQuery{
			Ref:             access.ref,
			FromEndUserID:   access.subject.id,
			FromSubjectType: string(access.subject.principalType),
			Before:          lastID,
			Limit:           limit + 1,
		})
	} else {
		rows, err = uc.conversations.List(ctx, ConversationListQuery{
			Ref:             access.ref,
			FromEndUserID:   access.subject.id,
			FromSubjectType: string(access.subject.principalType),
			ExcludePinned:   access.excludePinned,
			Before:          lastID,
			SortBy:          sortBy,
			Limit:           limit + 1,
		})
	}
	if err != nil {
		return nil, err
	}
	conversations, hasMore := truncatePage(rows, limit)
	return &ConversationPage{Conversations: conversations, Limit: limit, HasMore: hasMore}, nil
}

func (uc *ChatQueryUsecase) DeleteConversation(ctx context.Context, access *WebAppAccess, id uuid.UUID) error {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return err
	}
	return uc.deleteConversation(ctx, chatAccess, id)
}

func (uc *ChatQueryUsecase) DeleteServiceAPIConversation(
	ctx context.Context,
	ref DeploymentRef,
	user string,
	id uuid.UUID,
) error {
	access, err := serviceAPIChatAccess(ref, user)
	if err != nil {
		return err
	}
	return uc.deleteConversation(ctx, access, id)
}

func (uc *ChatQueryUsecase) deleteConversation(ctx context.Context, access chatAccess, id uuid.UUID) error {
	conversation, err := uc.ownedConversation(ctx, access, id)
	if err != nil {
		return err
	}
	return data.WithTx2(ctx, uc.conversations, uc.pins, func(
		ctx context.Context,
		conversations ConversationTxRepo,
		pins ConversationPinTxRepo,
	) error {
		if err := pins.DeleteByConversation(ctx, access.ref, conversation.ID); err != nil {
			return err
		}
		return conversations.SoftDelete(ctx, access.ref, conversation.ID, timeNow())
	})
}

func (uc *ChatQueryUsecase) PinConversation(ctx context.Context, access *WebAppAccess, id uuid.UUID) error {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return err
	}
	conversation, err := uc.ownedConversation(ctx, chatAccess, id)
	if err != nil {
		return err
	}
	pin, err := newConversationPin(access, conversation.ID)
	if err != nil {
		return err
	}
	return uc.pins.Pin(ctx, pin)
}

func (uc *ChatQueryUsecase) UnpinConversation(ctx context.Context, access *WebAppAccess, id uuid.UUID) error {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return err
	}
	conversation, err := uc.ownedConversation(ctx, chatAccess, id)
	if err != nil {
		return err
	}
	pin, err := newConversationPin(access, conversation.ID)
	if err != nil {
		return err
	}
	return uc.pins.Unpin(ctx, pin)
}

// RenameConversation with autoGenerate makes no model call for a title: the
// first query is reused, and the same truncation already names a conversation
// at its first turn.
func (uc *ChatQueryUsecase) RenameConversation(
	ctx context.Context,
	access *WebAppAccess,
	id uuid.UUID,
	name string,
	autoGenerate bool,
) (*Conversation, error) {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return nil, err
	}
	return uc.renameConversation(ctx, chatAccess, id, name, autoGenerate)
}

func (uc *ChatQueryUsecase) RenameServiceAPIConversation(
	ctx context.Context,
	ref DeploymentRef,
	user string,
	id uuid.UUID,
	name string,
	autoGenerate bool,
) (*Conversation, error) {
	access, err := serviceAPIChatAccess(ref, user)
	if err != nil {
		return nil, err
	}
	return uc.renameConversation(ctx, access, id, name, autoGenerate)
}

func (uc *ChatQueryUsecase) renameConversation(
	ctx context.Context,
	access chatAccess,
	id uuid.UUID,
	name string,
	autoGenerate bool,
) (*Conversation, error) {
	conversation, err := uc.ownedConversation(ctx, access, id)
	if err != nil {
		return nil, err
	}
	if autoGenerate {
		first, err := uc.messages.FirstByConversation(ctx, conversation.ID)
		if err != nil {
			return nil, err
		}
		name = first.Query
	}
	name = truncateBytes(name, maxConversationNameBytes)
	if name == "" {
		return nil, ErrInvalidArgument
	}
	now := timeNow()
	if err := uc.conversations.Rename(ctx, access.ref, conversation.ID, name, now); err != nil {
		return nil, err
	}
	conversation.Name = name
	conversation.UpdatedAt = now
	return conversation, nil
}

func (uc *ChatQueryUsecase) ListMessages(
	ctx context.Context,
	access *WebAppAccess,
	conversationID uuid.UUID,
	firstID *uuid.UUID,
	limit int,
) (*ChatMessagePage, error) {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return nil, err
	}
	return uc.listMessages(
		ctx,
		chatAccess,
		conversationID,
		firstID,
		limit,
		[]string{ChatMessageStatusNormal, ChatMessageStatusStopped, ChatMessageStatusError},
	)
}

func (uc *ChatQueryUsecase) ListServiceAPIMessages(
	ctx context.Context,
	ref DeploymentRef,
	user string,
	conversationID uuid.UUID,
	firstID *uuid.UUID,
	limit int,
) (*ChatMessagePage, error) {
	access, err := serviceAPIChatAccess(ref, user)
	if err != nil {
		return nil, err
	}
	return uc.listMessages(ctx, access, conversationID, firstID, limit, nil)
}

func (uc *ChatQueryUsecase) listMessages(
	ctx context.Context,
	access chatAccess,
	conversationID uuid.UUID,
	firstID *uuid.UUID,
	limit int,
	statuses []string,
) (*ChatMessagePage, error) {
	conversation, err := uc.ownedConversation(ctx, access, conversationID)
	if err != nil {
		return nil, err
	}
	limit = chatPageSize(limit)
	rows, err := uc.messages.ListByConversation(
		ctx,
		conversation.ID,
		firstID,
		statuses,
		limit+1,
	)
	if err != nil {
		return nil, err
	}
	messages, hasMore := truncatePage(rows, limit)
	slices.Reverse(messages)
	return &ChatMessagePage{Messages: messages, Limit: limit, HasMore: hasMore}, nil
}

const chatMessageFileResolveGrantTTL = 5 * time.Minute

func (uc *ChatQueryUsecase) ResolveMessageFileURL(
	ctx context.Context,
	access *WebAppAccess,
	messageID uuid.UUID,
	fileID uuid.UUID,
) (string, error) {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return "", err
	}
	message, err := uc.messages.Get(ctx, chatAccess.ref, messageID)
	if err != nil {
		if errors.Is(err, ErrChatMessageNotFound) {
			return "", ErrChatMessageFileNotFound
		}
		return "", err
	}
	if _, err := uc.ownedConversation(ctx, chatAccess, message.ConversationID); err != nil {
		if errors.Is(err, ErrConversationNotFound) {
			return "", ErrChatMessageFileNotFound
		}
		return "", err
	}
	for _, file := range message.Files {
		if file.FileID != fileID {
			continue
		}
		kind := RunFileKind(file.Kind)
		if !kind.Valid() {
			return "", ErrChatMessageFileNotFound
		}
		location, err := uc.fileURLs.ResolveChatMessageFileURL(ctx, ChatMessageFileResolveQuery{
			TenantID:    access.Setting.TenantID,
			AppID:       access.Setting.AppID,
			Subject:     chatAccess.subject.encoded,
			IsAnonymous: chatAccess.subject.isAnonymous,
			File:        RunFileRef{ID: file.FileID, Kind: kind},
			TTL:         chatMessageFileResolveGrantTTL,
		})
		if errors.Is(err, ErrRunFileNotFound) {
			return "", ErrChatMessageFileNotFound
		}
		return location, err
	}
	return "", ErrChatMessageFileNotFound
}

// ownedConversation reports a conversation belonging to another subject as
// missing rather than forbidden, so a probing caller learns nothing about it.
func (uc *ChatQueryUsecase) ownedConversation(
	ctx context.Context,
	access chatAccess,
	id uuid.UUID,
) (*Conversation, error) {
	conversation, err := uc.conversations.Get(ctx, access.ref, id)
	if err != nil {
		return nil, err
	}
	if !conversation.ownedBy(access.subject) {
		return nil, ErrConversationNotFound
	}
	return conversation, nil
}

type chatAccess struct {
	ref           DeploymentRef
	subject       runSubject
	excludePinned bool
}

func webAppChatAccess(access *WebAppAccess) (chatAccess, error) {
	if access == nil {
		return chatAccess{}, ErrInvalidArgument
	}
	subject, err := access.subject()
	if err != nil {
		return chatAccess{}, err
	}
	return chatAccess{ref: access.Setting.DeploymentRef(), subject: subject, excludePinned: true}, nil
}

func serviceAPIChatAccess(ref DeploymentRef, user string) (chatAccess, error) {
	if err := ref.Validate(); err != nil {
		return chatAccess{}, err
	}
	subject, err := newSubject(ref.EnvironmentID, RunPrincipal{Type: RunPrincipalServiceAPIUser, ServiceAPIUser: user})
	if err != nil {
		return chatAccess{}, err
	}
	return chatAccess{ref: ref, subject: subject}, nil
}

func newConversationPin(access *WebAppAccess, conversationID uuid.UUID) (*ConversationPin, error) {
	chatAccess, err := webAppChatAccess(access)
	if err != nil {
		return nil, err
	}
	return &ConversationPin{
		ID:              uuid.New(),
		TenantID:        access.Setting.TenantID,
		AppID:           access.Setting.AppID,
		EnvironmentID:   access.Setting.EnvironmentID,
		ConversationID:  conversationID,
		FromEndUserID:   chatAccess.subject.id,
		FromSubjectType: string(chatAccess.subject.principalType),
		CreatedAt:       timeNow(),
	}, nil
}

func chatPageSize(limit int) int {
	if limit <= 0 {
		return defaultChatPageSize
	}
	return min(limit, maxChatPageSize)
}

// truncatePage turns the extra row fetched past the page size into the
// has-more flag, the same way dify's infinite-scroll pagination does.
func truncatePage[T any](rows []T, limit int) ([]T, bool) {
	if len(rows) > limit {
		return rows[:limit], true
	}
	return rows, false
}

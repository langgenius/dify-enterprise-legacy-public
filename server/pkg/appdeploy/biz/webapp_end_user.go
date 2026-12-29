package biz

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

type EndUserType string

const EndUserTypeBrowser EndUserType = "browser"

var ErrWebAppEndUserNotFound = errors.New("webapp end user not found")

type WebAppEndUser struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	AppID       uuid.UUID
	Type        EndUserType
	SessionID   string
	IsAnonymous bool
}

type GetOrCreateEndUserByTypeParams struct {
	TenantID    uuid.UUID
	AppID       uuid.UUID
	Type        EndUserType
	UserID      string
	IsAnonymous bool
}

type WebAppEndUserRepo interface {
	GetEndUserByID(ctx context.Context, tenantID, appID, endUserID uuid.UUID) (*WebAppEndUser, error)
	GetOrCreateEndUserByType(ctx context.Context, params GetOrCreateEndUserByTypeParams) (*WebAppEndUser, error)
}

package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyenduser"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
)

type webAppEndUserRepo struct {
	client *difyent.Client
}

func NewWebAppEndUserRepo(client basedata.DifyClient) biz.WebAppEndUserRepo {
	return &webAppEndUserRepo{client: (*difyent.Client)(client)}
}

func (r *webAppEndUserRepo) GetEndUserByID(
	ctx context.Context,
	tenantID, appID, endUserID uuid.UUID,
) (*biz.WebAppEndUser, error) {
	row, err := r.client.DifyEndUser.Query().
		Where(
			difyenduser.ID(endUserID),
			difyenduser.TenantID(tenantID.String()),
			difyenduser.AppID(appID.String()),
			difyenduser.Type(string(biz.EndUserTypeBrowser)),
		).
		Only(ctx)
	if err != nil {
		if difyent.IsNotFound(err) {
			return nil, biz.ErrWebAppEndUserNotFound
		}
		return nil, fmt.Errorf("get webapp end user: %w", err)
	}
	return webAppEndUserFromRow(row)
}

func (r *webAppEndUserRepo) GetOrCreateEndUserByType(
	ctx context.Context,
	params biz.GetOrCreateEndUserByTypeParams,
) (*biz.WebAppEndUser, error) {
	row, err := findWebAppEndUser(ctx, r.client.DifyEndUser, params)
	if err == nil {
		return webAppEndUserFromRow(row)
	}
	if !difyent.IsNotFound(err) {
		return nil, fmt.Errorf("get webapp end user by type: %w", err)
	}

	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin webapp end user transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.DifyApp.Query().
		Where(
			difyapp.ID(params.AppID),
			difyapp.TenantID(params.TenantID),
			predicate.DifyApp(lockSelector),
		).
		Select(difyapp.FieldID).
		Only(ctx)
	if err != nil {
		return nil, fmt.Errorf("lock webapp app: %w", err)
	}

	row, err = findWebAppEndUser(ctx, tx.DifyEndUser, params)
	if difyent.IsNotFound(err) {
		row, err = tx.DifyEndUser.Create().
			SetTenantID(params.TenantID.String()).
			SetName("").
			SetAppID(params.AppID.String()).
			SetType(string(params.Type)).
			SetSessionID(params.UserID).
			SetIsAnonymous(params.IsAnonymous).
			Save(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("get or create webapp end user: %w", err)
	}

	endUser, err := webAppEndUserFromRow(row)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit webapp end user transaction: %w", err)
	}
	return endUser, nil
}

func findWebAppEndUser(
	ctx context.Context,
	endUsers *difyent.DifyEndUserClient,
	params biz.GetOrCreateEndUserByTypeParams,
) (*difyent.DifyEndUser, error) {
	return endUsers.Query().
		Where(
			difyenduser.TenantID(params.TenantID.String()),
			difyenduser.AppID(params.AppID.String()),
			difyenduser.Type(string(params.Type)),
			difyenduser.SessionID(params.UserID),
		).
		Order(difyent.Asc(difyenduser.FieldCreatedAt), difyent.Asc(difyenduser.FieldID)).
		First(ctx)
}

func webAppEndUserFromRow(row *difyent.DifyEndUser) (*biz.WebAppEndUser, error) {
	tenantID, err := uuid.Parse(row.TenantID)
	if err != nil {
		return nil, fmt.Errorf("parse webapp end user tenant id: %w", err)
	}
	appID, err := uuid.Parse(row.AppID)
	if err != nil {
		return nil, fmt.Errorf("parse webapp end user app id: %w", err)
	}
	return &biz.WebAppEndUser{
		ID:          row.ID,
		TenantID:    tenantID,
		AppID:       appID,
		Type:        biz.EndUserType(row.Type),
		SessionID:   row.SessionID,
		IsAnonymous: row.IsAnonymous,
	}, nil
}

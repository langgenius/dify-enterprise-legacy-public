package oauthtoken

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyoauthaccesstoken"
)

type Repo interface {
	// FindByTokenHash returns the live row for this hex sha256 token hash, or
	// (nil, nil) when no row matches (unknown token OR row revoked).
	FindByTokenHash(ctx context.Context, tokenHash string) (*AccessToken, error)

	// HardExpire performs an idempotent CAS:
	//   UPDATE oauth_access_tokens
	//   SET revoked_at = NOW(), token_hash = NULL
	//   WHERE id = :id AND revoked_at IS NULL.
	// Returns flipped=true when this call did the update, false when another
	// worker already did.
	HardExpire(ctx context.Context, id uuid.UUID) (flipped bool, err error)
}

type repo struct {
	difyClient *dify_ent.Client
	logger     *slog.Logger
}

func NewRepo(difyClient data.DifyClient, logger *slog.Logger) Repo {
	return &repo{difyClient: difyClient, logger: logger}
}

func (r *repo) FindByTokenHash(ctx context.Context, tokenHash string) (*AccessToken, error) {
	row, err := r.difyClient.DifyOAuthAccessToken.Query().
		Where(
			difyoauthaccesstoken.TokenHash(tokenHash),
			difyoauthaccesstoken.RevokedAtIsNil(),
		).
		Only(ctx)
	if err != nil {
		if dify_ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	out := &AccessToken{
		ID:           row.ID,
		SubjectEmail: row.SubjectEmail,
		Prefix:       row.Prefix,
		ExpiresAt:    row.ExpiresAt,
	}
	if row.SubjectIssuer != nil {
		out.SubjectIssuer = *row.SubjectIssuer
	}
	if row.AccountID != nil {
		acc := *row.AccountID
		out.AccountID = &acc
	}
	return out, nil
}

func (r *repo) HardExpire(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := r.difyClient.DifyOAuthAccessToken.Update().
		Where(
			difyoauthaccesstoken.ID(id),
			difyoauthaccesstoken.RevokedAtIsNil(),
		).
		SetRevokedAt(time.Now().UTC()).
		ClearTokenHash().
		Save(ctx)
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

package loadbalancing

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/loadbalancingmodelconfig"
	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
	pcerrors "github.com/langgenius/dify-enterprise/pkg/plugin-credential/errors"
	"github.com/pkg/errors"
)

type Repo interface {
	UpdateSnapshotByCredentialID(ctx context.Context, credentialID string, sourceType dify.CredentialSourceType, encryptedConfig, name string) (int, error)
	DeleteByCredentialIDs(ctx context.Context, credentialIDs []string, sourceType dify.CredentialSourceType) (int, error)
}

type repo struct {
	difyClient *dify_ent.Client
	logger     *slog.Logger
}

func NewRepo(difyClient data.DifyClient, logger *slog.Logger) Repo {
	return &repo{difyClient: difyClient, logger: logger}
}

func (r *repo) UpdateSnapshotByCredentialID(ctx context.Context, credentialID string, sourceType dify.CredentialSourceType, encryptedConfig, name string) (int, error) {
	uid, err := uuid.Parse(credentialID)
	if err != nil {
		return 0, pcerrors.ErrInvalidID
	}
	n, err := r.difyClient.LoadBalancingModelConfig.Update().
		Where(
			loadbalancingmodelconfig.CredentialID(uid),
			loadbalancingmodelconfig.CredentialSourceType(string(sourceType)),
		).
		SetEncryptedConfig(encryptedConfig).
		SetName(name).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "failed to propagate credential snapshot to load_balancing_model_configs")
	}
	return n, nil
}

func (r *repo) DeleteByCredentialIDs(ctx context.Context, credentialIDs []string, sourceType dify.CredentialSourceType) (int, error) {
	if len(credentialIDs) == 0 {
		return 0, nil
	}
	uids := make([]uuid.UUID, 0, len(credentialIDs))
	for _, id := range credentialIDs {
		uid, err := uuid.Parse(id)
		if err != nil {
			return 0, pcerrors.ErrInvalidID
		}
		uids = append(uids, uid)
	}
	n, err := r.difyClient.LoadBalancingModelConfig.Delete().
		Where(
			loadbalancingmodelconfig.CredentialIDIn(uids...),
			loadbalancingmodelconfig.CredentialSourceType(string(sourceType)),
		).
		Exec(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete dependent load_balancing_model_configs")
	}
	return n, nil
}

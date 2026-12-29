package sysconf

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/systemsettings"
)

const (
	RETRY_TIMES    = 3
	RETRY_INTERVAL = 20
)

type SysConfigRepo interface {
	data.TransactionalRepository[SysConfigRepo]
	FindByKey(ctx context.Context, key string) (string, error)
	DeleteByKey(ctx context.Context, key string) error
	// SetValue updates the value if exists, otherwise creates a new one
	SetValue(ctx context.Context, key string, value string, userID string) error
	GetLastUpdateAt(ctx context.Context, key string) (time.Time, error)

	IsUniqueForTest(ctx context.Context, key string) (bool, error)
}

type sysConfigRepo struct {
	client *ent.Client
	tx     *ent.Tx
}

// Begin implements SysConfigRepo.
func (s *sysConfigRepo) Begin(ctx context.Context) (data.TransactionalRepository[SysConfigRepo], error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	return &sysConfigRepo{
		client: tx.Client(),
		tx:     tx,
	}, nil
}

// GetTx implements SysConfigRepo.
func (s *sysConfigRepo) GetTx() data.Transaction {
	return s.tx
}

// Unwrap implements SysConfigRepo.
func (s *sysConfigRepo) Unwrap() SysConfigRepo {
	return s
}

func (s *sysConfigRepo) DeleteByKey(ctx context.Context, key string) error {
	_, err := s.client.SystemSettings.Delete().Where(systemsettings.Key(key)).Exec(ctx)
	return err
}

func (s *sysConfigRepo) FindByKey(ctx context.Context, key string) (string, error) {
	settings, err := s.client.SystemSettings.Query().Where(systemsettings.Key(key)).First(ctx)
	if err != nil {
		return "", err
	}
	return settings.Value, nil
}

func (s *sysConfigRepo) SetValue(ctx context.Context, key string, value string, userID string) error {
	var err error
	for range RETRY_TIMES {
		err = s.doSetValue(ctx, key, value, userID)
		if err != nil {
			// sqlite may lock table
			if strings.Contains(err.Error(), "locked") {
				time.Sleep(RETRY_INTERVAL * time.Millisecond)
				continue
			} else {
				break
			}
		} else {
			break
		}
	}
	return err
}

func (s *sysConfigRepo) doSetValue(ctx context.Context, key string, value string, userID string) error {
	// delete-and-create to ensure uniqueness using txn

	_, err := s.client.SystemSettings.Delete().Where(systemsettings.Key(key)).Exec(ctx)
	if err != nil {
		return err
	}
	_, err = s.client.SystemSettings.Create().
		SetKey(key).
		SetValue(value).
		SetLastUpdatedBy(uuid.MustParse(userID)).
		SetCreatedAt(time.Now().UTC()).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	return err
}

func (s *sysConfigRepo) GetLastUpdateAt(ctx context.Context, key string) (time.Time, error) {
	settings, err := s.client.SystemSettings.Query().Where(systemsettings.Key(key)).First(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return settings.UpdatedAt, nil
}

func (s *sysConfigRepo) IsUniqueForTest(ctx context.Context, key string) (bool, error) {
	settings, err := s.client.SystemSettings.Query().Where(systemsettings.Key(key)).All(ctx)
	if err != nil {
		return false, err
	}
	return len(settings) == 1, nil
}

func NewSysConfigRepo(client data.EnterpriseClient) SysConfigRepo {
	return &sysConfigRepo{
		client: client,
	}
}

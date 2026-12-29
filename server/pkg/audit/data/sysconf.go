package data

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/audit/ent/systemsettings"
)

type sysConfigRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewSysConfigRepo(data *Data, logger *slog.Logger) biz.SysConfigRepo {
	return &sysConfigRepo{
		data:   data,
		logger: logger,
	}
}

func (s *sysConfigRepo) LastUpdateAt(ctx context.Context, key string) (time.Time, error) {
	d, err := s.data.client.SystemSettings.Query().Where(systemsettings.Key(key)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	return d.UpdatedAt.UTC(), nil
}

func (s *sysConfigRepo) findByKey(ctx context.Context, key string) (*biz.RawValue, error) {
	d, err := s.data.client.SystemSettings.Query().Where(systemsettings.Key(key)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.RawValue{
		Data: []byte(d.Value),
		ID:   d.ID.String(),
	}, nil
}

func (s *sysConfigRepo) exist(ctx context.Context, key string) (bool, error) {
	_, err := s.data.client.SystemSettings.Query().Where(systemsettings.Key(key)).First(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil
		}
	}
	return true, err
}

func (s *sysConfigRepo) CreateKV(ctx context.Context, key string, value string) (string, error) {
	_, err := s.data.client.SystemSettings.Create().
		SetKey(key).
		SetValue(value).
		Save(ctx)
	if err != nil {
		return "", err
	}
	return value, nil
}

func (s *sysConfigRepo) deleteByKey(ctx context.Context, key string) error {
	_, err := s.data.client.SystemSettings.Delete().Where(systemsettings.Key(key)).Exec(ctx)
	return err
}

func (s *sysConfigRepo) updateRaw(ctx context.Context, key string, value []byte) error {
	ok, err := s.exist(ctx, key)
	if err != nil {
		return err
	}
	if ok {
		err = s.data.client.SystemSettings.Update().
			Where(systemsettings.Key(key)).
			SetValue(string(value)).
			Exec(ctx)
		return err

	}
	_, err = s.data.client.SystemSettings.Create().
		SetKey(key).
		SetValue(string(value)).
		Save(ctx)
	if err != nil {
		return err
	}
	return nil
}

func (s *sysConfigRepo) GetOssGatekeeperTime(ctx context.Context) (time.Time, error) {
	config, err := s.findByKey(ctx, biz.AUDIT_LOG_OSS_GATEKEEPER_KEY)
	if err != nil {
		if data.IsNotFound(err) { // solidification not applied yet
			return time.Time{}, nil
		}
		return time.Time{}, err
	}

	// parse the time from the config value
	var gatekeeperTime time.Time
	if len(config.Data) > 0 {
		gatekeeperTime, err = time.Parse(time.RFC3339, string(config.Data))
		if err != nil {
			return time.Time{}, err
		}
	} else {
		return time.Time{}, nil // no gatekeeper time set
	}

	return gatekeeperTime.UTC(), nil
}

func (s *sysConfigRepo) SetOssGatekeeperTime(ctx context.Context, gatekeeperTime time.Time) error {
	if gatekeeperTime.IsZero() {
		return s.deleteByKey(ctx, biz.AUDIT_LOG_OSS_GATEKEEPER_KEY)
	}

	value := gatekeeperTime.UTC().Format(time.RFC3339)
	err := s.updateRaw(ctx, biz.AUDIT_LOG_OSS_GATEKEEPER_KEY, []byte(value))
	return err
}

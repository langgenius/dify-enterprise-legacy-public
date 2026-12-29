package biz

import (
	"context"
	"log/slog"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
)

type SysConfigRepo interface {
	GetOssGatekeeperTime(ctx context.Context) (time.Time, error)
	SetOssGatekeeperTime(ctx context.Context, gatekeeperTime time.Time) error
}

type RawValue struct {
	Data []byte
	ID   string
}

type SysConfigUsecase struct {
	repo   SysConfigRepo
	logger *slog.Logger
}

const (
	AUDIT_LOG_OSS_GATEKEEPER_KEY = "AUDIT_LOG_OSS_GATEKEEPER"
	AUDIT_LOG_MQ_GATEKEEPER_KEY  = "AUDIT_LOG_MQ_GATEKEEPER"
)

func NewSysConfigUsecase(repo SysConfigRepo, c *conf.Server, logger *slog.Logger) *SysConfigUsecase {
	return &SysConfigUsecase{
		repo:   repo,
		logger: logger,
	}
}

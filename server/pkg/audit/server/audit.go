package server

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
)

type AuditLogServer struct {
	ctx    context.Context
	cancel context.CancelFunc
	ac     *biz.AuditLogUsecase
}

func NewAuditServer(ac *biz.AuditLogUsecase) *AuditLogServer {
	ctx, cancel := context.WithCancel(context.Background())
	return &AuditLogServer{
		ac:     ac,
		ctx:    ctx,
		cancel: cancel,
	}
}

func (s *AuditLogServer) Start(ctx context.Context) error {
	if err := s.ac.Run(ctx); err != nil {
		return err
	}
	return nil
}

func (s *AuditLogServer) Stop(ctx context.Context) error {
	s.cancel()
	return nil
}

package server

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type WorkspaceServer struct {
	uc     *biz.WorkspaceUsecase
	ctx    context.Context
	cancel context.CancelFunc
}

func NewWorkspaceServer(uc *biz.WorkspaceUsecase) *WorkspaceServer {
	ctx, cancel := context.WithCancel(context.Background())
	return &WorkspaceServer{
		uc:     uc,
		ctx:    ctx,
		cancel: cancel,
	}
}

func (s *WorkspaceServer) Start(ctx context.Context) error {
	go s.uc.Run(s.ctx)
	return nil
}

func (s *WorkspaceServer) Stop(ctx context.Context) error {
	s.cancel()
	return nil
}

package server

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/membersync"
	rgruntime "github.com/langgenius/dify-enterprise/pkg/resource-group/runtime"
)

type SyncServer struct {
	ctx              context.Context
	cancel           context.CancelFunc
	memberSyncWorker *membersync.MemberSyncWorker
	rgStateWorker    *rgruntime.StateWorker
}

func NewSyncServer(memberSyncWorker *membersync.MemberSyncWorker, rgStateWorker *rgruntime.StateWorker) *SyncServer {
	ctx, cancel := context.WithCancel(context.Background())
	return &SyncServer{
		ctx:              ctx,
		cancel:           cancel,
		memberSyncWorker: memberSyncWorker,
		rgStateWorker:    rgStateWorker,
	}
}

func (s *SyncServer) Start(ctx context.Context) error {
	if err := s.memberSyncWorker.Start(s.ctx); err != nil {
		return err
	}
	if err := s.rgStateWorker.Start(s.ctx); err != nil {
		return err
	}
	return nil
}

func (s *SyncServer) Stop(ctx context.Context) error {
	s.cancel()
	return nil
}

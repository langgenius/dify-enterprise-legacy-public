package service

import (
	"context"

	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway/v1"
)

func (s *SandboxService) CreateHomeSnapshot(ctx context.Context, req *v1.CreateHomeSnapshotRequest) (*v1.CreateHomeSnapshotReply, error) {
	ref, err := biz.NewSnapshotRef(req.TenantId, req.AgentId, req.HomeSnapshotId)
	if err != nil {
		return nil, err
	}
	snapshotRef, err := s.snapshots.Save(ctx, req.SandboxId, ref)
	if err != nil {
		return nil, err
	}
	return &v1.CreateHomeSnapshotReply{SnapshotRef: snapshotRef}, nil
}

func (s *SandboxService) DeleteHomeSnapshot(ctx context.Context, req *v1.DeleteHomeSnapshotRequest) (*emptypb.Empty, error) {
	if err := s.snapshots.Delete(ctx, req.SnapshotRef); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

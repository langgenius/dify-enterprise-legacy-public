package service

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway/v1"
)

// SandboxService implements the control-plane gRPC/HTTP service.
type SandboxService struct {
	v1.UnimplementedSandboxServiceServer
	uc        sandboxLifecycle
	snapshots *biz.HomeSnapshotUsecase
	logger    *slog.Logger
}

func NewSandboxService(uc *biz.SandboxUsecase, snapshots *biz.HomeSnapshotUsecase, logger *slog.Logger) *SandboxService {
	return &SandboxService{uc: uc, snapshots: snapshots, logger: logger}
}

func toProtoSandboxInfo(info *biz.SandboxInfo) *v1.SandboxInfo {
	return &v1.SandboxInfo{
		SandboxId:   info.ID,
		Status:      info.Status,
		SandboxName: info.SandboxName,
		WarmPool:    info.WarmPool,
		PodIps:      info.PodIPs,
		TenantId:    info.TenantID,
		Template:    info.Template,
	}
}

func (s *SandboxService) CreateSandbox(ctx context.Context, req *v1.CreateSandboxRequest) (*v1.CreateSandboxReply, error) {
	var archiveKey string
	if req.HomeSnapshotRef != "" {
		ref, err := biz.ParseSnapshotRef(req.HomeSnapshotRef)
		if err != nil {
			return nil, err
		}
		if ref.TenantID != req.TenantId {
			return nil, biz.ErrSnapshotRefInvalid("snapshot ref does not belong to the requesting tenant")
		}
		archiveKey, err = s.snapshots.ResolveArchive(ref)
		if err != nil {
			return nil, err
		}
	}

	info, err := s.uc.CreateSandbox(ctx, req.TenantId, req.Template, nil)
	if err != nil {
		return nil, err
	}

	if archiveKey != "" {
		if err := s.snapshots.Restore(ctx, info.ID, archiveKey); err != nil {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			if delErr := s.uc.DeleteSandbox(cleanupCtx, info.ID); delErr != nil {
				s.logger.Warn("failed to delete sandbox after restore failure",
					"sandbox_id", info.ID, "error", delErr)
			}
			return nil, err
		}
	}
	return &v1.CreateSandboxReply{SandboxId: info.ID, Status: info.Status}, nil
}

func (s *SandboxService) DeleteSandbox(ctx context.Context, req *v1.DeleteSandboxRequest) (*emptypb.Empty, error) {
	if err := s.uc.DeleteSandbox(ctx, req.SandboxId); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

func (s *SandboxService) GetSandbox(ctx context.Context, req *v1.GetSandboxRequest) (*v1.GetSandboxReply, error) {
	info, err := s.uc.GetSandbox(ctx, req.SandboxId)
	if err != nil {
		return nil, err
	}
	return &v1.GetSandboxReply{
		Sandbox: toProtoSandboxInfo(info),
	}, nil
}

func (s *SandboxService) ListSandboxes(ctx context.Context, req *v1.ListSandboxesRequest) (*v1.ListSandboxesReply, error) {
	infos, err := s.uc.ListSandboxes(ctx, biz.ListSandboxesOptions{
		IncludeSuspended: req.GetIncludeSuspended(),
		TenantID:         req.GetTenantId(),
	})
	if err != nil {
		return nil, err
	}
	sandboxes := make([]*v1.SandboxInfo, 0, len(infos))
	for _, info := range infos {
		sandboxes = append(sandboxes, toProtoSandboxInfo(info))
	}
	return &v1.ListSandboxesReply{Sandboxes: sandboxes}, nil
}

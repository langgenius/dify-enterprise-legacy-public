package service

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func convertBizWorkspaceToPb(w *biz.AdminWorkspace) *pb.Workspace {
	var owner *pb.Owner
	if w.OwnerID != "" {
		owner = &pb.Owner{
			Id:    w.OwnerID,
			Email: w.OwnerEmail,
			Name:  w.OwnerName,
		}
	}
	return &pb.Workspace{
		Id:        w.ID,
		Name:      w.Name,
		Status:    w.Status,
		CreatedAt: timestamppb.New(w.CreatedAt),
		UpdatedAt: timestamppb.New(w.UpdatedAt),
		Owner:     owner,
	}
}

type AdminWorkspaceService struct {
	pb.UnimplementedWorkspaceServiceServer
	uc    *biz.AdminWorkspaceUsecase
	licUc *biz.LicenseUsecase
}

func NewAdminWorkspaceService(uc *biz.AdminWorkspaceUsecase, licUc *biz.LicenseUsecase) *AdminWorkspaceService {
	return &AdminWorkspaceService{uc: uc, licUc: licUc}
}

func (s *AdminWorkspaceService) GetWorkspace(ctx context.Context, req *pb.GetWorkspaceReq) (*pb.Workspace, error) {
	ws, err := s.uc.Get(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}
	return convertBizWorkspaceToPb(ws), nil
}

func (s *AdminWorkspaceService) CreateWorkspace(ctx context.Context, req *pb.CreateWorkspaceReq) (*pb.Workspace, error) {
	// check if limit is reached
	workspaceAllowance, err := s.licUc.GetWorkspaceQuota(ctx)
	if err != nil {
		return nil, err
	}
	if !workspaceAllowance.IsAllowed() {
		return nil, errors2.ErrorWorkspaceCreationLimitExceeded
	}

	ws, err := s.uc.Create(ctx, &biz.AdminWorkspace{
		Name: req.Name,
	}, req.OwnerEmail)
	if err != nil {
		return nil, err
	}
	return convertBizWorkspaceToPb(ws), nil
}

func (s *AdminWorkspaceService) UpdateWorkspace(ctx context.Context, req *pb.UpdateWorkspaceReq) (*pb.Workspace, error) {
	ws, err := s.uc.Update(ctx, &biz.AdminWorkspace{
		ID:     req.WorkspaceId,
		Name:   req.Name,
		Status: req.Status,
	})
	if err != nil {
		return nil, err
	}
	return convertBizWorkspaceToPb(ws), nil
}

func (s *AdminWorkspaceService) DeleteWorkspace(ctx context.Context, req *pb.DeleteWorkspaceReq) (*emptypb.Empty, error) {
	if err := s.uc.Delete(ctx, req.WorkspaceId); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, errors.New(204, "Member deleted successfully", "")
}

func (s *AdminWorkspaceService) ListWorkspaces(ctx context.Context, req *pb.ListWorkspacesReq) (*pb.ListWorkspacesReply, error) {
	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	selector := &biz.Selector{
		Name:   req.Name,
		Status: req.Status,
	}
	opt := biz.NewListOption(
		pagination.PageOption{
			PageNumber:    page,
			ResultPerPage: limit,
		},
		selector,
	)
	items, total, err := s.uc.ListAll(ctx, opt)
	if err != nil {
		return nil, err
	}
	data := make([]*pb.Workspace, 0, len(items))
	for _, w := range items {
		data = append(data, convertBizWorkspaceToPb(w))
	}
	hasMore := int32(page*limit) < total
	return &pb.ListWorkspacesReply{
		Data:    data,
		HasMore: hasMore,
		Limit:   limit,
		Total:   total,
		Page:    page,
	}, nil
}

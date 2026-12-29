package service

import (
	"context"
	"log/slog"

	"github.com/go-kratos/kratos/v3/errors"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type AdminGroupService struct {
	v1.UnimplementedGroupServiceServer
	guc    *biz.AdminGroupUsecase
	logger *slog.Logger
}

// var _ v1.GroupServiceHTTPServer = &AdminGroupService{}

func NewAdminGroupService(guc *biz.AdminGroupUsecase, logger *slog.Logger) *AdminGroupService {
	return &AdminGroupService{
		guc:    guc,
		logger: logger,
	}
}

func convertGroupToAPIV1(g *biz.AdminGroup) *v1.Group {
	return &v1.Group{
		Id:        g.ID,
		Name:      g.Name,
		CreatedAt: timestamppb.New(g.CreatedAt),
		UpdatedAt: timestamppb.New(g.UpdatedAt),
	}
}

func (s *AdminGroupService) CreateGroup(ctx context.Context, req *v1.CreateGroupReq) (*v1.Group, error) {
	g, err := s.guc.Create(ctx, req.Name)
	if err != nil {
		return nil, err
	}
	return convertGroupToAPIV1(g), nil

}

func (s *AdminGroupService) GetGroup(ctx context.Context, req *v1.GetGroupReq) (*v1.Group, error) {
	g, err := s.guc.Get(ctx, req.GroupId)
	if err != nil {
		return nil, err
	}
	return convertGroupToAPIV1(g), nil
}

func (s *AdminGroupService) UpdateGroup(ctx context.Context, req *v1.UpdateGroupReq) (*v1.Group, error) {
	g, err := s.guc.Update(ctx, &biz.AdminGroup{
		ID:   req.GroupId,
		Name: req.Name,
	})
	if err != nil {
		return nil, err
	}
	return convertGroupToAPIV1(g), nil
}

func (s *AdminGroupService) ListGroups(ctx context.Context, req *v1.ListGroupsReq) (*v1.ListGroupsRes, error) {
	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	selector := &biz.Selector{
		GroupName: req.Name,
	}
	opt := biz.NewListOption(
		pagination.PageOption{
			PageNumber:    page,
			ResultPerPage: limit,
		},
		selector,
	)

	groups, total, err := s.guc.List(ctx, opt)
	if err != nil {
		return nil, err
	}

	data := make([]*v1.Group, 0, len(groups))
	for _, g := range groups {
		data = append(data, convertGroupToAPIV1(g))
	}

	hasMore := page*limit < int32(total)

	return &v1.ListGroupsRes{
		Data:    data,
		HasMore: hasMore,
		Limit:   limit,
		Total:   int32(total),
		Page:    page,
	}, nil
}

func (s *AdminGroupService) DeleteGroup(ctx context.Context, req *v1.DeleteGroupReq) (*emptypb.Empty, error) {
	err := s.guc.Delete(ctx, req.GroupId)
	if err != nil {
		return &emptypb.Empty{}, err
	}
	return &emptypb.Empty{}, errors.New(204, "Group deleted successfully", "")
}

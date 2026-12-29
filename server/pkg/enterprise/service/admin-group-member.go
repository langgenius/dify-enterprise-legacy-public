package service

import (
	"context"
	"log/slog"

	"github.com/go-kratos/kratos/v3/errors"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"google.golang.org/protobuf/types/known/emptypb"
)

type AdminGroupMemberService struct {
	v1.UnimplementedGroupMemberServiceServer
	gmuc   *biz.AdminGroupMemberUsecase
	logger *slog.Logger
}

func NewAdminGroupMemberService(gmuc *biz.AdminGroupMemberUsecase, logger *slog.Logger) *AdminGroupMemberService {
	return &AdminGroupMemberService{
		gmuc:   gmuc,
		logger: logger,
	}
}

func convertGroupMemberToAPIV1(gm biz.AdminGroupMember) *v1.GroupMember {
	return &v1.GroupMember{
		GroupId:  gm.GroupID,
		MemberId: gm.MemberID,
	}
}

func (a AdminGroupMemberService) AddGroupMember(ctx context.Context, req *v1.AddGroupMemberReq) (*v1.GroupMember, error) {
	gm, err := a.gmuc.Add(ctx, req.GroupId, req.MemberId)
	if err != nil {
		return nil, err
	}
	return convertGroupMemberToAPIV1(gm), nil
}

func (a AdminGroupMemberService) DeleteGroupMember(ctx context.Context, req *v1.DeleteGroupMemberReq) (*emptypb.Empty, error) {
	err := a.gmuc.Delete(ctx, req.GroupId, req.MemberId)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, errors.New(204, "Group member deleted successfully", "")
}

func (a AdminGroupMemberService) ListGroupMembers(ctx context.Context, req *v1.ListGroupMembersReq) (*v1.ListGroupMembersRes, error) {

	selector := &biz.Selector{
		GroupID: req.GroupId,
	}
	opt := biz.NewListOption(
		pagination.PageOption{
			PageNumber:    req.Page,
			ResultPerPage: req.Limit,
		},
		selector,
	)

	gms, total, err := a.gmuc.List(ctx, opt)
	if err != nil {
		return nil, err
	}

	data := make([]*v1.GroupMember, 0, len(gms))
	for _, gm := range gms {
		data = append(data, convertGroupMemberToAPIV1(gm))
	}

	hasMore := req.Page*req.Limit < int32(total)

	return &v1.ListGroupMembersRes{
		Data:    data,
		HasMore: hasMore,
		Limit:   req.Limit,
		Total:   int32(total),
		Page:    req.Page,
	}, nil
}

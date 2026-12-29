package service

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/util/textguard"
	"google.golang.org/protobuf/types/known/emptypb"
)

func convertBizAdminMemberToPb(v *biz.AdminMember) *pb.Member {
	return &pb.Member{
		Id:                v.ID,
		Name:              v.Name,
		Email:             v.Email,
		Status:            v.Status,
		InterfaceLanguage: v.InterfaceLanguage,
		Timezone:          v.Timezone,
		LastLoginAt:       util.TimestampOrNil(v.LastLoginAt),
		LastLoginIp:       v.LastLoginIp,
		LastActiveAt:      util.TimestampOrNil(v.LastActiveAt),
		InitializedAt:     util.TimestampOrNil(v.InitializedAt),
		CreatedAt:         util.TimestampOrNil(v.CreatedAt),
		UpdatedAt:         util.TimestampOrNil(v.UpdatedAt),
	}
}

type AdminMemberService struct {
	pb.UnimplementedMemberServiceServer
	uc *biz.AdminMemberUsecase
}

func NewAdminMemberService(uc *biz.AdminMemberUsecase) *AdminMemberService {
	return &AdminMemberService{uc: uc}
}

func (s *AdminMemberService) CreateMember(ctx context.Context, req *pb.CreateMemberReq) (*pb.Member, error) {
	name, email, err := validateMemberIdentity(req.Name, req.Email)
	if err != nil {
		return nil, err
	}
	ac := &biz.AdminMember{
		Name:              name,
		Email:             email,
		Password:          req.Password,
		InterfaceLanguage: req.InterfaceLanguage,
		Timezone:          req.Timezone,
	}
	newMember, err := s.uc.Create(ctx, ac)
	if err != nil {
		return nil, err
	}
	newMember.Status = "active"
	return convertBizAdminMemberToPb(newMember), nil
}

func (s *AdminMemberService) GetMember(ctx context.Context, req *pb.GetMemberReq) (*pb.Member, error) {
	member, err := s.uc.FindByID(ctx, req.MemberId)
	if err != nil {
		return nil, err
	}
	return convertBizAdminMemberToPb(member), nil
}

func (s *AdminMemberService) UpdateMember(ctx context.Context, req *pb.UpdateMemberReq) (*pb.Member, error) {
	name, email := req.Name, req.Email
	if name != "" {
		normalized, err := textguard.NormalizeName(name)
		if err != nil {
			return nil, errors2.NewInvalidRequestParameter("name: %v", err)
		}
		name = normalized
	}
	if email != "" {
		normalized, err := textguard.NormalizeEmail(email)
		if err != nil {
			return nil, errors2.NewInvalidRequestParameter("email: %v", err)
		}
		email = normalized
	}
	ac := &biz.AdminMember{
		ID:                req.MemberId,
		Name:              name,
		Email:             email,
		Status:            req.Status,
		InterfaceLanguage: req.InterfaceLanguage,
		Timezone:          req.Timezone,
		Password:          req.Password,
	}
	updated, err := s.uc.Update(ctx, ac)
	if err != nil {
		return nil, err
	}
	return convertBizAdminMemberToPb(updated), nil
}

func (s *AdminMemberService) DeleteMember(ctx context.Context, req *pb.DeleteMemberReq) (*emptypb.Empty, error) {
	if !s.uc.IsMemberDeletable(ctx, req.MemberId) {
		return nil, errors2.ErrorMemberIsOwner
	}
	if err := s.uc.Delete(ctx, req.MemberId); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, errors.New(204, "Member deleted successfully", "")
}

func (s *AdminMemberService) ListMembers(ctx context.Context, req *pb.ListMembersReq) (*pb.ListMembersReply, error) {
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
		Email:  req.Email,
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
	data := make([]*pb.Member, 0, len(items))
	for _, m := range items {
		data = append(data, convertBizAdminMemberToPb(m))
	}
	hasMore := int32(page*limit) < total
	return &pb.ListMembersReply{
		Data:    data,
		HasMore: hasMore,
		Limit:   limit,
		Total:   total,
		Page:    page,
	}, nil
}

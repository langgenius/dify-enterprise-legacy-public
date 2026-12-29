package service

import (
	"context"
	"log/slog"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	pb "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"google.golang.org/protobuf/types/known/emptypb"
)

func convertBizWorkspaceMemberToPb(m *biz.AdminWorkspaceMember) *pb.WorkspaceMember {
	result := &pb.WorkspaceMember{
		WorkspaceId:   m.WorkspaceID,
		MemberId:      m.MemberID,
		WorkspaceRole: strings.ToLower(m.WorkspaceRole),
	}
	if m.RBACRoleID != "" {
		result.RbacRoleId = new(m.RBACRoleID)
		result.RbacRoleName = new(m.RBACRoleName)
	}
	return result
}

type AdminWorkspaceMemberService struct {
	pb.UnimplementedWorkspaceMemberServiceServer
	uc     *biz.AdminWorkspaceMemberUsecase
	licUc  *biz.LicenseUsecase
	rbac   rbacclient.MemberRoleClient
	logger *slog.Logger
}

func NewAdminWorkspaceMemberService(uc *biz.AdminWorkspaceMemberUsecase, licUc *biz.LicenseUsecase, rbac rbacclient.MemberRoleClient, logger *slog.Logger) *AdminWorkspaceMemberService {
	return &AdminWorkspaceMemberService{uc: uc, licUc: licUc, rbac: rbac, logger: logger}
}

func (s *AdminWorkspaceMemberService) GetWorkspaceMember(ctx context.Context, req *pb.GetWorkspaceMemberReq) (*pb.WorkspaceMember, error) {
	member, err := s.uc.Get(ctx, req.WorkspaceId, req.MemberId)
	if err != nil {
		return nil, err
	}
	return convertBizWorkspaceMemberToPb(member), nil
}

func (s *AdminWorkspaceMemberService) ListWorkspaceMembers(ctx context.Context, req *pb.ListWorkspaceMembersReq) (*pb.ListWorkspaceMembersReply, error) {
	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	roleStr := ""
	if req.WorkspaceRole != "" {
		roleStr = strings.ToLower(req.WorkspaceRole)
	}
	selector := &biz.Selector{
		WorkspaceID: req.WorkspaceId,
		Role:        roleStr,
	}
	opt := biz.NewListOption(
		pagination.PageOption{
			PageNumber:    page,
			ResultPerPage: limit,
		},
		selector,
	)
	list, err := s.uc.List(ctx, opt)
	if err != nil {
		return nil, err
	}
	data := make([]*pb.WorkspaceMember, 0, len(list.Items))
	for _, m := range list.Items {
		data = append(data, convertBizWorkspaceMemberToPb(m))
	}
	hasMore := int32(page*limit) < list.Total
	return &pb.ListWorkspaceMembersReply{
		Data:    data,
		HasMore: hasMore,
		Limit:   limit,
		Total:   list.Total,
		Page:    page,
	}, nil
}

func validateWorkspaceRoleSelector(base string, name *string) error {
	if name == nil {
		if !biz.IsValidWorkspaceMemberRole(base) {
			return errors2.ErrorInvalidWorkspaceMemberRole
		}
		return nil
	}
	if base != "" || strings.TrimSpace(*name) == "" {
		return errors2.ErrorWorkspaceRoleSelector
	}
	return nil
}

func (s *AdminWorkspaceMemberService) AddWorkspaceMember(ctx context.Context, req *pb.AddWorkspaceMemberReq) (*pb.WorkspaceMember, error) {
	if err := validateWorkspaceRoleSelector(req.WorkspaceRole, req.RbacRoleName); err != nil {
		return nil, err
	}
	// Retrying an existing membership does not consume another seat.
	memberAllowance, err := s.licUc.GetWorkspaceMemberQuota(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}
	if !memberAllowance.IsAllowed() {
		if _, err := s.uc.Get(ctx, req.WorkspaceId, req.MemberId); err != nil {
			if errors2.ErrorWorkspaceMemberNotFound.Is(err) {
				return nil, errors2.ErrorWorkspaceMemberCreationLimitExceeded
			}
			return nil, err
		}
	}
	var member *biz.AdminWorkspaceMember
	if req.RbacRoleName != nil {
		member, err = s.uc.AddWithCustomRole(ctx, req.WorkspaceId, req.MemberId, strings.TrimSpace(req.GetRbacRoleName()))
	} else {
		member, err = s.uc.Add(ctx, req.WorkspaceId, req.MemberId, req.WorkspaceRole)
	}
	if err != nil {
		return nil, err
	}
	return convertBizWorkspaceMemberToPb(member), nil
}

func (s *AdminWorkspaceMemberService) UpdateWorkspaceMember(ctx context.Context, req *pb.UpdateWorkspaceMemberReq) (*pb.WorkspaceMember, error) {
	if err := validateWorkspaceRoleSelector(req.WorkspaceRole, req.RbacRoleName); err != nil {
		return nil, err
	}
	var member *biz.AdminWorkspaceMember
	var err error
	if req.RbacRoleName != nil {
		member, err = s.uc.UpdateWithCustomRole(ctx, req.WorkspaceId, req.MemberId, strings.TrimSpace(req.GetRbacRoleName()))
	} else {
		member, err = s.uc.Update(ctx, req.WorkspaceId, req.MemberId, req.WorkspaceRole)
	}
	if err != nil {
		return nil, err
	}
	return convertBizWorkspaceMemberToPb(member), nil
}

func (s *AdminWorkspaceMemberService) TransferWorkspaceOwnership(ctx context.Context, req *pb.TransferWorkspaceOwnershipReq) (*pb.TransferWorkspaceOwnershipReply, error) {
	transfer, err := s.uc.TransferOwnership(ctx, req.WorkspaceId, req.FromMemberId, req.ToMemberId, req.FromNewRole)
	if err != nil {
		return nil, err
	}
	return &pb.TransferWorkspaceOwnershipReply{
		PreviousOwner: convertBizWorkspaceMemberToPb(transfer.PreviousOwner),
		NewOwner:      convertBizWorkspaceMemberToPb(transfer.NewOwner),
	}, nil
}

func (s *AdminWorkspaceMemberService) DeleteWorkspaceMember(ctx context.Context, req *pb.DeleteWorkspaceMemberReq) (*emptypb.Empty, error) {
	if err := s.uc.Delete(ctx, req.WorkspaceId, req.MemberId); err != nil {
		return nil, err
	}

	if s.rbac != nil {
		if err := s.rbac.DeleteMemberBindings(ctx, req.WorkspaceId, "", req.MemberId); err != nil {
			s.logger.Warn("rbac binding cleanup failed for deleted workspace member",
				"workspace_id", req.WorkspaceId, "member_id", req.MemberId, "error", err)
		}
	}

	return &emptypb.Empty{}, errors.New(204, "Member deleted successfully", "")
}

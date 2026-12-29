package service

import (
	"context"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type WorkspaceService struct {
	v1.UnimplementedEnterpriseWorkspaceServer
	uc        *biz.WorkspaceUsecase
	licUc     *biz.LicenseUsecase
	defaultUc *biz.DefaultWorkspaceUsecase
}

func NewWorkspaceService(uc *biz.WorkspaceUsecase, licUc *biz.LicenseUsecase, defaultUc *biz.DefaultWorkspaceUsecase) *WorkspaceService {
	return &WorkspaceService{
		uc:        uc,
		licUc:     licUc,
		defaultUc: defaultUc,
	}
}

func convertBizWorkspaceListToV1(wl workspace.WorkspaceList) []*v1.Workspace {
	res := []*v1.Workspace{}
	for _, v := range wl.Items {
		res = append(res, &v1.Workspace{
			Id:        v.ID,
			Name:      v.Name,
			Status:    v.Status,
			CreatedAt: timestamppb.New(v.CreatedAt),
			Owner: func() *v1.Account {
				if v.Owner == nil {
					return nil
				}
				return &v1.Account{
					Id:    v.Owner.ID,
					Email: v.Owner.Email,
					Name:  v.Owner.Name,
				}
			}(),
		})
	}
	return res
}
func (w *WorkspaceService) ListWorkSpaces(ctx context.Context, req *v1.ListWorkSpacesReq) (*v1.ListWorkspacesReply, error) {
	wl, pagination, err := w.uc.List(ctx, workspace.NewListOption(
		pagination.PageOption{
			PageNumber:    req.PageNumber,
			ResultPerPage: req.ResultsPerPage,
			Reverse:       req.Reverse,
		},
		&workspace.Selector{
			Name:        req.Name,
			Status:      req.Status,
			WorkspaceID: req.WorkspaceId,
		},
	))
	if err != nil {
		return nil, err
	}
	return &v1.ListWorkspacesReply{
		Data: convertBizWorkspaceListToV1(wl),
		Pagination: &commonpb.Pagination{
			TotalCount:  pagination.TotalCount,
			TotalPages:  pagination.TotalPages,
			PerPage:     pagination.PerPage,
			CurrentPage: pagination.CurrentPage,
		},
	}, nil
}

func (w *WorkspaceService) GetWorkspace(ctx context.Context, req *v1.GetWorkspaceReq) (*v1.GetWorkspaceReply, error) {
	ws, err := w.uc.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.GetWorkspaceReply{
		Workspace: func() *v1.Workspace {
			workspace := &v1.Workspace{
				Id:        ws.ID,
				Name:      ws.Name,
				Status:    ws.Status,
				CreatedAt: timestamppb.New(ws.CreatedAt),
			}
			if ws.Owner != nil {
				workspace.Owner = &v1.Account{
					Email: ws.Owner.Email,
					Id:    ws.Owner.ID,
					Name:  ws.Owner.Name,
				}
			} else {
				workspace.Owner = &v1.Account{
					Email: "",
					Id:    "",
					Name:  "",
				}
			}
			return workspace
		}(),
	}, nil
}

func (w *WorkspaceService) CreateWorkspace(ctx context.Context, req *v1.CreateWorkspaceReq) (*v1.CreateWorkspaceReply, error) {
	// check if limit is reached
	workspaceAllowance, err := w.licUc.GetWorkspaceQuota(ctx)
	if err != nil {
		return nil, err
	}
	if !workspaceAllowance.IsAllowed() {
		return nil, errors.ErrorWorkspaceCreationLimitExceeded
	}

	ws, err := w.uc.Create(ctx, biz.WorkspaceMeta{
		Name:   req.Name,
		Email:  req.Email,
		Status: req.Status,
	})
	if err != nil {
		return nil, err
	}
	workspace := &v1.Workspace{
		Id:        ws.ID,
		Name:      ws.Name,
		Status:    ws.Status,
		CreatedAt: timestamppb.New(ws.CreatedAt),
	}
	if ws.Owner != nil {
		workspace.Owner = &v1.Account{
			Email: ws.Owner.Email,
			Id:    ws.Owner.ID,
			Name:  ws.Owner.Name,
		}
	}
	return &v1.CreateWorkspaceReply{
		Workspace: workspace,
	}, nil
}

func (w *WorkspaceService) UpdateWorkspace(ctx context.Context, req *v1.UpdateWorkspaceReq) (*v1.UpdateWorkspaceReply, error) {
	err := w.uc.Update(ctx, &workspace.Workspace{
		ID:     req.Id,
		Name:   req.Name,
		Status: req.Status,
	})
	if err != nil {
		return nil, err
	}
	return &v1.UpdateWorkspaceReply{
		Workspace: &v1.Workspace{
			Id:     req.Id,
			Name:   req.Name,
			Status: req.Status,
		},
	}, nil
}

func (w *WorkspaceService) DeleteWorkspace(ctx context.Context, req *v1.DeleteWorkspaceReq) (*v1.DeleteWorkspaceReply, error) {
	_, err := w.uc.Delete(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.DeleteWorkspaceReply{}, nil
}

func (w *WorkspaceService) JoinWorkspace(ctx context.Context, req *v1.JoinWorkspaceReq) (*v1.JoinWorkspaceReply, error) {
	// check if limit is reached
	memberAllowance, err := w.licUc.GetWorkspaceMemberQuota(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if !memberAllowance.IsAllowed() {
		return nil, errors.ErrorWorkspaceMemberCreationLimitExceeded
	}
	err = w.uc.Join(ctx, biz.WorkspaceJoinReq{
		Email:       req.Email,
		Role:        req.Role,
		RbacRole:    req.RbacRole,
		WorkspaceID: req.Id,
	})
	if err != nil {
		return nil, err
	}
	return &v1.JoinWorkspaceReply{
		Message: "joined workspace successfully",
	}, nil
}

func (w *WorkspaceService) GetWorkspacePermission(ctx context.Context, req *v1.GetWorkspacePermissionReq) (*v1.GetWorkspacePermissionReply, error) {
	permission, err := w.uc.GetWorkspacePermission(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	return &v1.GetWorkspacePermissionReply{
		Permission: &v1.WorkspacePermission{
			WorkspaceId:        permission.WorkspaceID,
			AllowMemberInvite:  permission.Permissions.AllowMemberInvite,
			AllowOwnerTransfer: permission.Permissions.AllowOwnerTransfer,
		},
	}, nil
}

func (w *WorkspaceService) UpdateWorkspacePermission(ctx context.Context, req *v1.UpdateWorkspacePermissionReq) (*v1.UpdateWorkspacePermissionReply, error) {
	permissionData := workspace.DefaultWorkspacePermission
	if req.Permission != nil {
		permissionData.AllowMemberInvite = req.Permission.AllowMemberInvite
		permissionData.AllowOwnerTransfer = req.Permission.AllowOwnerTransfer
	}

	permission, err := w.uc.UpdateWorkspacePermission(ctx, req.Id, permissionData)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateWorkspacePermissionReply{
		Message: "success",
		Permission: &v1.WorkspacePermission{
			WorkspaceId:        permission.WorkspaceID,
			AllowMemberInvite:  permission.Permissions.AllowMemberInvite,
			AllowOwnerTransfer: permission.Permissions.AllowOwnerTransfer,
		},
	}, nil
}

func (w *WorkspaceService) InnerGetWorkspacePermission(ctx context.Context, req *v1.GetWorkspacePermissionReq) (*v1.GetWorkspacePermissionReply, error) {
	return w.GetWorkspacePermission(ctx, req)
}

func (w *WorkspaceService) InnerTryAddAccountToDefaultWorkspace(ctx context.Context, req *v1.InnerTryAddAccountToDefaultWorkspaceReq) (*v1.InnerTryAddAccountToDefaultWorkspaceReply, error) {
	workspaceID, joined, err := w.uc.TryAddAccountToDefaultWorkspace(ctx, req.AccountId)
	if err != nil {
		return nil, err
	}
	msg := "ok"
	if !joined {
		msg = "no default workspace configured"
	}
	return &v1.InnerTryAddAccountToDefaultWorkspaceReply{
		WorkspaceId: workspaceID,
		Joined:      joined,
		Message:     msg,
	}, nil
}

func (w *WorkspaceService) GetDefaultWorkspace(ctx context.Context, _ *v1.GetDefaultWorkspaceReq) (*v1.GetDefaultWorkspaceReply, error) {
	ws, err := w.defaultUc.GetDefaultWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	reply := &v1.GetDefaultWorkspaceReply{}
	if ws != nil {
		reply.WorkspaceId = ws.ID
		reply.Workspace = &v1.Workspace{
			Id:        ws.ID,
			Name:      ws.Name,
			Status:    ws.Status,
			CreatedAt: timestamppb.New(ws.CreatedAt),
		}
		if ws.Owner != nil {
			reply.Workspace.Owner = &v1.Account{
				Id:    ws.Owner.ID,
				Email: ws.Owner.Email,
				Name:  ws.Owner.Name,
			}
		}
	}
	return reply, nil
}

func (w *WorkspaceService) SetDefaultWorkspace(ctx context.Context, req *v1.SetDefaultWorkspaceReq) (*v1.SetDefaultWorkspaceReply, error) {
	err := w.defaultUc.SetDefaultWorkspace(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.SetDefaultWorkspaceReply{
		WorkspaceId: req.Id,
	}, nil
}

func (w *WorkspaceService) ClearDefaultWorkspace(ctx context.Context, _ *v1.ClearDefaultWorkspaceReq) (*v1.ClearDefaultWorkspaceReply, error) {
	err := w.defaultUc.ClearDefaultWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	return &v1.ClearDefaultWorkspaceReply{}, nil
}

func (w *WorkspaceService) TransferWorkspaceOwnership(ctx context.Context, req *v1.TransferWorkspaceOwnershipReq) (*v1.TransferWorkspaceOwnershipReply, error) {
	err := w.uc.TransferOwnership(ctx, biz.TransferOwnershipReq{
		WorkspaceID: req.Id,
		FromOwnerID: req.FromMemberId,
		NewOwnerID:  req.NewOwnerMemberId,
	})
	if err != nil {
		return nil, err
	}
	return &v1.TransferWorkspaceOwnershipReply{
		Message: "ownership transferred successfully",
	}, nil
}

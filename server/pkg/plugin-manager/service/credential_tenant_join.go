package service

import (
	"context"

	"log/slog"

	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type CredentialTenantJoinService struct {
	v1.UnimplementedPluginManagerCredentialTenantJoinServer
	uc     *biz.CredentialTenantJoinUsecase
	wsuc   *workspace.WorkspaceCommonUsecase
	logger *slog.Logger
}

func NewCredentialTenantJoinService(uc *biz.CredentialTenantJoinUsecase, wsuc *workspace.WorkspaceCommonUsecase, logger *slog.Logger) *CredentialTenantJoinService {
	return &CredentialTenantJoinService{
		uc:     uc,
		wsuc:   wsuc,
		logger: logger,
	}
}

func (s *CredentialTenantJoinService) CreateCredentialTenantJoin(ctx context.Context, req *v1.CreateCredentialTenantJoinRequest) (*v1.CreateCredentialTenantJoinReply, error) {
	credentialTenantJoin, err := s.uc.CreateCredentialTenantJoin(ctx, &pc.CredentialTenantJoin{
		DisplayName:     req.DisplayName,
		AllocatedTenant: req.AllocatedTenant,
		CredentialID:    req.CredentialId,
	})
	if err != nil {
		return nil, err
	}
	return &v1.CreateCredentialTenantJoinReply{
		Id: credentialTenantJoin.ID,
	}, nil
}

func (s *CredentialTenantJoinService) ListCredentialTenantJoins(ctx context.Context, req *v1.ListCredentialTenantJoinsRequest) (*v1.ListCredentialTenantJoinsReply, error) {
	credentialTenantJoins, err := s.uc.ListCredentialTenantJoins(ctx, pc.CredentialTenantJoinSelector{
		CredentialID: req.CredentialId,
	})
	if err != nil {
		return nil, err
	}

	res := make([]*v1.ListCredentialTenantJoinItem, len(credentialTenantJoins))
	for i, v := range credentialTenantJoins {
		var owner *v1.WorkspaceOwner
		if v.Workspace.Owner != nil {
			owner = &v1.WorkspaceOwner{
				Email: v.Workspace.Owner.Email,
				Name:  v.Workspace.Owner.Name,
				Id:    v.Workspace.Owner.ID,
			}
		}

		res[i] = &v1.ListCredentialTenantJoinItem{
			Id:              v.ID,
			DisplayName:     v.DisplayName,
			AllocatedTenant: v.AllocatedTenant,
			TenantName:      v.Workspace.Name,
			Workspace: &v1.Workspace{
				Id:    v.Workspace.ID,
				Name:  v.Workspace.Name,
				Owner: owner,
			},
		}
	}
	return &v1.ListCredentialTenantJoinsReply{
		CredentialTenantJoins: res,
	}, nil
}

func (s *CredentialTenantJoinService) BatchCreateCredentialTenantJoins(ctx context.Context, req *v1.BatchCreateCredentialTenantJoinsRequest) (*v1.BatchCreateCredentialTenantJoinsReply, error) {

	if req.IsAll {
		err := s.uc.BatchCreateCredentialTenantJoinsAll(ctx, req.CredentialId)
		if err != nil {
			return nil, err
		}
		return &v1.BatchCreateCredentialTenantJoinsReply{
			Message: "success",
		}, nil
	} else {

		builders := make([]*pc.CredentialTenantJoin, 0, len(req.CredentialTenantJoins))
		for _, v := range req.CredentialTenantJoins {
			builders = append(builders, &pc.CredentialTenantJoin{
				DisplayName:     v.DisplayName,
				AllocatedTenant: v.AllocatedTenant,
				CredentialID:    v.CredentialId,
			})
		}
		err := s.uc.BatchCreateCredentialTenantJoins(ctx, builders)
		if err != nil {
			return nil, err
		}

		return &v1.BatchCreateCredentialTenantJoinsReply{
			Message: "success",
		}, nil
	}

}

func (s *CredentialTenantJoinService) DeleteCredentialTenantJoin(ctx context.Context, req *v1.DeleteCredentialTenantJoinRequest) (*v1.DeleteCredentialTenantJoinReply, error) {
	err := s.uc.DeleteCredentialTenantJoin(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return &v1.DeleteCredentialTenantJoinReply{
		Id: req.Id,
	}, nil
}

func (s *CredentialTenantJoinService) GetWorkspaceList(ctx context.Context, req *v1.ListWorkSpacesReq) (*v1.ListWorkspacesReply, error) {

	workspaces, pagination, err := s.wsuc.ListPaginated(ctx, workspace.NewListOption(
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

	// convert response to v1.ListWorkspacesReply
	wksps := make([]*v1.Workspace, len(workspaces))
	for i, wksp := range workspaces {
		wksps[i] = &v1.Workspace{
			Id:        wksp.ID,
			Name:      wksp.Name,
			Status:    wksp.Status,
			CreatedAt: timestamppb.New(wksp.CreatedAt),
		}
	}
	reply := &v1.ListWorkspacesReply{
		Data: wksps,
		Pagination: &commonpb.Pagination{
			TotalCount:  pagination.TotalCount,
			PerPage:     pagination.PerPage,
			CurrentPage: pagination.CurrentPage,
			TotalPages:  pagination.TotalPages,
		},
	}

	return reply, nil
}

func (s *CredentialTenantJoinService) DeleteCredentialTenantJoinsWithUsageCheck(ctx context.Context, req *v1.DeleteCredentialTenantJoinsWithUsageCheckRequest) (*v1.DeleteCredentialTenantJoinsWithUsageCheckReply, error) {
	results, err := s.uc.DeleteCredentialTenantJoinsCheckUsage(ctx, req.Ids)
	if err != nil {
		return nil, err
	}

	items := convertToDeleteCredentialWithUsageCheckReplyItem(results)

	return &v1.DeleteCredentialTenantJoinsWithUsageCheckReply{
		Items: items,
	}, nil
}

func (s *CredentialTenantJoinService) BatchDeleteCredentialTenantJoins(ctx context.Context, req *v1.BatchDeleteCredentialTenantJoinsRequest) (*v1.BatchDeleteCredentialTenantJoinsReply, error) {

	err := s.uc.BatchDeleteCredentialTenantJoins(ctx, req.Ids)
	if err != nil {
		return nil, err
	}
	return &v1.BatchDeleteCredentialTenantJoinsReply{
		Message: "success",
	}, nil
}

func (s *CredentialTenantJoinService) OperateCredentialTenantJoins(ctx context.Context, req *v1.OperateCredentialTenantJoinsRequest) (*v1.OperateCredentialTenantJoinsReply, error) {
	err := s.uc.UpdateCredentialIsAll(ctx, req.CredentialId, req.IsAll)
	if err != nil {
		return nil, err
	}

	if len(req.BatchCreateCredentialTenantJoins) > 0 || req.IsAll {
		_, err := s.BatchCreateCredentialTenantJoins(ctx, &v1.BatchCreateCredentialTenantJoinsRequest{
			IsAll:                 req.IsAll,
			CredentialId:          req.CredentialId,
			CredentialTenantJoins: req.BatchCreateCredentialTenantJoins,
		})
		if err != nil {
			return nil, err
		}
	}

	if len(req.BatchDeleteIds) > 0 && !req.IsAll {
		_, err := s.BatchDeleteCredentialTenantJoins(ctx, &v1.BatchDeleteCredentialTenantJoinsRequest{
			Ids: req.BatchDeleteIds,
		})
		if err != nil {
			return nil, err
		}
	}

	return &v1.OperateCredentialTenantJoinsReply{
		Message: "success",
	}, nil
}

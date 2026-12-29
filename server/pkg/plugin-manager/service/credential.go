package service

import (
	"context"
	"fmt"

	"log/slog"

	"github.com/go-kratos/kratos/v3/errors"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/utils"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func validateCustomerModelType(generalModel v1.GeneralModel, modelType string) error {
	if generalModel != v1.GeneralModel_GENERAL_MODEL_CUSTOMER {
		return nil
	}
	if !pc.IsValidModelType(pc.ModelType(modelType)) {
		return errors.BadRequest(
			v1.ErrorReason_INVALID_REQUEST_PARAMETER.String(),
			fmt.Sprintf("invalid customer_model_type: %q", modelType),
		)
	}
	return nil
}

type CredentialService struct {
	v1.UnimplementedPluginManagerCredentialServer
	uc           *biz.CredentialUsecase
	ucTenantJoin *biz.CredentialTenantJoinUsecase
	logger       *slog.Logger
}

func NewCredentialService(uc *biz.CredentialUsecase, ucTenantJoin *biz.CredentialTenantJoinUsecase, logger *slog.Logger) *CredentialService {
	return &CredentialService{
		uc:           uc,
		ucTenantJoin: ucTenantJoin,
		logger:       logger,
	}
}

func (s *CredentialService) CreateCredential(ctx context.Context, req *v1.CreateCredentialRequest) (*v1.CreateCredentialReply, error) {

	if err := validateCustomerModelType(req.GeneralModel, req.CustomerModelType); err != nil {
		return nil, err
	}

	pluginArgs, err := utils.ProtobufStructToMap(req.PluginArgs)
	if err != nil {
		return nil, err
	}
	customModelArgs, err := utils.ProtobufStructToMap(req.CustomModelArgs)
	if err != nil {
		return nil, err
	}

	credentialReq := &pc.Credential{
		DisplayName:       req.DisplayName,
		PluginName:        req.PluginName,
		PluginVersion:     req.PluginVersion,
		PluginID:          req.PluginId,
		GeneralModel:      req.GeneralModel,
		PluginArgs:        pluginArgs,
		CustomModelArgs:   customModelArgs,
		Type:              req.Type,
		CustomerModelName: req.CustomerModelName,
		CustomerModelType: plugin_entities.ModelType(req.CustomerModelType),
	}
	credential, err := s.uc.CreateCredential(ctx, credentialReq)

	if err != nil {
		return nil, err
	}

	replyPluginArgs, err := utils.MapToProtobufStruct(credential.PluginArgs)
	if err != nil {
		return nil, err
	}

	replyCustomModelArgs, err := utils.MapToProtobufStruct(credential.CustomModelArgs)
	if err != nil {
		return nil, err
	}

	return &v1.CreateCredentialReply{
		Id:                credential.ID,
		DisplayName:       credential.DisplayName,
		PluginName:        credential.PluginName,
		PluginVersion:     credential.PluginVersion,
		PluginId:          credential.PluginID,
		PluginArgs:        replyPluginArgs,
		GeneralModel:      credential.GeneralModel,
		CustomModelArgs:   replyCustomModelArgs,
		Type:              credential.Type,
		CustomerModelName: credential.CustomerModelName,
		CustomerModelType: string(credential.CustomerModelType),
	}, nil
}

func (s *CredentialService) ListCredentials(ctx context.Context, req *v1.ListCredentialsRequest) (*v1.ListCredentialsReply, error) {
	credentials, err := s.uc.ListAllWithGroupByPlugin(ctx, pc.NewListOption(
		pagination.PageOption{
			PageNumber:    req.PageNumber,
			ResultPerPage: req.ResultsPerPage,
			Reverse:       req.Reverse,
		},
		&pc.CredentialSelector{
			Type: req.Type,
			Name: req.Search,
		},
	))
	if err != nil {
		return nil, err
	}

	items := make([]*v1.ListCredentialGroupByPluginItem, len(credentials.Items))
	for i, item := range credentials.Items {
		items[i] = &v1.ListCredentialGroupByPluginItem{
			PluginId:       item.PluginID,
			PluginName:     item.PluginName,
			PluginIcon:     item.PluginIcon,
			PluginIconDark: item.PluginIconDark,
			Credentials:    make([]*v1.ListCredentialItem, len(item.Credentials)),
		}
		for j, credential := range item.Credentials {
			items[i].Credentials[j] = &v1.ListCredentialItem{
				Id:                 credential.ID,
				DisplayName:        credential.DisplayName,
				PluginName:         credential.PluginName,
				PluginVersion:      credential.PluginVersion,
				PluginId:           credential.PluginID,
				CreatedAt:          timestamppb.New(credential.CreatedAt),
				UpdatedAt:          timestamppb.New(credential.UpdatedAt),
				AllocateWorkspaces: []*v1.Workspace{},
				UsedWorkspaces:     []*v1.Workspace{},
				CustomerModelName:  credential.CustomerModelName,
				CustomerModelType:  string(credential.CustomerModelType),
				IsAllTenant:        credential.IsAllTenant,
			}
			for _, workspace := range credential.AllocatedWorkspace {
				var owner *v1.WorkspaceOwner
				if workspace.Owner == nil {
					s.logger.Warn("workspace has nil owner in allocated workspaces",
						"workspace_id", workspace.ID,
						"workspace_name", workspace.Name,
						"credential_id", credential.ID)
					owner = &v1.WorkspaceOwner{
						Email: "",
						Name:  "",
						Id:    "",
					}
				} else {
					owner = &v1.WorkspaceOwner{
						Email: workspace.Owner.Email,
						Name:  workspace.Owner.Name,
						Id:    workspace.Owner.ID,
					}
				}
				items[i].Credentials[j].AllocateWorkspaces = append(items[i].Credentials[j].AllocateWorkspaces, &v1.Workspace{
					Id:    workspace.ID,
					Name:  workspace.Name,
					Owner: owner,
				})
			}
			for _, workspace := range credential.UsedWorkspace {
				var owner *v1.WorkspaceOwner
				if workspace.Owner == nil {
					s.logger.Warn("workspace has nil owner in used workspaces",
						"workspace_id", workspace.ID,
						"workspace_name", workspace.Name,
						"credential_id", credential.ID)
					owner = &v1.WorkspaceOwner{
						Email: "",
						Name:  "",
						Id:    "",
					}
				} else {
					owner = &v1.WorkspaceOwner{
						Email: workspace.Owner.Email,
						Name:  workspace.Owner.Name,
						Id:    workspace.Owner.ID,
					}
				}
				items[i].Credentials[j].UsedWorkspaces = append(items[i].Credentials[j].UsedWorkspaces, &v1.Workspace{
					Id:    workspace.ID,
					Name:  workspace.Name,
					Owner: owner,
				})
			}
		}
	}

	return &v1.ListCredentialsReply{
		Items: items,
		Pagination: &commonpb.Pagination{
			TotalPages:  int32(credentials.Pagination.TotalPages),
			TotalCount:  int32(credentials.Pagination.TotalCount),
			CurrentPage: int32(credentials.Pagination.CurrentPage),
			PerPage:     int32(credentials.Pagination.PerPage),
		},
	}, nil
}

func (s *CredentialService) GetCredential(ctx context.Context, req *v1.GetCredentialRequest) (*v1.GetCredentialReply, error) {
	credential, err := s.uc.GetCredential(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	return toGetCredentialReply(credential)
}

func toGetCredentialReply(credential *pc.Credential) (*v1.GetCredentialReply, error) {
	pluginArgs, err := utils.MapToProtobufStruct(credential.PluginArgs)
	if err != nil {
		return nil, err
	}

	customModelArgs, err := utils.MapToProtobufStruct(credential.CustomModelArgs)
	if err != nil {
		return nil, err
	}
	// Older batch-created provider credentials lack the empty object stored by the Dashboard.
	if customModelArgs == nil && credential.Type == v1.CredentialType_CREDENTIAL_TYPE_MODEL &&
		credential.GeneralModel == v1.GeneralModel_GENERAL_MODEL_GENERAL {
		customModelArgs = &structpb.Struct{}
	}

	return &v1.GetCredentialReply{
		Id:                credential.ID,
		DisplayName:       credential.DisplayName,
		PluginName:        credential.PluginName,
		PluginVersion:     credential.PluginVersion,
		PluginId:          credential.PluginID,
		PluginIcon:        credential.PluginIcon,
		PluginIconDark:    credential.PluginIconDark,
		PluginArgs:        pluginArgs,
		GeneralModel:      credential.GeneralModel,
		CustomModelArgs:   customModelArgs,
		CustomerModelName: credential.CustomerModelName,
		CustomerModelType: string(credential.CustomerModelType),
		Type:              credential.Type,
		IsAllTenant:       credential.IsAllTenant,
	}, nil
}

func (s *CredentialService) UpdateCredential(ctx context.Context, req *v1.UpdateCredentialRequest) (*v1.UpdateCredentialReply, error) {
	if err := validateCustomerModelType(req.GeneralModel, req.CustomerModelType); err != nil {
		return nil, err
	}

	pluginArgs, err := utils.ProtobufStructToMap(req.PluginArgs)
	if err != nil {
		return nil, err
	}
	customModelArgs, err := utils.ProtobufStructToMap(req.CustomModelArgs)
	if err != nil {
		return nil, err
	}
	credentialReq := &pc.Credential{
		ID:                req.Id,
		DisplayName:       req.DisplayName,
		PluginName:        req.PluginName,
		PluginVersion:     req.PluginVersion,
		PluginID:          req.PluginId,
		PluginArgs:        pluginArgs,
		GeneralModel:      req.GeneralModel,
		CustomModelArgs:   customModelArgs,
		CustomerModelName: req.CustomerModelName,
		CustomerModelType: plugin_entities.ModelType(req.CustomerModelType),
	}
	err = s.uc.UpdateCredential(ctx, credentialReq)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateCredentialReply{
		Id:              req.Id,
		DisplayName:     req.DisplayName,
		PluginName:      req.PluginName,
		PluginVersion:   req.PluginVersion,
		PluginId:        req.PluginId,
		PluginArgs:      req.PluginArgs,
		GeneralModel:    req.GeneralModel,
		CustomModelArgs: req.CustomModelArgs,
	}, nil
}

func (s *CredentialService) DeleteCredential(ctx context.Context, req *v1.DeleteCredentialRequest) (*v1.DeleteCredentialReply, error) {
	err := s.uc.DeleteCredential(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	return &v1.DeleteCredentialReply{
		Id: req.Id,
	}, nil
}

func (s *CredentialService) DeleteCredentialWithUsageCheck(ctx context.Context, req *v1.DeleteCredentialWithUsageCheckRequest) (*v1.DeleteCredentialWithUsageCheckReply, error) {
	credential, err := s.uc.GetCredential(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	results, err := s.uc.CredentialCheckUsage(ctx, credential)
	if err != nil {
		return nil, err
	}

	items := convertToDeleteCredentialWithUsageCheckReplyItem(results)
	return &v1.DeleteCredentialWithUsageCheckReply{
		Items: items,
	}, nil
}

func convertToDeleteCredentialWithUsageCheckReplyItem(results []*biz.DeleteCredentialCheckUsageResult) []*v1.DeleteCredentialWithUsageCheckReplyItem {
	items := make([]*v1.DeleteCredentialWithUsageCheckReplyItem, len(results))
	for i, result := range results {
		var owner *v1.WorkspaceOwner
		if result.Workspace.Owner == nil {
			slog.Warn("workspace has nil owner in usage check",
				"workspace_id", result.Workspace.ID,
				"workspace_name", result.Workspace.Name)
			owner = &v1.WorkspaceOwner{
				Email: "",
				Name:  "",
				Id:    "",
			}
		} else {
			owner = &v1.WorkspaceOwner{
				Email: result.Workspace.Owner.Email,
				Name:  result.Workspace.Owner.Name,
				Id:    result.Workspace.Owner.ID,
			}
		}

		items[i] = &v1.DeleteCredentialWithUsageCheckReplyItem{
			Workspace: &v1.Workspace{
				Id:    result.Workspace.ID,
				Name:  result.Workspace.Name,
				Owner: owner,
			},
			Workflows:         make([]*v1.Workflow, len(result.Workflows)),
			CustomerModelName: result.ModelName,
			GeneralModel:      result.ModelType,
			IsDefault:         result.IsDefault,
		}

		if result.Credential != nil {
			items[i].CredentialId = result.Credential.ID
			items[i].CredentialName = result.Credential.DisplayName
			items[i].ProviderName = result.Credential.PluginName
			items[i].ProviderVersion = result.Credential.PluginVersion
			items[i].ProviderId = result.Credential.PluginID
		}
		if result.Workflows != nil {
			for j, workflow := range result.Workflows {
				items[i].Workflows[j] = &v1.Workflow{
					AppId:             workflow.AppID,
					AppIcon:           workflow.AppIcon,
					AppName:           workflow.AppName,
					AppIconBackground: workflow.AppIconBackground,
				}
			}
		}
	}

	return items
}

func (s *CredentialService) GetAllUsedWorkspaceAndWorkflows(ctx context.Context, req *v1.GetAllUsedWorkspaceAndWorkflowsRequest) (*v1.GetAllUsedWorkspaceAndWorkflowsReply, error) {
	results, err := s.uc.GetAllUsedWorkspaceAndWorkflows(ctx, req.Type)
	if err != nil {
		return nil, err
	}

	items := convertToDeleteCredentialWithUsageCheckReplyItem(results)
	return &v1.GetAllUsedWorkspaceAndWorkflowsReply{
		Items: items,
	}, nil
}

func (s *CredentialService) SyncCredentialForNewWorkspace(ctx context.Context, req *v1.SyncCredentialForNewWorkspaceRequest) (*v1.SyncCredentialForNewWorkspaceReply, error) {
	err := s.ucTenantJoin.SyncCredentialForNewWorkspace(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}

	return &v1.SyncCredentialForNewWorkspaceReply{
		Message: "success",
	}, nil
}

func (s *CredentialService) DeleteAllCredentialForWorkspace(ctx context.Context, req *v1.DeleteAllCredentialForWorkspaceRequest) (*v1.DeleteAllCredentialForWorkspaceReply, error) {
	err := s.ucTenantJoin.DeleteAllCredentialForWorkspace(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}

	return &v1.DeleteAllCredentialForWorkspaceReply{
		Message: "success",
	}, nil
}

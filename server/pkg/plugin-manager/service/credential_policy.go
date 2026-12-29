package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	contextUtil "github.com/langgenius/dify-enterprise/pkg/util/context"
	"google.golang.org/protobuf/types/known/emptypb"
)

type CredentialPolicyService struct {
	v1.UnimplementedPluginManagerCredentialPolicyServer
	uc     *biz.CredentialPolicyUsecase
	logger *slog.Logger
	cu     *biz.CredentialUsecase
}

func NewCredentialPolicyService(uc *biz.CredentialPolicyUsecase, cu *biz.CredentialUsecase, logger *slog.Logger) *CredentialPolicyService {
	return &CredentialPolicyService{
		uc:     uc,
		cu:     cu,
		logger: logger,
	}
}

func (s *CredentialPolicyService) CreateCredentialPolicy(ctx context.Context, req *v1.CreateCredentialPolicyRequest) (*v1.CreateCredentialPolicyReply, error) {
	policy := &pc.CredentialPolicy{
		AllowToolsUseCustomToken:  req.AllowToolsUseCustomToken,
		ExceptToolPlugins:         req.ExceptToolPlugins,
		AllowModelsUseCustomToken: req.AllowModelsUseCustomToken,
		ExceptModelPlugins:        req.ExceptModelPlugins,
	}
	err := s.uc.CreateCredentialPolicy(ctx, policy)
	if err != nil {
		return nil, err
	}

	return &v1.CreateCredentialPolicyReply{
		Id: policy.ID,
	}, nil
}

func (s *CredentialPolicyService) GetCredentialPolicy(ctx context.Context, _ *emptypb.Empty) (*v1.GetCredentialPolicyReply, error) {
	policy, err := s.uc.GetCredentialPolicyWithPluginDeclaration(ctx, "")
	if err != nil {
		return nil, err
	}
	exceptToolPlugins := []*v1.ExceptPlugin{}
	for _, plugin := range policy.ExceptToolPlugins {
		exceptToolPlugins = append(exceptToolPlugins, &v1.ExceptPlugin{
			PluginId:       plugin.PluginID,
			PluginName:     plugin.PluginName,
			PluginIcon:     plugin.PluginIcon,
			PluginIconDark: plugin.PluginIconDark,
		})
	}

	exceptModelPlugins := []*v1.ExceptPlugin{}
	for _, plugin := range policy.ExceptModelPlugins {
		exceptModelPlugins = append(exceptModelPlugins, &v1.ExceptPlugin{
			PluginId:       plugin.PluginID,
			PluginName:     plugin.PluginName,
			PluginIcon:     plugin.PluginIcon,
			PluginIconDark: plugin.PluginIconDark,
		})
	}

	return &v1.GetCredentialPolicyReply{
		Id:                        policy.ID,
		AllowToolsUseCustomToken:  policy.AllowToolsUseCustomToken,
		ExceptToolPlugins:         exceptToolPlugins,
		AllowModelsUseCustomToken: policy.AllowModelsUseCustomToken,
		ExceptModelPlugins:        exceptModelPlugins,
	}, nil
}

func (s *CredentialPolicyService) UpdateCredentialPolicy(ctx context.Context, req *v1.UpdateCredentialPolicyRequest) (*v1.UpdateCredentialPolicyReply, error) {
	policy, err := s.uc.UpdatePolicyFromRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	return &v1.UpdateCredentialPolicyReply{
		Id: policy.ID,
	}, nil
}

func (s *CredentialPolicyService) DeleteCredentialPolicy(ctx context.Context, req *v1.DeleteCredentialPolicyRequest) (*v1.DeleteCredentialPolicyReply, error) {
	err := s.uc.DeleteCredentialPolicy(ctx, req.Id)
	if err != nil {
		return nil, err
	}

	return &v1.DeleteCredentialPolicyReply{
		Id: req.Id,
	}, nil
}

func (s *CredentialPolicyService) CheckCredentialPolicy(ctx context.Context, req *v1.CheckCredentialPolicyRequest) (*v1.CheckCredentialPolicyReply, error) {
	manager, err := s.uc.GetPolicyRegistry().GetManager(req.Type)
	if err != nil {
		return nil, err
	}

	results, err := manager.CheckPolicyUsage(ctx, &pc.CredentialPolicy{
		AllowToolsUseCustomToken:  req.AllowToolsUseCustomToken,
		ExceptToolPlugins:         req.ExceptToolPlugins,
		AllowModelsUseCustomToken: req.AllowModelsUseCustomToken,
		ExceptModelPlugins:        req.ExceptModelPlugins,
	})
	if err != nil {
		return nil, err
	}

	return &v1.CheckCredentialPolicyReply{
		UsageCount: int32(len(results)),
		Items:      results,
	}, nil
}

func (s *CredentialPolicyService) DownloadCheckCredentialPolicy(ctx context.Context, r *http.Request, w http.ResponseWriter) error {
	ctx, cancel := context.WithTimeout(contextUtil.Detach(ctx), 5*time.Minute)
	defer cancel()

	// get the policy from the http json body
	policy := &v1.CheckCredentialPolicyRequest{}
	err := json.NewDecoder(r.Body).Decode(policy)
	if err != nil {
		return err
	}

	return s.uc.DownloadCheckCredentialPolicy(ctx, r, w, &pc.CredentialPolicy{
		AllowToolsUseCustomToken:  policy.AllowToolsUseCustomToken,
		ExceptToolPlugins:         policy.ExceptToolPlugins,
		AllowModelsUseCustomToken: policy.AllowModelsUseCustomToken,
		ExceptModelPlugins:        policy.ExceptModelPlugins,
	}, policy.Type)
}

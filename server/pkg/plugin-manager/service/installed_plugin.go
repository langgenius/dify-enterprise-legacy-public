package service

import (
	"context"
	"log/slog"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"google.golang.org/genproto/googleapis/api/httpbody"
)

type InstalledPluginService struct {
	v1.UnimplementedInstalledPluginServer
	uc     *biz.InstalledPluginUsecase
	logger *slog.Logger
}

func NewInstalledPluginService(uc *biz.InstalledPluginUsecase, logger *slog.Logger) *InstalledPluginService {
	return &InstalledPluginService{uc: uc, logger: logger}
}

// ListInstalledModels lists installed model plugins with pagination and filtering
func (s *InstalledPluginService) ListInstalledModels(ctx context.Context, request *v1.ListInstalledModelsRequest) (*v1.ListInstalledModelsReply, error) {
	s.logger.Debug("list installed models called", "keyword", request.Keyword, "page_number", request.PageNumber, "results_per_page", request.ResultsPerPage)

	reply, err := s.uc.ListInstalledModels(ctx, request)
	if err != nil {
		s.logger.Error("failed to list installed models", "error", err)
		return nil, err
	}

	s.logger.Debug("successfully listed installed models", "count", len(reply.Data))
	return reply, nil
}

// ListInstalledTools lists installed tool plugins with pagination and filtering
func (s *InstalledPluginService) ListInstalledTools(ctx context.Context, request *v1.ListInstalledToolsRequest) (*v1.ListInstalledToolsReply, error) {
	s.logger.Debug("list installed tools called", "keyword", request.Keyword, "page_number", request.PageNumber, "results_per_page", request.ResultsPerPage)

	reply, err := s.uc.ListInstalledTools(ctx, request)
	if err != nil {
		s.logger.Error("failed to list installed tools", "error", err)
		return nil, err
	}

	s.logger.Debug("successfully listed installed tools", "count", len(reply.Data))
	return reply, nil
}

// GetInstalledModel retrieves all versions of a specific model plugin with schema information
func (s *InstalledPluginService) GetInstalledModel(ctx context.Context, request *v1.GetInstalledModelRequest) (*v1.GetInstalledModelReply, error) {
	s.logger.Debug("get installed model called", "plugin_id", request.PluginId)

	reply, err := s.uc.GetInstalledModel(ctx, request)
	if err != nil {
		s.logger.Error("failed to get installed model", "plugin_id", request.PluginId, "error", err)
		return nil, err
	}

	s.logger.Debug("successfully retrieved versions for model", "version_count", len(reply.Data), "plugin_id", request.PluginId)
	return reply, nil
}

// GetInstalledTool retrieves all versions of a specific tool plugin with schema information
func (s *InstalledPluginService) GetInstalledTool(ctx context.Context, request *v1.GetInstalledToolRequest) (*v1.GetInstalledToolReply, error) {
	s.logger.Debug("get installed tool called", "plugin_id", request.PluginId)

	reply, err := s.uc.GetInstalledTool(ctx, request)
	if err != nil {
		s.logger.Error("failed to get installed tool", "plugin_id", request.PluginId, "error", err)
		return nil, err
	}

	s.logger.Debug("successfully retrieved versions for tool", "version_count", len(reply.Data), "plugin_id", request.PluginId)
	return reply, nil
}

// GetInstalledPluginIcon retrieves plugin icon through daemon client
func (s *InstalledPluginService) GetInstalledPluginIcon(ctx context.Context, request *v1.GetInstalledPluginIconRequest) (*httpbody.HttpBody, error) {
	s.logger.Debug("get installed plugin icon called", "icon", request.Icon)

	iconData, mimetype, err := s.uc.GetInstalledPluginIcon(ctx, request)
	if err != nil {
		s.logger.Error("failed to get plugin icon", "icon", request.Icon, "error", err)
		return nil, err
	}

	s.logger.Debug("successfully retrieved plugin icon", "icon", request.Icon, "content_type", mimetype)

	return &httpbody.HttpBody{
		ContentType: mimetype,
		Data:        iconData,
	}, nil
}

var _ v1.InstalledPluginServer = (*InstalledPluginService)(nil)

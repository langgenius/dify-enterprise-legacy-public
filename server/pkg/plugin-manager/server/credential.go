package server

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/credentialsync"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
	"github.com/langgenius/dify-enterprise/pkg/pluginsync"
)

type CredentialServer struct {
	ctx                 context.Context
	cancel              context.CancelFunc
	ctj                 *biz.CredentialTenantJoinUsecase
	cp                  *biz.CredentialPolicyUsecase
	allWorkspacePlugin  *biz.AllWorkspacePluginUsecase
	workspaceSyncWorker *credentialsync.WorkspaceSyncWorker
	pluginSyncWorker    *pluginsync.PluginSyncWorker
	modelCredentialJobs *biz.ModelCredentialJobs
}

func NewCredentialServer(ctj *biz.CredentialTenantJoinUsecase, cp *biz.CredentialPolicyUsecase, allWorkspacePlugin *biz.AllWorkspacePluginUsecase, workspaceSyncWorker *credentialsync.WorkspaceSyncWorker, pluginSyncWorker *pluginsync.PluginSyncWorker, modelCredentialJobs *biz.ModelCredentialJobs) *CredentialServer {
	ctx, cancel := context.WithCancel(context.Background())
	return &CredentialServer{
		ctj:                 ctj,
		cp:                  cp,
		allWorkspacePlugin:  allWorkspacePlugin,
		workspaceSyncWorker: workspaceSyncWorker,
		pluginSyncWorker:    pluginSyncWorker,
		modelCredentialJobs: modelCredentialJobs,
		ctx:                 ctx,
		cancel:              cancel,
	}
}

func (s *CredentialServer) Start(ctx context.Context) error {
	if err := s.ctj.Run(s.ctx); err != nil {
		return err
	}
	if err := s.cp.Run(s.ctx); err != nil {
		return err
	}
	if err := s.allWorkspacePlugin.Run(s.ctx); err != nil {
		return err
	}

	if err := s.workspaceSyncWorker.Start(s.ctx); err != nil {
		return err
	}

	if err := s.pluginSyncWorker.Start(s.ctx); err != nil {
		return err
	}

	s.modelCredentialJobs.Run(s.ctx)
	return nil
}

func (s *CredentialServer) Stop(ctx context.Context) error {
	s.cancel()
	return nil
}

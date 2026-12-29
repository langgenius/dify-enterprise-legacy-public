package plugin

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent/serverlessruntime"
)

type ServerlessRuntimeUsecase interface {
	GetFunctionName(
		ctx context.Context,
		pluginUniqueIdentifier string,
	) (string, error)

	// For migration only, try not to use this
	GetByFunctionName(
		ctx context.Context,
		functionName string,
	) (*ent.ServerlessRuntime, error)

	DeleteServerlessRuntime(
		ctx context.Context,
		pluginUniqueIdentifier string,
	) error
}

type serverlessRuntimeUsecase struct {
	client data.PluginClient
}

// GetFunctionName implements ServerlessRuntimeUsecase.
func (s *serverlessRuntimeUsecase) GetFunctionName(ctx context.Context, pluginUniqueIdentifier string) (string, error) {

	srt, err := s.client.ServerlessRuntime.Query().Where(serverlessruntime.PluginUniqueIdentifier(pluginUniqueIdentifier)).Only(ctx)
	if err != nil {
		return "", err
	}
	return srt.FunctionName, nil
}

func (s *serverlessRuntimeUsecase) GetByFunctionName(ctx context.Context, functionName string) (*ent.ServerlessRuntime, error) {
	srt, err := s.client.ServerlessRuntime.Query().Where(serverlessruntime.FunctionName(functionName)).Only(ctx)
	if err != nil {
		return nil, err
	}
	return srt, nil
}

func (s *serverlessRuntimeUsecase) DeleteServerlessRuntime(ctx context.Context, pluginUniqueIdentifier string) error {
	_, err := s.client.ServerlessRuntime.Delete().Where(serverlessruntime.PluginUniqueIdentifier(pluginUniqueIdentifier)).Exec(ctx)
	if err != nil {
		return err
	}
	return nil
}
func NewServerlessRuntimeUsecase(client data.PluginClient) ServerlessRuntimeUsecase {
	return &serverlessRuntimeUsecase{client: client}
}

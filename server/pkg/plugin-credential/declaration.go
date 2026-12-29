package plugincredential

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
)

type DeclarationHelper struct {
	pluginDeclarationUsecase *plugin.PluginDeclarationUsecase
}

func NewDeclarationHelper(pluginDeclarationUsecase *plugin.PluginDeclarationUsecase) *DeclarationHelper {
	return &DeclarationHelper{
		pluginDeclarationUsecase: pluginDeclarationUsecase,
	}
}

func (h *DeclarationHelper) GetDeclaration(ctx context.Context, credential *Credential) (*plugin_entities.PluginDeclaration, error) {
	pluginIdentifier, err := h.pluginDeclarationUsecase.GetIdentifierByVersionAndPluginID(ctx, credential.PluginID, credential.PluginVersion)
	if err != nil {
		return nil, fmt.Errorf("failed to get plugin identifier: %w", err)
	}
	return h.GetDeclarationByIdentifier(ctx, pluginIdentifier)
}

func (h *DeclarationHelper) GetDeclarationByIdentifier(ctx context.Context, identifier string) (*plugin_entities.PluginDeclaration, error) {
	declarationMap, err := h.pluginDeclarationUsecase.GetPluginDeclarationsByIdentifiers(ctx, []string{identifier})
	if err != nil {
		return nil, fmt.Errorf("failed to get plugin declarations: %w", err)
	}

	pluginDeclaration, exists := declarationMap[identifier]
	if !exists || pluginDeclaration == nil {
		return nil, fmt.Errorf("plugin declaration not found for identifier: %s", identifier)
	}

	return pluginDeclaration, nil
}

func (h *DeclarationHelper) GetIdentifier(ctx context.Context, credential *Credential) (string, error) {
	return h.pluginDeclarationUsecase.GetIdentifierByVersionAndPluginID(ctx, credential.PluginID, credential.PluginVersion)
}

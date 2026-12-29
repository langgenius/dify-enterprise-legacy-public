package policy

import "github.com/google/wire"

// NewRegistryFromManagers creates a Registry from ToolManager and ModelManager.
// This is the wire constructor that converts concrete types to the Manager interface.
func NewRegistryFromManagers(
	toolManager *ToolManager,
	modelManager *ModelManager,
) *Registry {
	return NewRegistry(toolManager, modelManager)
}

// ProviderSet contains all policy-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewToolManager,
	NewModelManager,
	NewRegistryFromManagers,
)

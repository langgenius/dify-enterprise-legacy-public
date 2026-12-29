package toolprovider

import "github.com/google/wire"

// ProviderSet contains all tool provider-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

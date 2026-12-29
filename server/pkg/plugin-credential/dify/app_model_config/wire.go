package appmodelconfig

import "github.com/google/wire"

// ProviderSet contains all app config-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

package allocation

import "github.com/google/wire"

// ProviderSet contains all allocation-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

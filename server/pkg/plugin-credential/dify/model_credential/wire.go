package modelcredential

import "github.com/google/wire"

// ProviderSet contains all model credential-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

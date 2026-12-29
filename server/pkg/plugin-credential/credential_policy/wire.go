package credentialpolicy

import "github.com/google/wire"

// ProviderSet contains all credential policy-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

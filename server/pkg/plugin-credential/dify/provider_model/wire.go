package providermodel

import "github.com/google/wire"

// ProviderSet contains all provider model-related providers for wire dependency injection.
var ProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

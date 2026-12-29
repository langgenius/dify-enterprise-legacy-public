package group

import "github.com/google/wire"

var SubProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

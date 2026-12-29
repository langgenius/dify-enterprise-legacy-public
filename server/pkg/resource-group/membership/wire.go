package membership

import "github.com/google/wire"

var SubProviderSet = wire.NewSet(
	NewRepo,
	NewCommonUsecase,
)

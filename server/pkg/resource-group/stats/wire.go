package stats

import "github.com/google/wire"

var ProviderSet = wire.NewSet(NewUsecase)

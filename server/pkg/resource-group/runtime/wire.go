package runtime

import "github.com/google/wire"

var ProviderSet = wire.NewSet(NewWorkerConfig, NewTracker, NewStateWorker, NewGroupTokenStateAdapter)

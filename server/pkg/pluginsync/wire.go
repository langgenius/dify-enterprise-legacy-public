package pluginsync

import "github.com/google/wire"

var ProviderSet = wire.NewSet(NewPluginSyncWorker)

package dr

import (
	"github.com/google/wire"
)

// ProviderSet provides all DR repos and the coordinator.
// ClusterObservedRepo and ClusterHeartbeatRepo are omitted — they belong
// to the consumer side and will be wired separately when that phase lands.
var ProviderSet = wire.NewSet(
	NewDesiredStateRepo,
	NewDesiredConfigRepo,
	NewInstanceSeqRepo,
	NewCoordinator,
)

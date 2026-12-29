package membersync

import "github.com/google/wire"

var ProviderSet = wire.NewSet(
	NewMemberResourceUsecase,
	wire.Bind(new(MemberSyncHandler), new(*MemberResourceUsecase)),
	NewWorkspaceSyncWorker,
)

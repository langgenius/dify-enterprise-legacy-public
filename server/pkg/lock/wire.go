package lock

import "github.com/google/wire"

var (
	RedisProviderSet = wire.NewSet(
		NewRedisDLockWithClient,
	)
)

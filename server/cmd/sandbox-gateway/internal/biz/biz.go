package biz

import (
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxpod"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

// ProviderSet is biz providers.
var ProviderSet = wire.NewSet(
	NewExtClientSet,
	NewTemplateResolver,
	NewRedisClient,
	redisutil.NewDifyRedis,
	ProvideInactivityTracker,
	NewSandboxUsecase,
	NewSnapshotStore,
	NewColdStorageLoader,
	NewColdStore,
	NewSandboxRuntimeClient,
	wire.Bind(new(sandboxpod.Resolver), new(*SandboxUsecase)),
	NewHomeSnapshotUsecase,
)

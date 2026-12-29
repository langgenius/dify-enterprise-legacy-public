package handler

import "github.com/google/wire"

// ProviderSet contains all handler-related providers for wire dependency injection
//
// Usage in your main wire setup (e.g., cmd/plugin-manager/wire.go):
//
//	//go:build wireinject
//
//	import (
//		pc "github.com/langgenius/dify-enterprise/pkg/plugin-credential"
//		"github.com/langgenius/dify-enterprise/pkg/plugin-credential/handler"
//	)
//
//	func InitializeApp(...) (*App, error) {
//		wire.Build(
//			pc.HelperProviderSet,  // Helpers (MQSync, Encryption, Declaration)
//			handler.ProviderSet,   // Handlers + Registry
//			// ... repos, daemonClient, workflow deps, logger, redis, etc.
//		)
//		return nil, nil
//	}
//
// This will automatically:
// - Create all handler instances (ToolHandler, ModelHandler, CustomerModelHandler)
// - Create the HandlerRegistry for dispatch
// - Wire their dependencies (helpers, repos, daemonClient, etc.)
var ProviderSet = wire.NewSet(
	NewBaseHandler,
	NewToolHandler,
	NewModelHandler,
	NewCustomerModelHandler,
	NewHandlerRegistry,
)

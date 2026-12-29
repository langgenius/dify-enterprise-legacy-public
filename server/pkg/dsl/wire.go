package dsl

import "github.com/google/wire"

var ProviderSet = wire.NewSet(
	NewDifyClient,
	NewExporter,
)

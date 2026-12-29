package oss

import (
	"github.com/google/wire"
)

// ProviderSet is the wire provider set for OSS components
var ProviderSet = wire.NewSet(
	NewObjectRepo,
)

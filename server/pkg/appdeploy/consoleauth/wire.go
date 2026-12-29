package consoleauth

import "github.com/google/wire"

// ProviderSet provides Console authorization at the transport boundary.
var ProviderSet = wire.NewSet(NewMiddleware)

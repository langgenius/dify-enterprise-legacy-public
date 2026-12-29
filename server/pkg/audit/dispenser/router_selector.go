package dispenser

import "strings"

const (
	RouterType = "RADIX"
)

var (
	apiRouter APIRouter = selectRouter(RouterType)
)

func selectRouter(routerType string) APIRouter {
	switch strings.ToUpper(routerType) {
	case "REGEX":
		return NewRegexRouter()
	default:
		return NewRadixRouter()
	}
}

package apprunnerroute

import (
	"slices"
	"strings"
)

var environmentWebAppEnterpriseEndpoints = []string{
	"webapp/access-mode",
	"passport",
	"login/status",
	"site",
	"parameters",
	"meta",
	"webapp/permission",
	"conversations",
	"messages",
}

// Dynamic resource ids are enterprise's to validate rather than the gateway's.
const (
	environmentWebAppConversationPrefix = "conversations/"
	environmentWebAppMessagePrefix      = "messages/"
)

func IsEnvironmentWebAppEnterpriseEndpoint(endpoint string) bool {
	return slices.Contains(environmentWebAppEnterpriseEndpoints, endpoint) ||
		strings.HasPrefix(endpoint, environmentWebAppConversationPrefix) ||
		strings.HasPrefix(endpoint, environmentWebAppMessagePrefix)
}

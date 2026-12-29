package credentialpatch

import (
	"net/http"
	"regexp"
	"slices"

	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
)

type PatternMatch struct {
	Type    credentialregistry.PatternType
	Pattern *regexp.Regexp
	Methods []string
}

type Matched struct {
	Vars map[string]string
}

var patterns = []PatternMatch{
	{
		Type:    credentialregistry.PatternTypeToolProvider,
		Pattern: regexp.MustCompile(`^/console/api/workspaces/current/tool-provider/builtin/(?P<provider>.+)/credential/info$`),
		Methods: []string{http.MethodGet},
	},
	{
		Type:    credentialregistry.PatternTypeModelProvider,
		Pattern: regexp.MustCompile(`^/console/api/workspaces/current/model-providers$`),
		Methods: []string{http.MethodGet},
	},
	{
		Type:    credentialregistry.PatternTypeLoadBalancing,
		Pattern: regexp.MustCompile(`^/console/api/workspaces/current/model-providers/(?P<provider>.+)/models/credentials(?:\?.*)?$`),
		Methods: []string{http.MethodGet},
	},
}

// isMethodAllowed checks if the request method is allowed for the pattern.
func isMethodAllowed(requestMethod string, allowedMethods []string) bool {
	return slices.Contains(allowedMethods, requestMethod)
}

func MatchPatterns(r *http.Request) (Matched, credentialregistry.PatternType, bool) {
	path := r.URL.Path
	method := r.Method

	for _, p := range patterns {
		if matches := p.Pattern.FindStringSubmatch(path); matches != nil {
			if !isMethodAllowed(method, p.Methods) {
				continue
			}

			vars := map[string]string{}
			for i, name := range p.Pattern.SubexpNames() {
				if i != 0 && name != "" {
					vars[name] = matches[i]
				}
			}
			return Matched{
				Vars: vars,
			}, p.Type, true
		}
	}
	return Matched{}, credentialregistry.PatternTypeUnknown, false
}

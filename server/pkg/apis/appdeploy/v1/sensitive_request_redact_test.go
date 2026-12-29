package v1

import (
	"strings"
	"testing"
)

func TestSensitiveRequestsRedactCredentials(t *testing.T) {
	const secret = "secret-sentinel"
	requests := []interface{ Redact() string }{
		&ResolveApiTokenRouteRequest{Token: secret},
		&ExchangeTokenRequest{JoinToken: secret},
		&ResolveWebAppRouteRequest{AppCode: "app-code", Passport: secret},
	}

	for _, request := range requests {
		if got := request.Redact(); strings.Contains(got, secret) {
			t.Errorf("%T.Redact() leaked a credential: %s", request, got)
		}
	}
}

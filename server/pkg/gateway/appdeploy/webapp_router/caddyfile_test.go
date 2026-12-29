package webapp_router

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGatewayCaddyfile_RoutesCanonicalEnvironmentPrefix(t *testing.T) {
	raw, err := os.ReadFile("../../../../hack/configs/gateway/Caddyfile")
	require.NoError(t, err)

	cfg := string(raw)
	block := caddyfileDirectiveBlock(t, cfg, "handle "+environmentWebAppPrefix+"*")
	require.Contains(t, block, "dify_appdeploy_webapp_router")
	require.Contains(t, block, "reverse_proxy {vars.dify_upstream}")
	require.NotContains(t, cfg, "handle /api/env/* {")
}

func caddyfileDirectiveBlock(t *testing.T, cfg, marker string) string {
	t.Helper()

	start := strings.Index(cfg, marker)
	require.NotEqual(t, -1, start, "missing %s block", marker)

	open := strings.Index(cfg[start:], "{")
	require.NotEqual(t, -1, open, "missing opening brace for %s", marker)
	open += start

	depth := 0
	for i := open; i < len(cfg); i++ {
		switch cfg[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return cfg[start : i+1]
			}
		}
	}

	t.Fatalf("missing closing brace for %s", marker)
	return ""
}

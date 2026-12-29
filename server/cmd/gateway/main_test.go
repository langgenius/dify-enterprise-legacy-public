package main

import (
	"os"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	"github.com/stretchr/testify/require"
)

func TestWorkflowDeploymentPatcherGatewayRoute(t *testing.T) {
	_, err := caddy.GetModule("http.handlers.dify_workflow_deployment_patcher")
	require.NoError(t, err)

	raw, err := os.ReadFile("../../hack/configs/gateway/Caddyfile")
	require.NoError(t, err)

	adapter := caddyconfig.GetAdapter("caddyfile")
	require.NotNil(t, adapter)
	_, _, err = adapter.Adapt(raw, nil)
	require.NoError(t, err)

	config := string(raw)
	routeIndex := strings.Index(config, "handle @workflow_deployment_list {")
	genericRouteIndex := strings.Index(config, "handle /console/api/* {")
	require.NotEqual(t, -1, routeIndex)
	require.NotEqual(t, -1, genericRouteIndex)
	require.Less(t, routeIndex, genericRouteIndex)
	require.Contains(t, config, "method GET")
	require.Contains(t, config, "path_regexp workflow_deployment_list ^/console/api/apps/[^/]+/workflows$")
	require.Contains(t, config, "dify_workflow_deployment_patcher {")
}

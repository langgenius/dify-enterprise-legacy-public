package worker

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestWorkerEnvCarriesTheOutboundProxyUnderDifysOwnNames(t *testing.T) {
	env := workerEnv(forkServerConfig{
		PluginDaemon: "http://plugin-daemon:5002",
		DifyFileAPI:  "http://dify-api:5001",
		SSRFProxy: appdeploy.SSRFProxy{
			HTTPURL:  "http://ssrf-proxy:3128",
			HTTPSURL: "http://ssrf-proxy:3129",
		},
		WorkerExtraEnvs: []string{"APPRUNNER_SLIM_MODE=remote"},
	})

	require.Subset(t, env, []string{
		"APPRUNNER_PLUGIN_DAEMON_BASE_URL=http://plugin-daemon:5002",
		"APPRUNNER_DIFY_FILE_API_BASE_URL=http://dify-api:5001",
		"SSRF_PROXY_ALL_URL=",
		"SSRF_PROXY_HTTP_URL=http://ssrf-proxy:3128",
		"SSRF_PROXY_HTTPS_URL=http://ssrf-proxy:3129",
		"APPRUNNER_SLIM_MODE=remote",
	})
}

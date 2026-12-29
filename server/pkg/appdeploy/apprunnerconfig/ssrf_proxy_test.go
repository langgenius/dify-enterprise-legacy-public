package apprunnerconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestSSRFProxyFromConfig_TrimsEveryURL(t *testing.T) {
	got := SSRFProxyFromConfig(&conf.Server_AppRunner_SsrfProxy{
		AllUrl:   " http://all-proxy:3128 ",
		HttpUrl:  " http://http-proxy:3128 ",
		HttpsUrl: " http://https-proxy:3128 ",
	})

	require.Equal(t, appdeploy.SSRFProxy{
		AllURL:   "http://all-proxy:3128",
		HTTPURL:  "http://http-proxy:3128",
		HTTPSURL: "http://https-proxy:3128",
	}, got)
}

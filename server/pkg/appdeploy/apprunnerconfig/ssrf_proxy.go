package apprunnerconfig

import (
	"strings"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func SSRFProxyFromConfig(input *conf.Server_AppRunner_SsrfProxy) appdeploy.SSRFProxy {
	return appdeploy.SSRFProxy{
		AllURL:   strings.TrimSpace(input.GetAllUrl()),
		HTTPURL:  strings.TrimSpace(input.GetHttpUrl()),
		HTTPSURL: strings.TrimSpace(input.GetHttpsUrl()),
	}
}

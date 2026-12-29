package policy

import conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"

const defaultGRPCWorkerLimit = 8

func grpcWorkerLimit(serverConf *conf.Server) int {
	if serverConf == nil || serverConf.PluginManager == nil {
		return defaultGRPCWorkerLimit
	}
	if v := int(serverConf.PluginManager.GrpcWorkerLimit); v > 0 {
		return v
	}
	return defaultGRPCWorkerLimit
}

package data

import (
	"context"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	v1 "k8s.io/api/core/v1"

	"github.com/google/wire"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	enterpriseEnt "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	pluginEnt "github.com/langgenius/dify-enterprise/pkg/data/plugin_daemon/ent"
	_ "github.com/lib/pq"
)

// ProviderSet is data providers.
// Note: Credential repos are now provided by plugincredential.ProviderSet
var ProviderSet = wire.NewSet(
	NewData,
	NewTelemetryRepo,
	NewDPInformer,
	NewPodInformer,
	NewPluginEntClient,
	NewEnterpriseEntClient,
	NewDifyEntClient,
	NewModelCredentialJobStore,
	NewModelCredentialActivator,
)

// Data .
type Data struct {
	enterpriseClient *enterpriseEnt.Client
	pluginClient     *pluginEnt.Client
}

func NewPluginEntClient(c *conf.Data) (data.PluginClient, func(), error) {
	pluginDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.PluginDb)
	if err != nil {
		return nil, nil, err
	}
	ret, err := data.NewPluginClient(pluginDataSource)
	if err != nil {
		return nil, nil, err
	}
	return ret, func() {

	}, nil
}

func NewEnterpriseEntClient(c *conf.Data) (data.EnterpriseClient, func(), error) {
	enterpriseDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.EnterpriseDb)
	if err != nil {
		return nil, nil, err
	}
	ret, err := data.NewEnterpriseClient(enterpriseDataSource)
	if err != nil {
		return nil, nil, err
	}
	return ret, func() {
	}, nil
}

func NewDifyEntClient(c *conf.Data) (data.DifyClient, func(), error) {
	difyDataSource, err := common.ConfigFromDbInstance(c.DbInstance, c.DifyDb)
	if err != nil {
		return nil, nil, err
	}
	ret, err := data.NewDifyClient(difyDataSource)
	if err != nil {
		return nil, nil, err
	}
	return ret, func() {

	}, nil
}

// NewData .
func NewData(enterpriseClient data.EnterpriseClient, pluginDaemonClient data.PluginClient) (*Data, func(), error) {
	ret := &Data{
		enterpriseClient: enterpriseClient,
		pluginClient:     pluginDaemonClient,
	}
	return ret, func() {
		ret.enterpriseClient.Close()
		ret.pluginClient.Close()
	}, nil
}

func NewDPInformer(mgr *informers.InformerManager, c *conf.Server, features *common.Environment) (informers.GenericInformer[*plugincrdv1.DifyPlugin], error) {
	if !features.K8S.Enabled {
		return informers.GetNoopGenericInformer[*plugincrdv1.DifyPlugin](), nil
	}
	return informers.GetOrCreateInformer[*plugincrdv1.DifyPlugin](
		context.Background(),
		mgr,
		informers.DefaultInformerConfig(informers.GVRDifyPlugin()).WithNamespace(c.PluginManager.Namespace))
}

func NewPodInformer(mgr *informers.InformerManager, c *conf.Server, features *common.Environment) (informers.GenericInformer[*v1.Pod], error) {
	if !features.K8S.Enabled {
		return informers.GetNoopGenericInformer[*v1.Pod](), nil
	}
	informer, err := informers.GetOrCreateInformer[*v1.Pod](
		context.Background(),
		mgr,
		informers.DefaultInformerConfig(informers.GVRPod()).WithNamespace(c.PluginManager.Namespace))
	if err != nil {
		return nil, err
	}
	return informer, nil
}

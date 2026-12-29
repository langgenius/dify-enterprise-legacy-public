package plugincrd

import (
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
	"k8s.io/client-go/rest"
)

func NewDPClientSet(cfg *rest.Config) (*versioned.Clientset, error) {
	return versioned.NewForConfig(cfg)
}

var ProviderSet = wire.NewSet(
	NewPluginResourceManager,
	NewPluginWatcher,
	NewDPClientSet,
)

package kube

import (
	"github.com/google/wire"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/kube/podlogs"
	"github.com/langgenius/dify-enterprise/pkg/util/k8senv"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

func NewRestConfig(features *common.Environment) (*rest.Config, error) {
	if !features.K8S.Enabled {
		return &rest.Config{}, nil
	}
	cfg, err := k8senv.K8sConfig()
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

func NewClientSet(cfg *rest.Config, features *common.Environment) (*kubernetes.Clientset, error) {
	if !features.K8S.Enabled {
		return &kubernetes.Clientset{}, nil
	}
	return kubernetes.NewForConfig(cfg)
}

func NewInformerManager(cfg *rest.Config, features *common.Environment) *informers.InformerManager {
	return informers.NewInformerManager(cfg)
}

var (
	ProviderSet = wire.NewSet(
		NewRestConfig,
		NewClientSet,
		NewInformerManager,
		podlogs.NewPodLogUsecase,
	)
)

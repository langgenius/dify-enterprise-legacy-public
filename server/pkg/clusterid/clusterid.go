package clusterid

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"

	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

const (
	appKey        = "2ciUvhhvUUic2"
	productIDPath = "/sys/class/dmi/id/product_uuid"
)

var (
	ErrMachineIDGenerate = errors.New("fetch machine id error")
	ErrK8sModeIDFetech   = errors.New("fetch machine id in k8s mode error")
	ErrNamespaceEnv      = errors.New("can't find env POD_NAMESPACE, check the deployment yaml configuration, Ensure spec.template.spec.containers.env includes: { name: POD_NAMESPACE, valueFrom: { fieldRef: { fieldPath: metadata.namespace } } }")
)

func RunInK8sCluster() bool {
	return os.Getenv("KUBERNETES_SERVICE_HOST") != ""
}

func K8sClusterKubeSystemSVCID() (string, error) {
	ctx := context.Background()
	config, err := rest.InClusterConfig()
	if err != nil {
		return "", err
	}
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return "", nil
	}

	svc, err := clientset.CoreV1().Services("default").Get(ctx, "kubernetes", v1.GetOptions{})
	if err != nil {
		return "", err
	}

	return protect(appKey, string(svc.GetUID())), nil
}

func K8sNamespaceID() (string, error) {
	ctx := context.Background()
	config, err := rest.InClusterConfig()
	if err != nil {
		return "", err
	}
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return "", nil
	}
	podNs := os.Getenv("POD_NAMESPACE")
	if podNs == "" {
		return "", ErrNamespaceEnv
	}
	ns, err := clientset.CoreV1().Namespaces().Get(ctx, podNs, v1.GetOptions{})
	if err != nil {
		return "", err
	}
	return protect(appKey, string(ns.GetUID())), nil
}

func NodeID() (string, error) {
	if os.Getenv("DIFY_ENTERPRISE_FAKE_NID") != "" {
		return "fake_node_id", nil
	}
	productID, err := os.ReadFile(productIDPath)
	if err != nil {
		slog.Error("generate machine id error", "error", err)
		return "", ErrMachineIDGenerate
	}
	mid := string(productID)
	if mid == "" {
		slog.Error("unable to find anchor point to determine machine information")
		return "", ErrMachineIDGenerate
	}
	return protect(appKey, mid), nil
}

func protect(appID, id string) string {
	mac := hmac.New(sha256.New, []byte(id))
	mac.Write([]byte(appID))
	return fmt.Sprintf("%x", mac.Sum(nil))
}

func ClusterID() (string, string, error) {
	var nid string
	var err error
	var mode = "Standalone"
	if RunInK8sCluster() {
		mode = "K8s-ns"
		nid, err = K8sNamespaceID()
		if err != nil {
			return "", "", err
		}
		return mode, nid, nil
	}
	nid, err = NodeID()
	if err != nil {
		return "", "", err
	}
	return mode, nid, nil
}

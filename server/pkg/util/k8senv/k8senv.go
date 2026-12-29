package k8senv

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/transport"
	"k8s.io/client-go/util/homedir"
)

// tokenCachePeriod is the duration to cache the token, matching client-go's
// fileTokenSource period. The operator is responsible for rotating the token
// ahead of time before it expires.
const tokenCachePeriod = time.Minute

func RunInK8sCluster() bool {
	if os.Getenv("USE_OTHER_CLUSTER") != "" {
		return false
	}
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	return false
}

func PodNamespace() string {
	return strings.TrimSpace(os.Getenv("POD_NAMESPACE"))
}

func NewK8sClient() (*kubernetes.Clientset, error) {
	config, err := K8sConfig()
	if err != nil {
		return nil, err
	}
	return kubernetes.NewForConfig(config)
}

// watch changes of the kubeconfig file and reload the config
func getKubeConfigReloadingWrapper(path string) transport.WrapperFunc {
	return func(rt http.RoundTripper) http.RoundTripper {
		return &kubeConfigReloadingRoundTripper{
			path: path,
			rt:   rt,
		}
	}
}

// kubeConfigReloadingRoundTripper provides a periodic refresh of the token.
// note that 401 is not a retryable error
// thus we need to ensure that the token is always valid, given that it's
// properly rotated by the operator.
type kubeConfigReloadingRoundTripper struct {
	path        string
	rt          http.RoundTripper
	mu          sync.RWMutex
	token       string
	tokenExpiry time.Time
}

func (r *kubeConfigReloadingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	token, err := r.getToken()
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	return r.rt.RoundTrip(req)
}

func (r *kubeConfigReloadingRoundTripper) getToken() (string, error) {
	now := time.Now()
	r.mu.RLock()
	token, expiry := r.token, r.tokenExpiry
	r.mu.RUnlock()

	if token != "" && expiry.After(now) {
		return token, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	// Double-check after acquiring write lock
	if r.token != "" && r.tokenExpiry.After(now) {
		return r.token, nil
	}

	config, err := clientcmd.BuildConfigFromFlags("", r.path)
	if err != nil {
		return "", err
	}

	if config.BearerToken != "" {
		r.token = config.BearerToken
	} else if config.BearerTokenFile != "" {
		tokenBytes, err := os.ReadFile(config.BearerTokenFile)
		if err != nil {
			return "", err
		}
		r.token = strings.TrimSpace(string(tokenBytes))
	}
	r.tokenExpiry = time.Now().Add(tokenCachePeriod)
	return r.token, nil
}

func K8sConfig() (*rest.Config, error) {
	if RunInK8sCluster() {
		return rest.InClusterConfig()
	}
	home := homedir.HomeDir()
	configPath := filepath.Join(home, ".kube", "config")
	return FromKubeConfig(configPath)
}

func isTokenBased(config *rest.Config) bool {
	return config.BearerToken != "" || config.BearerTokenFile != ""
}

func FromKubeConfig(path string) (*rest.Config, error) {
	config, err := clientcmd.BuildConfigFromFlags("", path)
	if err != nil {
		return nil, err
	}
	if isTokenBased(config) {
		config.Wrap(
			getKubeConfigReloadingWrapper(path),
		)
	}
	return config, nil
}

//go:build !action

package injection

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
)

// startAPIServer runs envtest with the generated DifyPlugin CRD, so stored
// objects go through its schema defaults and pruning. Binaries come from
// `make setup-envtest` (server/bin/k8s) or KUBEBUILDER_ASSETS.
func startAPIServer(t *testing.T) *rest.Config {
	t.Helper()
	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{filepath.Join("..", "..", "..", "hack", "deploys", "plugincrd")},
		ErrorIfCRDPathMissing: true,
	}
	binDir := filepath.Join("..", "..", "..", "bin", "k8s")
	if entries, err := os.ReadDir(binDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				env.BinaryAssetsDirectory = filepath.Join(binDir, e.Name())
				break
			}
		}
	}
	cfg, err := env.Start()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, env.Stop()) })
	return cfg
}

// If what the API server stores looked like drift, every connector restart
// would roll out every plugin.
func TestApplyToPlugins_StoredInjectionsAreNotDrift(t *testing.T) {
	ctx := context.Background()
	client, err := pluginClient.NewForConfig(startAPIServer(t))
	require.NoError(t, err)
	plugins := client.EnterpriseV1().DifyPlugins("default")

	_, err = plugins.Create(ctx, &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "stored", Namespace: "default"},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild: true,
			Runner: plugincrdv1.Runner{
				Name:      plugincrdv1.RunnerK8s,
				DaemonURL: "http://daemon",
				K8sPod:    plugincrdv1.K8sPod{Image: "plugin:1.0.0", Replica: 1},
			},
		},
	}, metav1.CreateOptions{})
	require.NoError(t, err)

	read := func() *plugincrdv1.DifyPlugin {
		p, err := plugins.Get(ctx, "stored", metav1.GetOptions{})
		require.NoError(t, err)
		return p
	}

	patched, err := ApplyToPlugins(ctx, client, []*plugincrdv1.DifyPlugin{read()}, corpInjections())
	require.NoError(t, err)
	require.Equal(t, 1, patched)
	applied := read()
	require.NotNil(t, applied.Spec.RolloutTime)

	patched, err = ApplyToPlugins(ctx, client, []*plugincrdv1.DifyPlugin{applied}, corpInjections())
	require.NoError(t, err)
	assert.Zero(t, patched)
	assert.Equal(t, applied.ResourceVersion, read().ResourceVersion, "a matching CR must not be written")
}

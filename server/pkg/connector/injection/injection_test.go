package injection

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned/fake"
)

const testNamespace = "dify"

func newPlugin(name, runner string, injections []plugincrdv1.PodInjection) *plugincrdv1.DifyPlugin {
	return &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{Name: runner, K8sPod: plugincrdv1.K8sPod{Injections: injections}},
		},
	}
}

func corpInjections() []plugincrdv1.PodInjection {
	return FromConf(&config.Bootstrap{CustomCa: &config.CustomCA{ExistingSecret: "corp-ca"}})
}

func getPlugin(t *testing.T, client *fake.Clientset, name string) *plugincrdv1.DifyPlugin {
	t.Helper()
	p, err := client.EnterpriseV1().DifyPlugins(testNamespace).Get(context.Background(), name, metav1.GetOptions{})
	require.NoError(t, err)
	return p
}

func TestApplyToPlugins_AddsInjectionsAndSchedulesRollout(t *testing.T) {
	stale := corpInjections()
	stale[0].Volumes[0].Secret.SecretName = "old-ca"
	plugins := []*plugincrdv1.DifyPlugin{
		newPlugin("missing", plugincrdv1.RunnerK8s, nil),
		newPlugin("stale", plugincrdv1.RunnerK8s, stale),
		newPlugin("current", plugincrdv1.RunnerK8s, corpInjections()),
		newPlugin("lambda", plugincrdv1.RunnerLambda, nil),
	}
	client := fake.NewSimpleClientset(plugins[0], plugins[1], plugins[2], plugins[3])

	patched, err := ApplyToPlugins(context.Background(), client, plugins, corpInjections())
	require.NoError(t, err)
	assert.Equal(t, 2, patched)

	for _, name := range []string{"missing", "stale"} {
		p := getPlugin(t, client, name)
		assert.Equal(t, corpInjections(), p.Spec.Runner.K8sPod.Injections, name)
		assert.NotNil(t, p.Spec.RolloutTime, name)
	}
	for _, name := range []string{"current", "lambda"} {
		assert.Nil(t, getPlugin(t, client, name).Spec.RolloutTime, "%s must not be restarted", name)
	}
	assert.Nil(t, getPlugin(t, client, "lambda").Spec.Runner.K8sPod.Injections)
}

func TestApplyToPlugins_RemovesInjectionsWhenDisabled(t *testing.T) {
	plugins := []*plugincrdv1.DifyPlugin{
		newPlugin("with-ca", plugincrdv1.RunnerK8s, corpInjections()),
		newPlugin("without-ca", plugincrdv1.RunnerK8s, nil),
	}
	client := fake.NewSimpleClientset(plugins[0], plugins[1])

	patched, err := ApplyToPlugins(context.Background(), client, plugins, FromConf(&config.Bootstrap{}))
	require.NoError(t, err)
	assert.Equal(t, 1, patched)

	withCA := getPlugin(t, client, "with-ca")
	assert.Empty(t, withCA.Spec.Runner.K8sPod.Injections)
	assert.NotNil(t, withCA.Spec.RolloutTime)
	assert.Nil(t, getPlugin(t, client, "without-ca").Spec.RolloutTime)
}

func TestApplyToPlugins_SkipsDeletedPluginsAndKeepsGoing(t *testing.T) {
	gone := newPlugin("gone", plugincrdv1.RunnerK8s, nil)
	live := newPlugin("live", plugincrdv1.RunnerK8s, nil)
	client := fake.NewSimpleClientset(live)

	patched, err := ApplyToPlugins(context.Background(), client, []*plugincrdv1.DifyPlugin{gone, live}, corpInjections())
	require.NoError(t, err)
	assert.Equal(t, 1, patched)
	assert.Equal(t, corpInjections(), getPlugin(t, client, "live").Spec.Runner.K8sPod.Injections)
}

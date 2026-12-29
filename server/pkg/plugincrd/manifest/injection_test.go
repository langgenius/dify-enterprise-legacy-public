package manifest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

func newK8sRunnerPlugin(injections []plugincrdv1.PodInjection, env ...corev1.EnvVar) *plugincrdv1.DifyPlugin {
	runAsNonRoot := true
	return &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "plugin-a", Namespace: "dify"},
		Spec: plugincrdv1.DifyPluginSpec{
			Runner: plugincrdv1.Runner{
				Name:      plugincrdv1.RunnerK8s,
				DaemonURL: "http://daemon",
				K8sPod: plugincrdv1.K8sPod{
					Image:      "registry.example.com/plugin-a:1.0.0",
					Replica:    1,
					Env:        env,
					Injections: injections,
				},
			},
			Resources: corev1.ResourceRequirements{
				Limits: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("512Mi")},
			},
			SecurityContext: &corev1.SecurityContext{RunAsNonRoot: &runAsNonRoot},
		},
	}
}

func proxyConfigInjection() plugincrdv1.PodInjection {
	return plugincrdv1.PodInjection{
		Name: "proxy-config",
		InitContainers: []corev1.Container{{
			Name:    "init-proxy-config",
			Image:   "busybox",
			Command: []string{"sh", "-c", "cp /src/* /dst/"},
		}},
		Volumes: []corev1.Volume{{
			Name:         "proxy-config",
			VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
		}},
		VolumeMounts: []corev1.VolumeMount{{Name: "proxy-config", MountPath: "/etc/proxy", ReadOnly: true}},
		Env:          []corev1.EnvVar{{Name: "PROXY_CONFIG", Value: "/etc/proxy/config"}},
	}
}

func generateDeployment(t *testing.T, plg *plugincrdv1.DifyPlugin) *appsv1.Deployment {
	t.Helper()
	d, err := (&manifestGenerator{}).GenerateDeployment(context.Background(), plg)
	require.NoError(t, err)
	return d
}

func findContainer(t *testing.T, containers []corev1.Container, name string) corev1.Container {
	t.Helper()
	for _, c := range containers {
		if c.Name == name {
			return c
		}
	}
	require.FailNowf(t, "container not found", "name=%s", name)
	return corev1.Container{}
}

// effectiveEnv mirrors kubelet: the last entry for a name wins.
func effectiveEnv(env []corev1.EnvVar) map[string]string {
	res := make(map[string]string, len(env))
	for _, e := range env {
		res[e.Name] = e.Value
	}
	return res
}

func TestGenerateDeployment_WithoutInjectionsLeavesPodUntouched(t *testing.T) {
	podSpec := generateDeployment(t, newK8sRunnerPlugin(nil)).Spec.Template.Spec

	assert.Empty(t, podSpec.InitContainers)
	assert.Len(t, podSpec.Volumes, 3)
	assert.Empty(t, findContainer(t, podSpec.Containers, DifyPluginContainerName).VolumeMounts)
}

func TestGenerateDeployment_AppliesInjectionToPluginContainerOnly(t *testing.T) {
	plg := newK8sRunnerPlugin([]plugincrdv1.PodInjection{proxyConfigInjection()})
	podSpec := generateDeployment(t, plg).Spec.Template.Spec

	require.Len(t, podSpec.InitContainers, 1)
	initC := podSpec.InitContainers[0]
	assert.Equal(t, "init-proxy-config", initC.Name)
	assert.Equal(t, plg.Spec.SecurityContext, initC.SecurityContext, "inherits the plugin security context")
	assert.Equal(t, plg.Spec.Resources, initC.Resources, "inherits the plugin resources")
	assert.Contains(t, podSpec.Volumes, proxyConfigInjection().Volumes[0])

	plugin := findContainer(t, podSpec.Containers, DifyPluginContainerName)
	assert.Equal(t, proxyConfigInjection().VolumeMounts, plugin.VolumeMounts)
	env := effectiveEnv(plugin.Env)
	assert.Equal(t, "/etc/proxy/config", env["PROXY_CONFIG"])
	assert.Equal(t, "http://daemon", env["DIFY_PLUGIN_DAEMON_URL"])

	gateway := findContainer(t, podSpec.Containers, "dify-plugin-gateway")
	assert.Empty(t, gateway.Env)
	assert.Len(t, gateway.VolumeMounts, 3)
}

func TestGenerateDeployment_InjectionKeepsExplicitInitContainerSettings(t *testing.T) {
	inj := proxyConfigInjection()
	runAsUser := int64(1000)
	inj.InitContainers[0].SecurityContext = &corev1.SecurityContext{RunAsUser: &runAsUser}
	inj.InitContainers[0].Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m")},
	}

	initC := generateDeployment(t, newK8sRunnerPlugin([]plugincrdv1.PodInjection{inj})).Spec.Template.Spec.InitContainers[0]
	assert.Equal(t, inj.InitContainers[0].SecurityContext, initC.SecurityContext)
	assert.Equal(t, inj.InitContainers[0].Resources, initC.Resources)
}

func TestGenerateDeployment_PluginEnvOverridesInjectedEnv(t *testing.T) {
	plg := newK8sRunnerPlugin([]plugincrdv1.PodInjection{proxyConfigInjection()},
		corev1.EnvVar{Name: "PROXY_CONFIG", Value: "/opt/own"},
	)
	plugin := findContainer(t, generateDeployment(t, plg).Spec.Template.Spec.Containers, DifyPluginContainerName)

	assert.Equal(t, "/opt/own", effectiveEnv(plugin.Env)["PROXY_CONFIG"])
}

func TestGenerateDeployment_RejectsConflictingInjections(t *testing.T) {
	builtinVolume := proxyConfigInjection()
	builtinVolume.Volumes[0].Name = "nginx-cache"

	second := proxyConfigInjection()
	second.Name = "proxy-config-2"
	second.Volumes = nil

	tests := []struct {
		name       string
		injections []plugincrdv1.PodInjection
		wantErr    string
	}{
		{
			name:       "volume clashes with built-in volume",
			injections: []plugincrdv1.PodInjection{builtinVolume},
			wantErr:    `injection "proxy-config": volume "nginx-cache" already exists`,
		},
		{
			name:       "init container name reused across injections",
			injections: []plugincrdv1.PodInjection{proxyConfigInjection(), second},
			wantErr:    `injection "proxy-config-2": init container "init-proxy-config" already exists`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := (&manifestGenerator{}).GenerateDeployment(context.Background(), newK8sRunnerPlugin(tt.injections))
			require.ErrorIs(t, err, ErrInvalidInjection)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

package plugincrd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

func TestApplyConfig(t *testing.T) {
	// Helper function to create int pointer
	intPtr := func(i int) *int {
		return &i
	}

	// Helper function to create ResourceRequirements
	createResourceRequirements := func(cpuReq, memReq, cpuLimit, memLimit string) corev1.ResourceRequirements {
		resources := corev1.ResourceRequirements{
			Requests: corev1.ResourceList{},
			Limits:   corev1.ResourceList{},
		}
		if cpuReq != "" {
			resources.Requests[corev1.ResourceCPU] = resource.MustParse(cpuReq)
		}
		if memReq != "" {
			resources.Requests[corev1.ResourceMemory] = resource.MustParse(memReq)
		}
		if cpuLimit != "" {
			resources.Limits[corev1.ResourceCPU] = resource.MustParse(cpuLimit)
		}
		if memLimit != "" {
			resources.Limits[corev1.ResourceMemory] = resource.MustParse(memLimit)
		}
		return resources
	}

	// Helper function to create a base DifyPlugin
	createBaseDifyPlugin := func() *plugincrdv1.DifyPlugin {
		return &plugincrdv1.DifyPlugin{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-plugin",
				Namespace: "default",
			},
			Spec: plugincrdv1.DifyPluginSpec{
				Resources: createResourceRequirements("100m", "128Mi", "200m", "256Mi"),
				Runner: plugincrdv1.Runner{
					K8sPod: plugincrdv1.K8sPod{
						Image:   "test-image:latest",
						Replica: 2,
						Env: []corev1.EnvVar{
							{Name: "EXISTING_VAR", Value: "existing_value"},
							{Name: "ANOTHER_VAR", Value: "another_value"},
						},
					},
				},
			},
		}
	}

	testCases := []struct {
		name         string
		inputPlugin  *plugincrdv1.DifyPlugin
		config       PluginConfig
		expectedSpec plugincrdv1.DifyPluginSpec
		description  string
	}{
		{
			name:        "Test replica update",
			inputPlugin: createBaseDifyPlugin(),
			config: PluginConfig{
				Resources: nil,
				Replicas:  intPtr(5),
				Env:       nil,
			},
			expectedSpec: func() plugincrdv1.DifyPluginSpec {
				spec := createBaseDifyPlugin().Spec
				spec.Runner.K8sPod.Replica = 5
				return spec
			}(),
			description: "Only replicas should be updated when replicas are provided",
		},
		{
			name:        "Test env list update",
			inputPlugin: createBaseDifyPlugin(),
			config: PluginConfig{
				Resources: nil,
				Replicas:  nil,
				Env: &[]corev1.EnvVar{
					{Name: "NEW_VAR", Value: "new_value"},
					{Name: "API_KEY", Value: "secret123"},
				},
			},
			expectedSpec: func() plugincrdv1.DifyPluginSpec {
				spec := createBaseDifyPlugin().Spec
				spec.Runner.K8sPod.Env = []corev1.EnvVar{
					{Name: "NEW_VAR", Value: "new_value"},
					{Name: "API_KEY", Value: "secret123"},
				}
				return spec
			}(),
			description: "Only environment variables should be updated when env is provided",
		},
		{
			name:        "Test all resource update",
			inputPlugin: createBaseDifyPlugin(),
			config: PluginConfig{
				Resources: func() *corev1.ResourceRequirements {
					r := createResourceRequirements("500m", "512Mi", "1000m", "1Gi")
					return &r
				}(),
				Replicas: nil,
				Env:      nil,
			},
			expectedSpec: func() plugincrdv1.DifyPluginSpec {
				spec := createBaseDifyPlugin().Spec
				spec.Resources = createResourceRequirements("500m", "512Mi", "1000m", "1Gi")
				return spec
			}(),
			description: "All resource requirements should be updated when resources are provided",
		},
		{
			name:        "Test no resource update",
			inputPlugin: createBaseDifyPlugin(),
			config: PluginConfig{
				Resources: nil,
				Replicas:  intPtr(3),
				Env:       nil,
			},
			expectedSpec: func() plugincrdv1.DifyPluginSpec {
				spec := createBaseDifyPlugin().Spec
				spec.Runner.K8sPod.Replica = 3
				// Resources should remain unchanged
				return spec
			}(),
			description: "Resources should remain unchanged when not provided in config",
		},
		{
			name:        "Test partial resource update (CPU only)",
			inputPlugin: createBaseDifyPlugin(),
			config: PluginConfig{
				Resources: &corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU: resource.MustParse("300m"),
					},
				},
				Replicas: nil,
				Env:      nil,
			},
			expectedSpec: func() plugincrdv1.DifyPluginSpec {
				spec := createBaseDifyPlugin().Spec
				// Only CPU should be updated, but the original function replaces the entire Resources
				// This demonstrates the current behavior - the entire Resources field is replaced
				spec.Resources = corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU: resource.MustParse("300m"),
					},
				}
				return spec
			}(),
			description: "When partial resource config is provided, entire Resources field is replaced (current behavior)",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			result := applyConfig(tc.inputPlugin, tc.config)

			// Assert
			require.NotNil(t, result, "Result should not be nil")

			// Use deep equality to check the entire spec matches expected
			assert.Equal(t, tc.expectedSpec, result.Spec, tc.description)
		})
	}
}

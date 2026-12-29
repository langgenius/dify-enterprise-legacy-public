package server

import (
	"encoding/base64"
	"testing"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestUnmarshalAffinity(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected *v1.Affinity
		wantNil  bool
	}{
		{
			name: "valid affinity YAML",
			input: func() string {
				affinity := &v1.Affinity{
					NodeAffinity: &v1.NodeAffinity{
						RequiredDuringSchedulingIgnoredDuringExecution: &v1.NodeSelector{
							NodeSelectorTerms: []v1.NodeSelectorTerm{
								{
									MatchExpressions: []v1.NodeSelectorRequirement{
										{
											Key:      "kubernetes.io/arch",
											Operator: v1.NodeSelectorOpIn,
											Values:   []string{"amd64"},
										},
									},
								},
							},
						},
					},
				}
				yamlData, _ := yaml.Marshal(affinity)
				return base64.StdEncoding.EncodeToString(yamlData)
			}(),
			expected: &v1.Affinity{
				NodeAffinity: &v1.NodeAffinity{
					RequiredDuringSchedulingIgnoredDuringExecution: &v1.NodeSelector{
						NodeSelectorTerms: []v1.NodeSelectorTerm{
							{
								MatchExpressions: []v1.NodeSelectorRequirement{
									{
										Key:      "kubernetes.io/arch",
										Operator: v1.NodeSelectorOpIn,
										Values:   []string{"amd64"},
									},
								},
							},
						},
					},
				},
			},
			wantNil: false,
		},
		{
			name:     "empty affinity",
			input:    base64.StdEncoding.EncodeToString([]byte("{}")),
			expected: &v1.Affinity{},
			wantNil:  false,
		},
		{
			name:     "invalid base64",
			input:    "invalid-base64!@#",
			expected: nil,
			wantNil:  true,
		},
		{
			name:     "invalid YAML",
			input:    base64.StdEncoding.EncodeToString([]byte("invalid: yaml: content: [")),
			expected: &v1.Affinity{},
			wantNil:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := unmarshalAffinity(tt.input)

			if tt.wantNil {
				assert.Nil(t, result)
			} else {
				require.NotNil(t, result)
				if tt.expected.NodeAffinity != nil && result.NodeAffinity != nil {
					// Check the main structure matches
					if tt.expected.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution != nil {
						require.NotNil(t, result.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution)
						assert.Equal(t, len(tt.expected.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms),
							len(result.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms))

						if len(tt.expected.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms) > 0 {
							expectedTerm := tt.expected.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0]
							resultTerm := result.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0]

							assert.Equal(t, len(expectedTerm.MatchExpressions), len(resultTerm.MatchExpressions))
							if len(expectedTerm.MatchExpressions) > 0 {
								assert.Equal(t, expectedTerm.MatchExpressions[0].Key, resultTerm.MatchExpressions[0].Key)
								assert.Equal(t, expectedTerm.MatchExpressions[0].Operator, resultTerm.MatchExpressions[0].Operator)
								assert.Equal(t, expectedTerm.MatchExpressions[0].Values, resultTerm.MatchExpressions[0].Values)
							}
						}
					}
				}
				if tt.expected.PodAffinity != nil {
					assert.Equal(t, tt.expected.PodAffinity, result.PodAffinity)
				}
				if tt.expected.PodAntiAffinity != nil {
					assert.Equal(t, tt.expected.PodAntiAffinity, result.PodAntiAffinity)
				}
			}
		})
	}
}

func TestUnmarshalTolerations(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []v1.Toleration
		wantNil  bool
	}{
		{
			name: "valid tolerations",
			input: func() string {
				tolerations := []v1.Toleration{
					{
						Key:      "node.kubernetes.io/not-ready",
						Operator: v1.TolerationOpExists,
						Effect:   v1.TaintEffectNoExecute,
					},
					{
						Key:      "node.kubernetes.io/unreachable",
						Operator: v1.TolerationOpExists,
						Effect:   v1.TaintEffectNoExecute,
					},
				}
				yamlData, _ := yaml.Marshal(tolerations)
				return base64.StdEncoding.EncodeToString(yamlData)
			}(),
			expected: []v1.Toleration{
				{
					Key:      "node.kubernetes.io/not-ready",
					Operator: v1.TolerationOpExists,
					Effect:   v1.TaintEffectNoExecute,
				},
				{
					Key:      "node.kubernetes.io/unreachable",
					Operator: v1.TolerationOpExists,
					Effect:   v1.TaintEffectNoExecute,
				},
			},
			wantNil: false,
		},
		{
			name:     "empty tolerations",
			input:    base64.StdEncoding.EncodeToString([]byte("[]")),
			expected: []v1.Toleration{},
			wantNil:  false,
		},
		{
			name:     "invalid base64",
			input:    "invalid-base64!@#",
			expected: nil,
			wantNil:  true,
		},
		{
			name:     "invalid YAML",
			input:    base64.StdEncoding.EncodeToString([]byte("invalid: yaml: [")),
			expected: nil,
			wantNil:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := unmarshalTolerations(tt.input)

			if tt.wantNil {
				assert.Nil(t, result)
			} else {
				assert.Equal(t, tt.expected, result)
			}
		})
	}
}

func TestUnmarshalSecurityContext(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected *v1.SecurityContext
		wantNil  bool
	}{
		{
			name: "valid security context",
			input: func() string {
				runAsUser := int64(1000)
				runAsGroup := int64(1000)
				runAsNonRoot := true
				securityContext := &v1.SecurityContext{
					RunAsUser:    &runAsUser,
					RunAsGroup:   &runAsGroup,
					RunAsNonRoot: &runAsNonRoot,
				}
				yamlData, _ := yaml.Marshal(securityContext)
				return base64.StdEncoding.EncodeToString(yamlData)
			}(),
			expected: func() *v1.SecurityContext {
				runAsUser := int64(1000)
				runAsGroup := int64(1000)
				runAsNonRoot := true
				return &v1.SecurityContext{
					RunAsUser:    &runAsUser,
					RunAsGroup:   &runAsGroup,
					RunAsNonRoot: &runAsNonRoot,
				}
			}(),
			wantNil: false,
		},
		{
			name:     "empty security context",
			input:    base64.StdEncoding.EncodeToString([]byte("{}")),
			expected: &v1.SecurityContext{},
			wantNil:  false,
		},
		{
			name:     "invalid base64",
			input:    "invalid-base64!@#",
			expected: nil,
			wantNil:  true,
		},
		{
			name:     "invalid YAML",
			input:    base64.StdEncoding.EncodeToString([]byte("invalid: yaml: content: [")),
			expected: &v1.SecurityContext{},
			wantNil:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := unmarshalSecurityContext(tt.input)

			if tt.wantNil {
				assert.Nil(t, result)
			} else {
				require.NotNil(t, result)
				if tt.expected.RunAsUser != nil && result.RunAsUser != nil {
					assert.Equal(t, *tt.expected.RunAsUser, *result.RunAsUser)
				}
				if tt.expected.RunAsGroup != nil && result.RunAsGroup != nil {
					assert.Equal(t, *tt.expected.RunAsGroup, *result.RunAsGroup)
				}
				if tt.expected.RunAsNonRoot != nil && result.RunAsNonRoot != nil {
					assert.Equal(t, *tt.expected.RunAsNonRoot, *result.RunAsNonRoot)
				}
			}
		})
	}
}

func TestReadResources(t *testing.T) {
	tests := []struct {
		name     string
		input    *config.PluginScheduleInfo
		expected v1.ResourceRequirements
	}{
		{
			name:  "nil limits and requests - use defaults",
			input: &config.PluginScheduleInfo{},
			expected: v1.ResourceRequirements{
				Limits: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("1000m"),
					v1.ResourceMemory: resource.MustParse("500Mi"),
				},
				Requests: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("100m"),
					v1.ResourceMemory: resource.MustParse("50Mi"),
				},
			},
		},
		{
			name: "custom limits and requests",
			input: &config.PluginScheduleInfo{
				Limits: &config.Resources{
					Cpu:    "2000m",
					Memory: "1Gi",
				},
				Requests: &config.Resources{
					Cpu:    "500m",
					Memory: "256Mi",
				},
			},
			expected: v1.ResourceRequirements{
				Limits: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("2000m"),
					v1.ResourceMemory: resource.MustParse("1Gi"),
				},
				Requests: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("500m"),
					v1.ResourceMemory: resource.MustParse("256Mi"),
				},
			},
		},
		{
			name: "only limits specified",
			input: &config.PluginScheduleInfo{
				Limits: &config.Resources{
					Cpu:    "1500m",
					Memory: "750Mi",
				},
			},
			expected: v1.ResourceRequirements{
				Limits: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("1500m"),
					v1.ResourceMemory: resource.MustParse("750Mi"),
				},
				Requests: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("100m"),
					v1.ResourceMemory: resource.MustParse("50Mi"),
				},
			},
		},
		{
			name: "only requests specified",
			input: &config.PluginScheduleInfo{
				Requests: &config.Resources{
					Cpu:    "200m",
					Memory: "128Mi",
				},
			},
			expected: v1.ResourceRequirements{
				Limits: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("1000m"),
					v1.ResourceMemory: resource.MustParse("500Mi"),
				},
				Requests: v1.ResourceList{
					v1.ResourceCPU:    resource.MustParse("200m"),
					v1.ResourceMemory: resource.MustParse("128Mi"),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := readResources(tt.input)

			assert.True(t, tt.expected.Limits[v1.ResourceCPU].Equal(result.Limits[v1.ResourceCPU]),
				"CPU limits should match: expected %v, got %v",
				tt.expected.Limits[v1.ResourceCPU], result.Limits[v1.ResourceCPU])

			assert.True(t, tt.expected.Limits[v1.ResourceMemory].Equal(result.Limits[v1.ResourceMemory]),
				"Memory limits should match: expected %v, got %v",
				tt.expected.Limits[v1.ResourceMemory], result.Limits[v1.ResourceMemory])

			assert.True(t, tt.expected.Requests[v1.ResourceCPU].Equal(result.Requests[v1.ResourceCPU]),
				"CPU requests should match: expected %v, got %v",
				tt.expected.Requests[v1.ResourceCPU], result.Requests[v1.ResourceCPU])

			assert.True(t, tt.expected.Requests[v1.ResourceMemory].Equal(result.Requests[v1.ResourceMemory]),
				"Memory requests should match: expected %v, got %v",
				tt.expected.Requests[v1.ResourceMemory], result.Requests[v1.ResourceMemory])
		})
	}
}

func TestCtxPath(t *testing.T) {
	tests := []struct {
		name       string
		bucket     string
		pathPrefix string
		plgId      string
		expected   string
	}{
		{
			name:       "basic path construction without prefix",
			bucket:     "my-bucket",
			pathPrefix: "",
			plgId:      "plugin-123",
			expected:   "my-bucket/connector_build_caches/plugin-123.tar",
		},
		{
			name:       "with path prefix",
			bucket:     "my-bucket",
			pathPrefix: "custom-folder",
			plgId:      "plugin-123",
			expected:   "my-bucket/custom-folder/connector_build_caches/plugin-123.tar",
		},
		{
			name:       "path prefix with leading slash",
			bucket:     "my-bucket",
			pathPrefix: "/custom-folder",
			plgId:      "plugin-123",
			expected:   "my-bucket/custom-folder/connector_build_caches/plugin-123.tar",
		},
		{
			name:       "path prefix with trailing slash",
			bucket:     "my-bucket",
			pathPrefix: "custom-folder/",
			plgId:      "plugin-123",
			expected:   "my-bucket/custom-folder/connector_build_caches/plugin-123.tar",
		},
		{
			name:       "path prefix with nested folders",
			bucket:     "my-bucket",
			pathPrefix: "tenant/workspace",
			plgId:      "plugin-123",
			expected:   "my-bucket/tenant/workspace/connector_build_caches/plugin-123.tar",
		},
		{
			name:       "empty bucket",
			bucket:     "",
			pathPrefix: "",
			plgId:      "plugin-456",
			expected:   "connector_build_caches/plugin-456.tar",
		},
		{
			name:       "empty plugin ID",
			bucket:     "test-bucket",
			pathPrefix: "",
			plgId:      "",
			expected:   "test-bucket/connector_build_caches.tar",
		},
		{
			name:       "both empty",
			bucket:     "",
			pathPrefix: "",
			plgId:      "",
			expected:   "connector_build_caches.tar",
		},
		{
			name:       "root path prefix",
			bucket:     "my-bucket",
			pathPrefix: "/",
			plgId:      "plugin-123",
			expected:   "my-bucket/connector_build_caches/plugin-123.tar",
		},
		{
			name:       "special characters in names",
			bucket:     "my-bucket-v2",
			pathPrefix: "",
			plgId:      "plugin_test-123",
			expected:   "my-bucket-v2/connector_build_caches/plugin_test-123.tar",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ctxPath(tt.bucket, tt.pathPrefix, tt.plgId)
			assert.Equal(t, tt.expected, result)
		})
	}
}

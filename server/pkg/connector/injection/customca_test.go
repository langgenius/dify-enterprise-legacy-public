package injection

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
)

func TestCustomCA_DisabledWithoutSecret(t *testing.T) {
	for name, conf := range map[string]*config.Bootstrap{
		"nil bootstrap":                  nil,
		"missing custom_ca":              {},
		"empty secret with other fields": {CustomCa: &config.CustomCA{Key: "corp.pem", InitImage: "busybox"}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Nil(t, customCA(conf))
			assert.Empty(t, FromConf(conf))
		})
	}
}

func TestCustomCA_RendersCABundleForPluginContainer(t *testing.T) {
	tests := []struct {
		name          string
		ca            *config.CustomCA
		wantKey       string
		wantMountPath string
		wantInitImage string
	}{
		{
			name:          "secret only falls back to Helm defaults",
			ca:            &config.CustomCA{ExistingSecret: "corp-ca"},
			wantKey:       "ca.crt",
			wantMountPath: "/etc/dify/custom-ca",
			wantInitImage: "alpine:3.24",
		},
		{
			name: "explicit values win over defaults",
			ca: &config.CustomCA{
				ExistingSecret: "corp-ca",
				Key:            "corp.pem",
				MountPath:      "/opt/ca",
				InitImage:      "registry.example.com/alpine:3.20",
			},
			wantKey:       "corp.pem",
			wantMountPath: "/opt/ca",
			wantInitImage: "registry.example.com/alpine:3.20",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inj := customCA(&config.Bootstrap{CustomCa: tt.ca})
			require.NotNil(t, inj)
			assert.Equal(t, "custom-ca", inj.Name)

			require.Len(t, inj.InitContainers, 1)
			assert.Equal(t, tt.wantInitImage, inj.InitContainers[0].Image)
			assert.Nil(t, inj.InitContainers[0].SecurityContext, "left to the controller to inherit")
			assert.NotEmpty(t, inj.InitContainers[0].Resources.Requests, "must not inherit plugin requests")
			assert.NotEmpty(t, inj.InitContainers[0].Resources.Limits, "quota-enforced namespaces require limits")

			assert.Contains(t, inj.Volumes, corev1.Volume{
				Name: "custom-ca-secret",
				VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
					SecretName: "corp-ca",
					Items:      []corev1.KeyToPath{{Key: tt.wantKey, Path: "ca.crt"}},
				}},
			})
			assert.Equal(t, []corev1.VolumeMount{
				{Name: "custom-ca-combined", MountPath: tt.wantMountPath, ReadOnly: true},
			}, inj.VolumeMounts)

			bundle := tt.wantMountPath + "/ca-bundle.crt"
			require.Len(t, inj.Env, len(customCATrustEnvNames))
			for _, e := range inj.Env {
				assert.Equal(t, bundle, e.Value, e.Name)
			}
		})
	}
}

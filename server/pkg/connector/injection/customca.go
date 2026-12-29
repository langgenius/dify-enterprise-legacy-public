package injection

import (
	"cmp"
	"path"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

const (
	customCAName = "custom-ca"

	customCADefaultKey       = "ca.crt"
	customCADefaultMountPath = "/etc/dify/custom-ca"
	customCADefaultInitImage = "alpine:3.24"

	customCAInitContainer     = "init-custom-ca"
	customCASecretVolume      = "custom-ca-secret"
	customCACombinedVolume    = "custom-ca-combined"
	customCASecretMountPath   = "/custom-ca-secret"
	customCACombinedMountPath = "/custom-ca-combined"
	customCABundleFile        = "ca-bundle.crt"
	customCACertFile          = "ca.crt"
)

// customCAMergeScript matches the Helm global.customCA init container: system
// roots first, then the private CA, so public HTTPS keeps working.
const customCAMergeScript = `bundle=` + customCACombinedMountPath + `/` + customCABundleFile + `
if [ -f /etc/ssl/certs/ca-certificates.crt ]; then
  cp /etc/ssl/certs/ca-certificates.crt "$bundle"
elif [ -f /etc/ssl/cert.pem ]; then
  cp /etc/ssl/cert.pem "$bundle"
else
  echo "No system CA bundle found, creating empty bundle"
  touch "$bundle"
fi
echo >> "$bundle"
cat ` + customCASecretMountPath + `/` + customCACertFile + ` >> "$bundle"
`

var customCATrustEnvNames = []string{
	"SSL_CERT_FILE",
	"REQUESTS_CA_BUNDLE",
	"CURL_CA_BUNDLE",
	"NODE_EXTRA_CA_CERTS",
	"AWS_CA_BUNDLE",
}

// customCAInitResources is sized for a single cp + cat of the CA bundle. An
// explicit value keeps the controller from inheriting plugin resources, which
// are sized for the plugin process and can be large.
func customCAInitResources() corev1.ResourceRequirements {
	return corev1.ResourceRequirements{
		Requests: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("10m"),
			corev1.ResourceMemory: resource.MustParse("16Mi"),
		},
		Limits: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("100m"),
			corev1.ResourceMemory: resource.MustParse("64Mi"),
		},
	}
}

// customCA renders global.customCA into a runner pod injection, or nil when no
// CA secret is configured.
func customCA(conf *config.Bootstrap) *plugincrdv1.PodInjection {
	ca := conf.GetCustomCa()
	if ca.GetExistingSecret() == "" {
		return nil
	}
	key := cmp.Or(ca.GetKey(), customCADefaultKey)
	mountPath := cmp.Or(ca.GetMountPath(), customCADefaultMountPath)
	bundlePath := path.Join(mountPath, customCABundleFile)

	env := make([]corev1.EnvVar, 0, len(customCATrustEnvNames))
	for _, name := range customCATrustEnvNames {
		env = append(env, corev1.EnvVar{Name: name, Value: bundlePath})
	}

	return &plugincrdv1.PodInjection{
		Name: customCAName,
		InitContainers: []corev1.Container{{
			Name:            customCAInitContainer,
			Image:           cmp.Or(ca.GetInitImage(), customCADefaultInitImage),
			ImagePullPolicy: corev1.PullIfNotPresent,
			Command:         []string{"sh", "-c", customCAMergeScript},
			Resources:       customCAInitResources(),
			VolumeMounts: []corev1.VolumeMount{
				{Name: customCASecretVolume, MountPath: customCASecretMountPath, ReadOnly: true},
				{Name: customCACombinedVolume, MountPath: customCACombinedMountPath},
			},
		}},
		Volumes: []corev1.Volume{
			{
				Name: customCASecretVolume,
				VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
					SecretName: ca.GetExistingSecret(),
					Items:      []corev1.KeyToPath{{Key: key, Path: customCACertFile}},
				}},
			},
			{
				Name:         customCACombinedVolume,
				VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
			},
		},
		VolumeMounts: []corev1.VolumeMount{{Name: customCACombinedVolume, MountPath: mountPath, ReadOnly: true}},
		Env:          env,
	}
}

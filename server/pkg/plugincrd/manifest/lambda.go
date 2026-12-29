package manifest

import (
	"encoding/json"
	"fmt"
	"log/slog"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/shader"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

const (
	lambdaConfFilename = "lambda-conf.json"
)

func lambdaDeploy(d *appsv1.Deployment, plg *plugincrdv1.DifyPlugin) *appsv1.Deployment {
	d.Spec.Template.Spec.Volumes = append(d.Spec.Template.Spec.Volumes, corev1.Volume{
		Name: "plugin-config",
		VolumeSource: corev1.VolumeSource{
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: RunnerCmName(d.Name),
				},
			},
		},
	})

	args := []string{
		"/app/plugin-shader",
		"-conf",
		fmt.Sprintf("%s/%s", CmMountPath, lambdaConfFilename),
		"-mode",
		"lambda",
	}

	for k, v := range d.Spec.Template.Spec.Containers {
		if v.Name == DifyPluginContainerName {
			nv := v
			nv.VolumeMounts = append(nv.VolumeMounts, corev1.VolumeMount{
				Name:      "plugin-config",
				MountPath: CmMountPath,
			})
			nv.Image = plg.Spec.Runner.Lambda.Image
			nv.ImagePullPolicy = corev1.PullIfNotPresent
			nv.Args = args
			d.Spec.Template.Spec.Containers[k] = nv
		}
	}
	return d
}

func lambdaConfigMap(cm *corev1.ConfigMap, plg *plugincrdv1.DifyPlugin) *corev1.ConfigMap {
	d, err := json.Marshal(shader.LambdaConfig{
		Region:                plg.Spec.Runner.Lambda.Region,
		AccessKey:             plg.Spec.Runner.Lambda.AccessKey,
		SecretKey:             plg.Spec.Runner.Lambda.SecretKey,
		PluginDaemonPublicURL: plg.Spec.Runner.DaemonURL,
		FunctionMemorySize:    int32(plg.Spec.Runner.Lambda.FuntionMemorySize),
		FunctionName:          plg.Spec.Runner.Lambda.FunctionName,
		FunctionTimeout:       int32(plg.Spec.Runner.Lambda.FunctionTimeout),
		KeepAliveDuration:     int64(plg.Spec.Runner.Lambda.KeepAliveDuration),
		Registry: plugincrdv1.Registry{
			ImagePrefix: plg.Spec.Runner.Lambda.Registry.ImagePrefix,
			ImageName:   plg.Spec.Runner.Lambda.Registry.ImageName,
			ImageTag:    plg.Spec.Runner.Lambda.Registry.ImageTag,
		},
	})
	if err != nil {
		slog.Error("failed to marshal lambda config", "error", err)
		return cm
	}
	cm.Data[lambdaConfFilename] = string(d)
	return cm
}

func lambdaSvc(s *corev1.Service, plg *plugincrdv1.DifyPlugin) *corev1.Service {
	return s
}

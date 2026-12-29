package manifest

import (
	"encoding/json"
	"fmt"
	"log/slog"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/shader"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

const (
	githubConfFilename    = "github-conf.json"
	githubAppSecretName   = "dify-connector-github-app-private-key"
	githubAppSecretVolume = "github-app-key"
	githubAppMountPath    = "/app/github"
)

func githubJob(j *batchv1.Job, plg *plugincrdv1.DifyPlugin) *batchv1.Job {
	args := []string{
		"/app/plugin-shader",
		"-conf",
		fmt.Sprintf("%s/%s", CmMountPath, githubConfFilename),
		"-mode",
		"github",
	}
	j.Spec.Template.Spec.Containers[0].Image = plg.Spec.Builder.GithubAction.Image
	j.Spec.Template.Spec.Containers[0].Args = args
	j.Spec.Template.Spec.Containers[0].SecurityContext = plg.Spec.SecurityContext

	if plg.Spec.Builder.GithubAction.GithubAccessToken == "" {
		// Mount GitHub App private key secret so the shader can access the PEM file.
		j.Spec.Template.Spec.Containers[0].VolumeMounts = append(
			j.Spec.Template.Spec.Containers[0].VolumeMounts,
			corev1.VolumeMount{
				Name:      githubAppSecretVolume,
				MountPath: githubAppMountPath,
				ReadOnly:  true,
			},
		)
		// Avoid duplicating the volume if it already exists.
		secretVolumePresent := false
		for _, v := range j.Spec.Template.Spec.Volumes {
			if v.Name == githubAppSecretVolume {
				secretVolumePresent = true
				break
			}
		}
		if !secretVolumePresent {
			j.Spec.Template.Spec.Volumes = append(
				j.Spec.Template.Spec.Volumes,
				corev1.Volume{
					Name: githubAppSecretVolume,
					VolumeSource: corev1.VolumeSource{
						Secret: &corev1.SecretVolumeSource{
							SecretName: githubAppSecretName,
						},
					},
				},
			)
		}
	}

	return j
}

func githubConfigMap(cm *corev1.ConfigMap, plg *plugincrdv1.DifyPlugin) *corev1.ConfigMap {
	var app *plugincrdv1.GithubApp
	if plg.Spec.Builder.GithubAction.App != nil {
		app = plg.Spec.Builder.GithubAction.App.DeepCopy()
	}
	d, err := json.Marshal(shader.GithubConfig{
		Branch:            plg.Spec.Builder.GithubAction.Branch,
		RepoName:          plg.Spec.Builder.GithubAction.RepoName,
		ActionFilename:    plg.Spec.Builder.GithubAction.ActionFilename,
		App:               app,
		GithubAccessToken: plg.Spec.Builder.GithubAction.GithubAccessToken,
		AuthMethod:        plg.Spec.Builder.GithubAction.AuthMethod,
		OrgName:           plg.Spec.Builder.GithubAction.OrgName,
		LocalS3:           plg.Spec.Builder.GithubAction.LocalS3,
		RemoteS3:          plg.Spec.Builder.GithubAction.RemoteS3,
		CtxPath:           plg.Spec.Builder.GithubAction.CtxPath,
		Registry:          plg.Spec.Builder.GithubAction.Registry,
	})
	if err != nil {
		slog.Error("failed to marshal github config", "error", err)
		return cm
	}
	cm.Data[githubConfFilename] = string(d)
	return cm
}

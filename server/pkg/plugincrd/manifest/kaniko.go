package manifest

import (
	"fmt"
	"strings"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

func kanikoJob(j *batchv1.Job, plg *plugincrdv1.DifyPlugin) *batchv1.Job {
	s3Path := plg.Spec.Builder.Kaniko.CtxPath
	j.Spec.Template.Spec.Containers[0].Image = plg.Spec.Builder.Kaniko.Image
	imageWithTag := fmt.Sprintf("%s/%s:%s", plg.Spec.Builder.Kaniko.Registry.ImagePrefix, plg.Spec.Builder.Kaniko.Registry.ImageName, plg.Spec.Builder.Kaniko.Registry.ImageTag)
	args := []string{
		"--dockerfile=Dockerfile",
		fmt.Sprintf("--context=s3://%s", s3Path),
		fmt.Sprintf("--destination=%s", imageWithTag),
		"--cache=false",
		"--cache-ttl=1h",
		"--force",
		"--cleanup",
		"--single-snapshot",
	}
	if plg.Spec.Builder.Kaniko.HttpProxy != "" {
		httpProxy := plg.Spec.Builder.Kaniko.HttpProxy
		args = append(args, []string{
			fmt.Sprintf("--build-arg=http_proxy=%s", httpProxy),
			fmt.Sprintf("--build-arg=https_proxy=%s", httpProxy),
		}...)
	}

	if plg.Spec.Builder.InsecureImageRepo {
		registryAddr := strings.Split(plg.Spec.Builder.Kaniko.Registry.ImagePrefix, "/")[0]

		args = append(args, []string{
			"--insecure",
			"--insecure-pull",
			fmt.Sprintf("--insecure-registry=%s", registryAddr),
			"--skip-tls-verify",
			"--skip-tls-verify-pull",
		}...)
	}

	j.Spec.Template.Spec.Containers[0].Args = args

	endpoint := plg.Spec.Builder.Kaniko.LocalS3.Endpoint
	envs := []corev1.EnvVar{
		{
			Name:  "S3_FORCE_PATH_STYLE",
			Value: "true",
		},
		{
			Name:  "AWS_REGION",
			Value: plg.Spec.Builder.Kaniko.LocalS3.Region,
		},
	}

	if plg.Spec.Builder.Kaniko.UseAWSIam {
		// kaniko turns S3_ENDPOINT into a resolver for every AWS service, so the
		// IRSA STS call would hit the S3 endpoint. AWS_ENDPOINT_URL_S3 scopes it to
		// S3 only, at the cost of kaniko no longer forcing path-style addressing.
		if endpoint != "" {
			envs = append(envs, corev1.EnvVar{
				Name:  "AWS_ENDPOINT_URL_S3",
				Value: endpoint,
			})
		}
	} else {
		envs = append(envs, []corev1.EnvVar{
			{
				Name:  "S3_ENDPOINT",
				Value: endpoint,
			},
			{
				Name:  "AWS_ACCESS_KEY_ID",
				Value: plg.Spec.Builder.Kaniko.LocalS3.AccessKey,
			},
			{
				Name:  "AWS_SECRET_ACCESS_KEY",
				Value: plg.Spec.Builder.Kaniko.LocalS3.SecretKey,
			},
		}...)
	}
	for _, v := range envs {
		j.Spec.Template.Spec.Containers[0].Env = append(j.Spec.Template.Spec.Containers[0].Env, v)
	}

	if plg.Spec.Builder.ImageRepo == "ecr" {
		if !plg.Spec.Builder.Kaniko.UseAWSIam {
			j.Spec.Template.Spec.Containers[0].VolumeMounts = append(j.Spec.Template.Spec.Containers[0].VolumeMounts, corev1.VolumeMount{
				Name:      plg.Spec.Builder.Secret,
				MountPath: "/root/.aws",
			})
			j.Spec.Template.Spec.Volumes = append(j.Spec.Template.Spec.Volumes, corev1.Volume{
				Name: plg.Spec.Builder.Secret,
				VolumeSource: corev1.VolumeSource{
					Secret: &corev1.SecretVolumeSource{
						SecretName: plg.Spec.Builder.Secret,
					},
				},
			})
		}
		imageRepoName := joinAfterFirstX(plg.Spec.Builder.Kaniko.Registry.ImagePrefix, plg.Spec.Builder.Kaniko.Registry.ImageName)

		ecrRegion := plg.Spec.Builder.EcrRegion
		if ecrRegion == "" {
			ecrRegion = "us-east-1"
		}

		cliImage := plg.Spec.AWSCliImage
		if cliImage == "" {
			cliImage = "amazon/aws-cli"
		}

		ecrRepoCreateInitContainer := corev1.Container{
			Name:            "ecr-repo-create",
			Image:           cliImage,
			ImagePullPolicy: corev1.PullIfNotPresent,
			Command:         []string{"/bin/sh", "-c"},
			Args: []string{
				fmt.Sprintf(" aws ecr describe-repositories --repository-names %s --region %s || aws ecr create-repository --repository-name %s --region %s", imageRepoName, ecrRegion, imageRepoName, ecrRegion),
			},
			VolumeMounts: func() []corev1.VolumeMount {
				vm := []corev1.VolumeMount{}
				if !plg.Spec.Builder.Kaniko.UseAWSIam {
					vm = append(vm, corev1.VolumeMount{
						Name:      plg.Spec.Builder.Secret,
						MountPath: "/root/.aws/",
					})
				}
				return vm
			}(),
			Env: func() []corev1.EnvVar {
				res := []corev1.EnvVar{}
				if plg.Spec.Builder.Kaniko.UseAWSIam {
					res = append(res, corev1.EnvVar{
						Name:  "AWS_SDK_LOAD_CONFIG",
						Value: "true",
					})
				}
				return res
			}(),
			Resources: plg.Spec.Resources,
		}
		j.Spec.Template.Spec.InitContainers = append(j.Spec.Template.Spec.InitContainers, ecrRepoCreateInitContainer)
	}
	if plg.Spec.Builder.ImageRepo == "docker" {
		j.Spec.Template.Spec.Containers[0].VolumeMounts = append(j.Spec.Template.Spec.Containers[0].VolumeMounts, corev1.VolumeMount{
			Name:      plg.Spec.Builder.Secret,
			MountPath: "/kaniko/.docker",
		})
		j.Spec.Template.Spec.Volumes = append(j.Spec.Template.Spec.Volumes, corev1.Volume{
			Name: plg.Spec.Builder.Secret,
			VolumeSource: corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					SecretName: plg.Spec.Builder.Secret,
				},
			},
		})
		j.Spec.Template.Spec.ImagePullSecrets = append(
			j.Spec.Template.Spec.ImagePullSecrets,
			corev1.LocalObjectReference{Name: plg.Spec.Builder.Secret},
		)
	}

	if plg.Spec.CustomServiceAccount != "" {
		j.Spec.Template.Spec.ServiceAccountName = plg.Spec.CustomServiceAccount
	}

	return j
}

func kanikoConfigMap(cm *corev1.ConfigMap, plg *plugincrdv1.DifyPlugin) *corev1.ConfigMap {
	return cm
}

func joinAfterFirstX(s, x string) string {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) < 2 || parts[1] == "" {
		return x
	}
	return parts[1] + "/" + x
}

package server

import (
	"context"
	"fmt"
	"path/filepath"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/data"
	"github.com/langgenius/dify-enterprise/pkg/connector/injection"
	"github.com/langgenius/dify-enterprise/pkg/connector/selector"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	plugincrd "github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func generateCRD(ctx context.Context, plg *plugin.PluginPackageDescripter, runnerMeta selector.RunnerMeta, conf *config.Bootstrap, drInstanceName string) (*plugincrdv1.DifyPlugin, error) {
	var pluginInstanceName string

	if drInstanceName != "" {
		// DR is enabled — use the DR-allocated instance name as the CRD name.
		pluginInstanceName = drInstanceName
	} else {
		// DR disabled — fall back to the existing K8s list-based versioning.
		pluginInstances, err := dpClient.EnterpriseV1().DifyPlugins(conf.Namespace).List(ctx, metav1.ListOptions{
			LabelSelector: labels.SelectorFromSet(map[string]string{plugincrd.LabelKeyPluginId: plg.ID}).String(),
		})
		if err != nil {
			return nil, err
		}

		tmpVer := 0
		for _, v := range pluginInstances.Items {
			_, ver, err := ParseVersionFromName(v.Name)
			if err != nil {
				return nil, err
			}
			if ver > tmpVer {
				tmpVer = ver
			}
		}
		if tmpVer == 0 {
			pluginInstanceName = plg.ID
		} else {
			pluginInstanceName = PluginNameWithVersion(plg.ID, tmpVer+1)
		}
	}

	crdLabels := map[string]string{
		plugincrd.LabelKeyPluginId:          plg.ID,
		plugincrd.LabelKeyBuilder:           runnerMeta.Builder,
		plugincrd.LabelKeyRunner:            runnerMeta.Runnner,
		plugincrd.LabelKeyPluginDisplayName: plg.DisplayName(),
	}
	annotations := map[string]string{
		plugincrd.AnnoKeyPluginUniqueIdentifier: plg.PluginUniqueIdentifier,
		plugincrd.AnnoKeyMetaVersion:            plugincrd.DifyPluginMetaVersion,
	}
	if drInstanceName != "" {
		annotations[plugincrd.AnnoKeyDRInstanceName] = drInstanceName
		annotations[plugincrd.AnnoKeyManagedBy] = plugincrd.ManagedByDRReconciler
	}

	fullLabels := util.MergeMaps(crdLabels, conf.PluginScheduleInfo.Labels)
	res := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:        pluginInstanceName,
			Namespace:   conf.Namespace,
			Labels:      fullLabels,
			Annotations: annotations,
		},
		Spec: plugincrdv1.DifyPluginSpec{
			GatewayImage:         conf.Runner.GatewayImage,
			CustomServiceAccount: conf.CustomServiceAccount,
			RunnerServiceAccount: conf.RunnerServiceAccount,
			AWSCliImage:          conf.Builder.GetKaniko().GetAwsCliImage(),
			NodeSelector:         conf.PluginScheduleInfo.NodeSelector,
			Affinity:             unmarshalAffinity(conf.PluginScheduleInfo.Affinity),
			Tolerations:          unmarshalTolerations(conf.PluginScheduleInfo.Tolerations),
			Resources:            readResources(conf.PluginScheduleInfo),
			SecurityContext:      unmarshalSecurityContext(conf.SecurityContext),
		},
	}
	strategy, ok := builderStrategies[runnerMeta.Builder]
	if !ok {
		return nil, fmt.Errorf("unknown builder %q selected for plugin %q: must be one of %s", runnerMeta.Builder, plg.DisplayName(), knownBuilders())
	}
	if strategy.skipBuild && runnerMeta.Runnner == plugincrdv1.RunnerLambda {
		return nil, fmt.Errorf("builder %q cannot be used with the lambda runner", runnerMeta.Builder)
	}
	prefix := strategy.imagePrefix(conf)
	if runnerMeta.Builder == plugincrdv1.BuilderNone && prefix == "" {
		return nil, fmt.Errorf(`builder "none" selected but builder.none.imagePrefix is not configured`)
	}
	res.Spec.SkipBuild = strategy.skipBuild
	if strategy.spec != nil {
		res.Spec.Builder = *strategy.spec(plg, conf)
	}
	plgImageFullPath := filepath.Join(prefix, plg.ImageNameWithTag())

	if runnerMeta.Runnner == plugincrdv1.RunnerK8s {
		runner, err := k8sPodComplete(ctx, plg, conf, runnerMeta, plgImageFullPath)
		if err != nil {
			return nil, err
		}
		res.Spec.Runner = *runner
	}
	if runnerMeta.Runnner == plugincrdv1.RunnerLambda {
		res.Spec.Runner = lambdaComplete(plg, conf, runnerMeta, plgImageFullPath)
	}
	return res, nil
}

func kanikoComplete(plg *plugin.PluginPackageDescripter, conf *config.Bootstrap) plugincrdv1.Builder {
	return plugincrdv1.Builder{
		Name: plugincrdv1.BuilderKaniko,
		Kaniko: plugincrdv1.Kaniko{
			Image: conf.Builder.Kaniko.ShaderImage,
			LocalS3: plugincrdv1.S3{
				Region:    conf.Storage.LocalS3.Region,
				AccessKey: conf.Storage.LocalS3.AccessKey,
				SecretKey: conf.Storage.LocalS3.SecretKey,
				Endpoint:  conf.Storage.LocalS3.Endpoint,
				Bucket:    conf.Storage.LocalS3.Bucket,
			},
			CtxPath: ctxPath(conf.Storage.LocalS3.Bucket, conf.Storage.LocalS3.PathPrefix, plg.ID),
			Registry: plugincrdv1.Registry{
				ImagePrefix: conf.Builder.Kaniko.ImagePrefix,
				ImageName:   plg.ImageName(),
				ImageTag:    plg.ImageTag(),
			},
			HttpProxy: func() string {
				if conf.Builder.HttpProxy != "" {
					return conf.Builder.HttpProxy
				}
				return ""
			}(),
			UseAWSIam: conf.Builder.Kaniko.UseAwsIam,
		},
		Secret:            conf.Builder.Secret,
		ImageRepo:         conf.Builder.RepoType,
		EcrRegion:         conf.Builder.Kaniko.EcrRegion,
		InsecureImageRepo: conf.Builder.InsecureRepo,
	}
}

func githubComplete(plg *plugin.PluginPackageDescripter, conf *config.Bootstrap) plugincrdv1.Builder {
	var githubApp *plugincrdv1.GithubApp
	if conf.Builder != nil && conf.Builder.Github != nil && conf.Builder.Github.GetApp() != nil {
		appConf := conf.Builder.Github.GetApp()
		githubApp = &plugincrdv1.GithubApp{
			AppID:          appConf.AppId,
			InstallationID: appConf.InstallationId,
			PrivateKeyFile: appConf.PrivateKeyFile,
		}
	}
	return plugincrdv1.Builder{
		Name:      plugincrdv1.BuilderGithub,
		ImageRepo: conf.Builder.RepoType,
		GithubAction: plugincrdv1.GithubAction{
			Image:             conf.Builder.Github.ShaderImage,
			AuthMethod:        conf.Builder.Github.AuthMethod,
			App:               githubApp,
			GithubAccessToken: conf.Builder.Github.GithubAccessToken,
			Branch:            conf.Builder.Github.Branch,
			RepoName:          conf.Builder.Github.RepoName,
			ActionFilename:    conf.Builder.Github.ActionFileName,
			CtxPath:           ctxPath(conf.Storage.LocalS3.Bucket, conf.Storage.LocalS3.PathPrefix, plg.ID),
			OrgName:           conf.Builder.Github.OrgName,
			LocalS3: plugincrdv1.S3{
				Bucket:     conf.Storage.LocalS3.Bucket,
				Region:     conf.Storage.LocalS3.Region,
				AccessKey:  conf.Storage.LocalS3.AccessKey,
				SecretKey:  conf.Storage.LocalS3.SecretKey,
				Endpoint:   conf.Storage.LocalS3.Endpoint,
				UseIamRole: conf.Storage.LocalS3.UseIam,
				UseAws:     conf.Storage.LocalS3.UseAws,
			},
			RemoteS3: plugincrdv1.S3{
				Bucket:     conf.Storage.RemoteS3.Bucket,
				Region:     conf.Storage.RemoteS3.Region,
				AccessKey:  conf.Storage.RemoteS3.AccessKey,
				SecretKey:  conf.Storage.RemoteS3.SecretKey,
				Endpoint:   conf.Storage.RemoteS3.Endpoint,
				UseIamRole: conf.Storage.RemoteS3.UseIam,
				UseAws:     conf.Storage.RemoteS3.UseAws,
			},
			Registry: plugincrdv1.Registry{
				ImagePrefix: conf.Builder.Github.ImagePrefix,
				ImageName:   plg.ImageName(),
				ImageTag:    plg.ImageTag(),
			},
		},
	}
}

func k8sPodComplete(ctx context.Context, plg *plugin.PluginPackageDescripter, conf *config.Bootstrap, runnerMeta selector.RunnerMeta, plgImageFullPath string) (*plugincrdv1.Runner, error) {
	ingressConfig := conf.Runner.K8S.IngressConfig

	var ingConf *plugincrdv1.IngressConfig
	if ingressConfig.IngressClassName != "" && ingressConfig.Host != "" && ingressConfig.Protocol != "" {
		ingConf = &plugincrdv1.IngressConfig{
			IngressClassName: conf.Runner.K8S.IngressConfig.IngressClassName,
			Host:             conf.Runner.K8S.IngressConfig.Host,
			Protocol:         conf.Runner.K8S.IngressConfig.Protocol,
		}
	}
	envs := []corev1.EnvVar{}
	if data.PluginConfigRepo != nil {
		dbEnvs, err := data.PluginConfigRepo.ListGlobalEnv(ctx)
		if err != nil {
			return nil, err
		} else {
			for _, env := range dbEnvs {
				envs = append(envs, corev1.EnvVar{
					Name:  env.Key,
					Value: env.Value,
				})
			}
		}
	}

	return &plugincrdv1.Runner{
		Name:      plugincrdv1.RunnerK8s,
		DaemonURL: conf.Runner.PluginDaemonPublicUrl,
		Secret:    conf.Runner.Secret,
		K8sPod: plugincrdv1.K8sPod{
			Image:      plgImageFullPath,
			Replica:    runnerMeta.Replica,
			Ingress:    ingConf,
			Env:        envs,
			Injections: injection.FromConf(conf),
		},
		GatewayConfig: conf.Runner.PluginGatewayConfigName,
	}, nil
}

func lambdaComplete(plg *plugin.PluginPackageDescripter, conf *config.Bootstrap, runnerMeta selector.RunnerMeta, plgImageFullPath string) plugincrdv1.Runner {
	return plugincrdv1.Runner{
		Name:      plugincrdv1.RunnerLambda,
		DaemonURL: conf.Runner.PluginDaemonPublicUrl,
		Secret:    conf.Runner.Secret,
		Lambda: plugincrdv1.Lambda{
			Image:             conf.Runner.AwsLambda.Image,
			Region:            conf.Runner.AwsLambda.AwsLambdaRegion,
			AccessKey:         conf.Runner.AwsLambda.AwsLambdaAccessKey,
			SecretKey:         conf.Runner.AwsLambda.AwsLambdaSecretKey,
			FuntionMemorySize: int(conf.Runner.AwsLambda.FunctionMemorySize),
			Registry: plugincrdv1.Registry{
				ImagePrefix: conf.Runner.AwsLambda.EcrPrefix,
				ImageName:   plg.ImageName(),
				ImageTag:    plg.ImageTag(),
			},
			FunctionName:      plg.ID,
			FunctionTimeout:   int(conf.Runner.AwsLambda.FunctionTimeout),
			KeepAliveDuration: int(conf.Runner.AwsLambda.KeepAliveDuration),
		},
		GatewayConfig: conf.Runner.PluginGatewayConfigName,
	}
}

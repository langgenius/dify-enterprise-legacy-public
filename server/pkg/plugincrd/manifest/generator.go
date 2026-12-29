package manifest

import (
	"context"
	"errors"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

type builderOption struct {
	jobOption jobOption
	cmOption  configMapOpt
}

type deployOpt func(*appsv1.Deployment, *plugincrdv1.DifyPlugin) *appsv1.Deployment
type svcOpt func(*corev1.Service, *plugincrdv1.DifyPlugin) *corev1.Service
type ingressOpt func(*netv1.Ingress, *plugincrdv1.DifyPlugin) *netv1.Ingress

func WithPodAnnotation(key, value string) deployOpt {
	return func(deploy *appsv1.Deployment, plg *plugincrdv1.DifyPlugin) *appsv1.Deployment {
		if deploy.Spec.Template.Annotations == nil {
			deploy.Spec.Template.Annotations = make(map[string]string)
		}
		deploy.Spec.Template.Annotations[key] = value
		return deploy
	}
}

type runnerOption struct {
	depOption     deployOpt
	svcOption     svcOpt
	ingressOption ingressOpt
	cmOption      configMapOpt
}

type configMapOpt func(cm *corev1.ConfigMap, plg *plugincrdv1.DifyPlugin) *corev1.ConfigMap

var runnerOptionFactory = map[string]runnerOption{
	plugincrdv1.RunnerK8s: {
		depOption:     k8sDeploy,
		svcOption:     k8sSvc,
		ingressOption: k8sIngress,
		cmOption:      k8sConfigMap,
	},
	plugincrdv1.RunnerLambda: {
		depOption:     lambdaDeploy,
		cmOption:      lambdaConfigMap,
		svcOption:     lambdaSvc,
		ingressOption: nil,
	},
}

type jobOption func(job *batchv1.Job, plg *plugincrdv1.DifyPlugin) *batchv1.Job

var jobOptionFactory = map[string]builderOption{
	plugincrdv1.BuilderKaniko: {
		jobOption: kanikoJob,
		cmOption:  kanikoConfigMap,
	},
	plugincrdv1.BuilderGithub: {
		jobOption: githubJob,
		cmOption:  githubConfigMap,
	},
}

type ManifestGenerator interface {
	GenerateJob(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*batchv1.Job, error)
	GenerateRunnerConfigMap(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*corev1.ConfigMap, error)
	GenerateBuilderConfigMap(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*corev1.ConfigMap, error)
	GenerateDeployment(ctx context.Context, plg *plugincrdv1.DifyPlugin, opts ...deployOpt) (*appsv1.Deployment, error)
	GenerateService(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*corev1.Service, error)
	GenerateIngress(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*netv1.Ingress, error)
}

type manifestGenerator struct {
}

func (g *manifestGenerator) GenerateJob(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*batchv1.Job, error) {
	opt, ok := jobOptionFactory[plg.Spec.Builder.Name]
	if !ok {
		return nil, errors.New("builder not found")
	}
	image := ""
	args := []string{}

	difyLabels := map[string]string{
		plugincrd.LabelKeyPluginInstanceName: plg.Name,
	}
	labels := util.MergeMaps(difyLabels, plg.Labels)

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      plg.Name,
			Namespace: plg.Namespace,
		},
		Spec: batchv1.JobSpec{
			Parallelism:             int32Ptr(1),
			BackoffLimit:            int32Ptr(1),
			TTLSecondsAfterFinished: int32Ptr(3600),
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Name:   "dify-plugin-builder",
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:            "builder",
							Image:           image,
							Stdin:           true,
							StdinOnce:       true,
							Args:            args,
							ImagePullPolicy: corev1.PullIfNotPresent,
							VolumeMounts: []corev1.VolumeMount{
								{
									Name:      "plugin-config",
									MountPath: CmMountPath,
								},
								{
									Name:      "temp-dir",
									MountPath: TempDir,
								},
							},
							Resources: plg.Spec.Resources,
						},
					},
					RestartPolicy: corev1.RestartPolicyNever,
					Volumes: []corev1.Volume{
						{
							Name: "plugin-config",
							VolumeSource: corev1.VolumeSource{
								ConfigMap: &corev1.ConfigMapVolumeSource{
									LocalObjectReference: corev1.LocalObjectReference{
										Name: BuilderCmName(plg.Name),
									},
								},
							},
						},
						{
							Name: "temp-dir",
							VolumeSource: corev1.VolumeSource{
								EmptyDir: &corev1.EmptyDirVolumeSource{},
							},
						},
					},
					NodeSelector: plg.Spec.NodeSelector,
					Affinity:     plg.Spec.Affinity,
					Tolerations:  plg.Spec.Tolerations,
				},
			},
		},
	}
	job = opt.jobOption(job, plg)
	return job, nil
}

func (g *manifestGenerator) GenerateRunnerConfigMap(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*corev1.ConfigMap, error) {
	opt, ok := runnerOptionFactory[plg.Spec.Runner.Name]
	if !ok {
		return nil, errors.New("runner not found")
	}
	difyLabels := map[string]string{
		plugincrd.LabelKeyPluginInstanceName: plg.Name,
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      RunnerCmName(plg.Name),
			Namespace: plg.Namespace,
			Labels:    difyLabels,
		},
		Data: map[string]string{},
	}
	cm = opt.cmOption(cm, plg)
	return cm, nil
}

func (g *manifestGenerator) GenerateBuilderConfigMap(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*corev1.ConfigMap, error) {
	opt, ok := jobOptionFactory[plg.Spec.Builder.Name]
	if !ok {
		return nil, errors.New("runner not found")
	}
	difyLabels := map[string]string{
		plugincrd.LabelKeyPluginInstanceName: plg.Name,
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      BuilderCmName(plg.Name),
			Namespace: plg.Namespace,
			Labels:    difyLabels,
		},
		Data: map[string]string{},
	}
	cm = opt.cmOption(cm, plg)
	return cm, nil
}

func (g *manifestGenerator) GenerateDeployment(ctx context.Context, plg *plugincrdv1.DifyPlugin, opts ...deployOpt) (*appsv1.Deployment, error) {
	opt, ok := runnerOptionFactory[plg.Spec.Runner.Name]
	if !ok {
		return nil, errors.New("runner not found")
	}
	replica := 1
	pluginImage := ""
	pluginContainerPort := 8080
	pluginDaemonURL := plg.Spec.Runner.DaemonURL

	difyLabels := map[string]string{
		plugincrd.LabelKeyPluginInstanceName: plg.Name,
	}
	labels := util.MergeMaps(difyLabels, plg.Labels)

	gatewayImage := "nginx:1.27.3"
	if plg.Spec.GatewayImage != "" {
		gatewayImage = plg.Spec.GatewayImage
	}

	deploy := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      plg.Name,
			Namespace: plg.Namespace,
			Labels:    labels,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: int32Ptr(int32(replica)),
			Selector: &metav1.LabelSelector{
				MatchLabels: labels,
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: labels,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  DifyPluginContainerName,
							Image: pluginImage,
							Ports: []corev1.ContainerPort{
								{
									Name:          "http",
									Protocol:      corev1.ProtocolTCP,
									ContainerPort: int32(pluginContainerPort),
								},
							},
							ImagePullPolicy: corev1.PullAlways,
							Env: append([]corev1.EnvVar{
								{
									Name:  "DIFY_PLUGIN_DAEMON_URL",
									Value: pluginDaemonURL,
								},
								{
									Name:  "AWS_LWA_INVOKE_MODE",
									Value: "response_stream",
								},
							}, plg.Spec.Runner.K8sPod.Env...),
							Resources: plg.Spec.Resources,
							LivenessProbe: &corev1.Probe{
								PeriodSeconds:       20,
								InitialDelaySeconds: 30,
								TimeoutSeconds:      3,
								ProbeHandler: corev1.ProbeHandler{
									TCPSocket: &corev1.TCPSocketAction{
										Port: intstr.FromInt(pluginContainerPort),
									},
								},
							},
							SecurityContext: plg.Spec.SecurityContext,
						}, {
							Name:  "dify-plugin-gateway",
							Image: gatewayImage,
							Ports: []corev1.ContainerPort{
								{
									Name:          "gateway",
									Protocol:      corev1.ProtocolTCP,
									ContainerPort: NginxPort,
								},
							},
							VolumeMounts: []corev1.VolumeMount{
								{
									Name: func() string {
										if plg.Spec.Runner.GatewayConfig != "" {
											return plg.Spec.Runner.GatewayConfig
										}
										return "nginx-config"
									}(),
									MountPath: "/etc/nginx/conf.d",
								},
								{
									Name:      "nginx-cache",
									MountPath: "/var/cache/nginx",
								},
								{
									Name:      "nginx-run",
									MountPath: "/var/run",
								},
							},
							Resources:       plg.Spec.Resources,
							SecurityContext: plg.Spec.SecurityContext,
						},
					},
					Volumes: []corev1.Volume{
						{
							Name: "nginx-config",
							VolumeSource: corev1.VolumeSource{
								ConfigMap: &corev1.ConfigMapVolumeSource{
									LocalObjectReference: corev1.LocalObjectReference{
										Name: "nginx-config",
									},
								},
							},
						},
						{
							Name: "nginx-cache",
							VolumeSource: corev1.VolumeSource{
								EmptyDir: &corev1.EmptyDirVolumeSource{},
							},
						},
						{
							Name: "nginx-run",
							VolumeSource: corev1.VolumeSource{
								EmptyDir: &corev1.EmptyDirVolumeSource{},
							},
						},
					},
					NodeSelector: plg.Spec.NodeSelector,
					Affinity:     plg.Spec.Affinity,
					Tolerations:  plg.Spec.Tolerations,
				},
			},
		},
	}
	deploy = opt.depOption(deploy, plg)
	if plg.Spec.Runner.Name == plugincrdv1.RunnerK8s {
		if err := withInjections(&deploy.Spec.Template.Spec, plg); err != nil {
			return nil, err
		}
	}
	for _, opt := range opts {
		deploy = opt(deploy, plg)
	}
	return deploy, nil
}

func (g *manifestGenerator) GenerateService(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*corev1.Service, error) {
	opt, ok := runnerOptionFactory[plg.Spec.Runner.Name]
	if !ok {
		return nil, errors.New("runner not found")
	}
	if opt.svcOption == nil {
		return nil, nil
	}
	labels := map[string]string{
		plugincrd.LabelKeyPluginInstanceName: plg.Name,
	}

	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      SvcName(plg.Name),
			Namespace: plg.Namespace,
			Labels:    labels,
		},
		Spec: corev1.ServiceSpec{
			Selector: labels,
			Ports: []corev1.ServicePort{
				{
					Protocol:   corev1.ProtocolTCP,
					Port:       ServicePort,
					TargetPort: intstr.FromInt32(NginxPort),
				},
			},
		},
	}
	svc = opt.svcOption(svc, plg)
	return svc, nil
}

func (g *manifestGenerator) GenerateIngress(ctx context.Context, plg *plugincrdv1.DifyPlugin) (*netv1.Ingress, error) {
	opt, ok := runnerOptionFactory[plg.Spec.Runner.Name]
	if !ok {
		return nil, errors.New("runner not found")
	}
	if opt.ingressOption == nil {
		return nil, nil
	}
	if plg.Spec.Runner.K8sPod.Ingress == nil {
		return nil, nil
	}
	difyLabels := map[string]string{
		plugincrd.LabelKeyPluginInstanceName: plg.Name,
	}
	labels := util.MergeMaps(difyLabels, plg.Labels)

	ing := &netv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      IngressName(plg.Name),
			Namespace: plg.Namespace,
			Labels:    labels,
		},
		Spec: netv1.IngressSpec{
			IngressClassName: &DefaultIngressClass,
			Rules: []netv1.IngressRule{
				{
					Host: "",
					IngressRuleValue: netv1.IngressRuleValue{
						HTTP: &netv1.HTTPIngressRuleValue{
							Paths: []netv1.HTTPIngressPath{
								{
									Path:     "/" + plg.Name,
									PathType: func() *netv1.PathType { pt := netv1.PathTypePrefix; return &pt }(),
									Backend: netv1.IngressBackend{
										Service: &netv1.IngressServiceBackend{
											Name: SvcName(plg.Name),
											Port: netv1.ServiceBackendPort{
												Number: ServicePort,
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	ing = opt.ingressOption(ing, plg)
	return ing, nil
}

func NewManifestGenerator() ManifestGenerator {
	return &manifestGenerator{}
}

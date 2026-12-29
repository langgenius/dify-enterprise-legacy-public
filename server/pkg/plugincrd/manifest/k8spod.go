package manifest

import (
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
)

func k8sConfigMap(cm *corev1.ConfigMap, plg *plugincrdv1.DifyPlugin) *corev1.ConfigMap {
	return cm
}

func k8sDeploy(d *appsv1.Deployment, plg *plugincrdv1.DifyPlugin) *appsv1.Deployment {
	d.Spec.Replicas = int32Ptr(int32(plg.Spec.Runner.K8sPod.Replica))
	for k, v := range d.Spec.Template.Spec.Containers {
		if v.Name == DifyPluginContainerName {
			nv := v
			nv.Image = plg.Spec.Runner.K8sPod.Image
			d.Spec.Template.Spec.Containers[k] = nv
		}
	}
	if plg.Spec.Runner.Secret != "" {
		d.Spec.Template.Spec.ImagePullSecrets = append(d.Spec.Template.Spec.ImagePullSecrets, corev1.LocalObjectReference{
			Name: plg.Spec.Runner.Secret,
		})
	}
	if plg.Spec.CustomServiceAccount != "" {
		d.Spec.Template.Spec.ServiceAccountName = plg.Spec.CustomServiceAccount
	}
	if plg.Spec.RunnerServiceAccount != "" {
		d.Spec.Template.Spec.ServiceAccountName = plg.Spec.RunnerServiceAccount
	}

	return d
}

func k8sSvc(s *corev1.Service, plg *plugincrdv1.DifyPlugin) *corev1.Service {
	return s
}

func k8sIngress(i *netv1.Ingress, plg *plugincrdv1.DifyPlugin) *netv1.Ingress {
	n := plg.Spec.Runner.K8sPod.Ingress.IngressClassName
	i.Spec.IngressClassName = &n
	for k := range i.Spec.Rules {
		i.Spec.Rules[k].Host = plg.Spec.Runner.K8sPod.Ingress.Host
	}
	return i
}

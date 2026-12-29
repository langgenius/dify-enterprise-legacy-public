package manifest

import (
	"errors"
	"fmt"
	"slices"

	corev1 "k8s.io/api/core/v1"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

// ErrInvalidInjection marks a spec that conflicts with the runner pod; retrying
// the same spec cannot succeed.
var ErrInvalidInjection = errors.New("invalid pod injection")

func withInjections(podSpec *corev1.PodSpec, plg *plugincrdv1.DifyPlugin) error {
	injections := plg.Spec.Runner.K8sPod.Injections
	if len(injections) == 0 {
		return nil
	}

	volumeNames := make(map[string]struct{}, len(podSpec.Volumes))
	for _, v := range podSpec.Volumes {
		volumeNames[v.Name] = struct{}{}
	}
	initNames := make(map[string]struct{}, len(podSpec.InitContainers))
	for _, c := range podSpec.InitContainers {
		initNames[c.Name] = struct{}{}
	}

	var mounts []corev1.VolumeMount
	var env []corev1.EnvVar
	for _, inj := range injections {
		for _, v := range inj.Volumes {
			if _, ok := volumeNames[v.Name]; ok {
				return fmt.Errorf("%w %q: volume %q already exists in the runner pod", ErrInvalidInjection, inj.Name, v.Name)
			}
			volumeNames[v.Name] = struct{}{}
			podSpec.Volumes = append(podSpec.Volumes, v)
		}
		for _, c := range inj.InitContainers {
			if _, ok := initNames[c.Name]; ok {
				return fmt.Errorf("%w %q: init container %q already exists in the runner pod", ErrInvalidInjection, inj.Name, c.Name)
			}
			initNames[c.Name] = struct{}{}
			if c.SecurityContext == nil {
				c.SecurityContext = plg.Spec.SecurityContext
			}
			if c.Resources.Limits == nil && c.Resources.Requests == nil {
				c.Resources = plg.Spec.Resources
			}
			podSpec.InitContainers = append(podSpec.InitContainers, c)
		}
		mounts = append(mounts, inj.VolumeMounts...)
		env = append(env, inj.Env...)
	}

	for i := range podSpec.Containers {
		c := &podSpec.Containers[i]
		if c.Name != DifyPluginContainerName {
			continue
		}
		c.VolumeMounts = append(c.VolumeMounts, mounts...)
		c.Env = slices.Concat(env, c.Env)
	}
	return nil
}

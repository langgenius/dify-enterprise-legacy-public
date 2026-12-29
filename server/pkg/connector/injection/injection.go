package injection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/api/equality"
	kerr "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	pluginClient "github.com/langgenius/dify-enterprise/pkg/client/clientset/versioned"
)

// FromConf returns every runner pod injection this connector owns. The
// connector owns spec.runner.k8sPod.injections as a whole.
func FromConf(conf *config.Bootstrap) []plugincrdv1.PodInjection {
	var injections []plugincrdv1.PodInjection
	if ca := customCA(conf); ca != nil {
		injections = append(injections, *ca)
	}
	return injections
}

// ApplyToPlugins bumps spec.rolloutTime together with the injections because
// the controller only regenerates a runner Deployment when rolloutTime changes.
func ApplyToPlugins(ctx context.Context, client pluginClient.Interface, plugins []*plugincrdv1.DifyPlugin, desired []plugincrdv1.PodInjection) (int, error) {
	patch, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"runner":      map[string]any{"k8sPod": map[string]any{"injections": desired}},
			"rolloutTime": metav1.Now(),
		},
	})
	if err != nil {
		return 0, fmt.Errorf("marshal pod injections patch: %w", err)
	}

	var errs []error
	patched := 0
	for _, p := range plugins {
		// Semantic equality treats nil and empty lists alike, so a CR read back
		// from the API server does not look drifted and trigger a rollout.
		if p.Spec.Runner.Name != plugincrdv1.RunnerK8s || equality.Semantic.DeepEqual(p.Spec.Runner.K8sPod.Injections, desired) {
			continue
		}
		_, err := client.EnterpriseV1().DifyPlugins(p.Namespace).Patch(ctx, p.Name, types.MergePatchType, patch, metav1.PatchOptions{})
		switch {
		case err == nil:
			patched++
		case !kerr.IsNotFound(err):
			errs = append(errs, fmt.Errorf("patch DifyPlugin %s/%s: %w", p.Namespace, p.Name, err))
		}
	}
	return patched, errors.Join(errs...)
}

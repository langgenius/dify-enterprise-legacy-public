package k8s

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
)

const appRunnerFieldManager = "appdeploy"

func applyConfigMap(ctx context.Context, cs kubernetes.Interface, namespace string, desired *corev1.ConfigMap) error {
	desired.TypeMeta = metav1.TypeMeta{APIVersion: corev1.SchemeGroupVersion.String(), Kind: "ConfigMap"}
	data, err := encodeApplyPatch(desired)
	if err != nil {
		return fmt.Errorf("encode app runner configmap: %w", err)
	}
	_, err = cs.CoreV1().ConfigMaps(namespace).
		Patch(ctx, desired.Name, types.ApplyPatchType, data, applyPatchOptions())
	if err != nil {
		return fmt.Errorf("apply app runner configmap: %w", mapK8sError(err))
	}
	return nil
}

func applySecret(ctx context.Context, cs kubernetes.Interface, namespace string, desired *corev1.Secret) error {
	desired.TypeMeta = metav1.TypeMeta{APIVersion: corev1.SchemeGroupVersion.String(), Kind: "Secret"}
	data, err := encodeApplyPatch(desired)
	if err != nil {
		return fmt.Errorf("encode app runner secret: %w", err)
	}
	_, err = cs.CoreV1().Secrets(namespace).
		Patch(ctx, desired.Name, types.ApplyPatchType, data, applyPatchOptions())
	if err != nil {
		return fmt.Errorf("apply app runner secret: %w", mapK8sError(err))
	}
	return nil
}

func applyDeployment(ctx context.Context, cs kubernetes.Interface, namespace string, desired *appsv1.Deployment) error {
	desired.TypeMeta = metav1.TypeMeta{APIVersion: appsv1.SchemeGroupVersion.String(), Kind: "Deployment"}
	data, err := encodeApplyPatch(desired)
	if err != nil {
		return fmt.Errorf("encode app runner deployment: %w", err)
	}
	_, err = cs.AppsV1().Deployments(namespace).
		Patch(ctx, desired.Name, types.ApplyPatchType, data, applyPatchOptions())
	if err != nil {
		return fmt.Errorf("apply app runner deployment: %w", mapK8sError(err))
	}
	return nil
}

func applyService(ctx context.Context, cs kubernetes.Interface, namespace string, desired *corev1.Service) error {
	desired.TypeMeta = metav1.TypeMeta{APIVersion: corev1.SchemeGroupVersion.String(), Kind: "Service"}
	data, err := encodeApplyPatch(desired)
	if err != nil {
		return fmt.Errorf("encode app runner service: %w", err)
	}
	_, err = cs.CoreV1().Services(namespace).
		Patch(ctx, desired.Name, types.ApplyPatchType, data, applyPatchOptions())
	if err != nil {
		return fmt.Errorf("apply app runner service: %w", mapK8sError(err))
	}
	return nil
}

func applyPatchOptions() metav1.PatchOptions {
	force := true
	return metav1.PatchOptions{FieldManager: appRunnerFieldManager, Force: &force}
}

// encodeApplyPatch drops status so the apply request only claims ownership of
// fields this package renders.
func encodeApplyPatch(desired any) ([]byte, error) {
	data, err := json.Marshal(desired)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	delete(fields, "status")
	return json.Marshal(fields)
}

// deleteAppRunnerResources rechecks ownership per object so an owned resource
// cannot authorize deletion of a foreign resource with the same name.
func deleteAppRunnerResources(ctx context.Context, cs kubernetes.Interface, namespace, name string, environmentID uuid.UUID) error {
	notFoundOK := func(kind string, err error) error {
		if err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete app runner %s: %w", kind, mapK8sError(err))
		}
		return nil
	}
	owned := func(labels map[string]string) bool {
		return labels[appRunnerLabelApp] == appRunnerLabelAppValue &&
			labels[appRunnerLabelEnvironmentID] == environmentID.String()
	}

	deployment, err := cs.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("get app runner deployment: %w", mapK8sError(err))
	}
	if err == nil && owned(deployment.Labels) {
		uid := deployment.UID
		resourceVersion := deployment.ResourceVersion
		if err := notFoundOK("deployment", cs.AppsV1().Deployments(namespace).Delete(ctx, name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &resourceVersion},
		})); err != nil {
			return err
		}
	}

	service, err := cs.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("get app runner service: %w", mapK8sError(err))
	}
	if err == nil && owned(service.Labels) {
		uid := service.UID
		resourceVersion := service.ResourceVersion
		if err := notFoundOK("service", cs.CoreV1().Services(namespace).Delete(ctx, name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &resourceVersion},
		})); err != nil {
			return err
		}
	}

	configMap, err := cs.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("get app runner configmap: %w", mapK8sError(err))
	}
	if err == nil && owned(configMap.Labels) {
		uid := configMap.UID
		resourceVersion := configMap.ResourceVersion
		if err := notFoundOK("configmap", cs.CoreV1().ConfigMaps(namespace).Delete(ctx, name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &resourceVersion},
		})); err != nil {
			return err
		}
	}

	secret, err := cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("get app runner secret: %w", mapK8sError(err))
	}
	if err == nil && owned(secret.Labels) {
		uid := secret.UID
		resourceVersion := secret.ResourceVersion
		if err := notFoundOK("secret", cs.CoreV1().Secrets(namespace).Delete(ctx, name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &resourceVersion},
		})); err != nil {
			return err
		}
	}
	return nil
}

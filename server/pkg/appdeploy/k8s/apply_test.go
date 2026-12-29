package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

const (
	applyTestNamespace  = "ns"
	applyTestName       = "app-runner-env"
	foreignFieldManager = "external-controller"
)

func desiredConfigMap() *corev1.ConfigMap {
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: applyTestName, Namespace: applyTestNamespace},
		Data:       map[string]string{"config.yaml": "v2"},
	}
}

func desiredSecret() *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: applyTestName, Namespace: applyTestNamespace},
		Data:       map[string][]byte{"token": []byte("v2")},
	}
}

func desiredDeployment() *appsv1.Deployment {
	replicas := int32(2)
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: applyTestName, Namespace: applyTestNamespace},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": applyTestName}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": applyTestName}},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{Name: "app-runner", Image: "img:v2"}},
				},
			},
		},
	}
}

func desiredService() *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: applyTestName, Namespace: applyTestNamespace},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{{Name: "http", Port: 5001}},
		},
	}
}

type applyCase struct {
	name     string
	resource string
	kind     string
	apply    func(ctx context.Context, cs kubernetes.Interface) error
}

func applyCases() []applyCase {
	return []applyCase{
		{
			name:     "configmap",
			resource: "configmaps",
			kind:     "ConfigMap",
			apply: func(ctx context.Context, cs kubernetes.Interface) error {
				return applyConfigMap(ctx, cs, applyTestNamespace, desiredConfigMap())
			},
		},
		{
			name:     "secret",
			resource: "secrets",
			kind:     "Secret",
			apply: func(ctx context.Context, cs kubernetes.Interface) error {
				return applySecret(ctx, cs, applyTestNamespace, desiredSecret())
			},
		},
		{
			name:     "deployment",
			resource: "deployments",
			kind:     "Deployment",
			apply: func(ctx context.Context, cs kubernetes.Interface) error {
				return applyDeployment(ctx, cs, applyTestNamespace, desiredDeployment())
			},
		},
		{
			name:     "service",
			resource: "services",
			kind:     "Service",
			apply: func(ctx context.Context, cs kubernetes.Interface) error {
				return applyService(ctx, cs, applyTestNamespace, desiredService())
			},
		},
	}
}

func TestApply_SendsForcedServerSideApplyPatch(t *testing.T) {
	for _, tc := range applyCases() {
		t.Run(tc.name, func(t *testing.T) {
			cs := fake.NewClientset()
			var patched clienttesting.PatchActionImpl
			cs.PrependReactor("patch", tc.resource, func(action clienttesting.Action) (bool, runtime.Object, error) {
				patched = action.(clienttesting.PatchActionImpl)
				return false, nil, nil
			})

			if err := tc.apply(t.Context(), cs); err != nil {
				t.Fatalf("apply %s: %v", tc.name, err)
			}
			if patched.PatchType != types.ApplyPatchType {
				t.Fatalf("patch type = %q, want %q", patched.PatchType, types.ApplyPatchType)
			}
			if patched.PatchOptions.FieldManager != appRunnerFieldManager {
				t.Fatalf("field manager = %q, want %q", patched.PatchOptions.FieldManager, appRunnerFieldManager)
			}
			if patched.PatchOptions.Force == nil || !*patched.PatchOptions.Force {
				t.Fatalf("force = %v, want true", patched.PatchOptions.Force)
			}

			var payload map[string]json.RawMessage
			if err := json.Unmarshal(patched.Patch, &payload); err != nil {
				t.Fatalf("decode apply patch: %v", err)
			}
			if _, ok := payload["status"]; ok {
				t.Fatalf("apply patch must not claim status: %s", patched.Patch)
			}
			for _, key := range []string{"apiVersion", "kind"} {
				if _, ok := payload[key]; !ok {
					t.Fatalf("apply patch missing %s: %s", key, patched.Patch)
				}
			}
			var kind string
			if err := json.Unmarshal(payload["kind"], &kind); err != nil {
				t.Fatalf("decode kind: %v", err)
			}
			if kind != tc.kind {
				t.Fatalf("kind = %q, want %q", kind, tc.kind)
			}
		})
	}
}

func TestApply_CreatesThenRepairsDrift(t *testing.T) {
	cs := fake.NewClientset()
	ctx := t.Context()
	deployments := cs.AppsV1().Deployments(applyTestNamespace)

	if err := applyDeployment(ctx, cs, applyTestNamespace, desiredDeployment()); err != nil {
		t.Fatalf("apply deployment: %v", err)
	}
	created, err := deployments.Get(ctx, applyTestName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get created deployment: %v", err)
	}
	if created.Spec.Replicas == nil || *created.Spec.Replicas != 2 {
		t.Fatalf("replicas = %v, want 2", created.Spec.Replicas)
	}

	drifted := created.DeepCopy()
	replicas := int32(7)
	drifted.Spec.Replicas = &replicas
	drifted.Spec.Template.Spec.Containers[0].Image = "img:tampered"
	if _, err := deployments.Update(ctx, drifted, metav1.UpdateOptions{FieldManager: foreignFieldManager}); err != nil {
		t.Fatalf("drift deployment: %v", err)
	}

	if err := applyDeployment(ctx, cs, applyTestNamespace, desiredDeployment()); err != nil {
		t.Fatalf("re-apply deployment: %v", err)
	}
	repaired, err := deployments.Get(ctx, applyTestName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get repaired deployment: %v", err)
	}
	if repaired.Spec.Replicas == nil || *repaired.Spec.Replicas != 2 {
		t.Fatalf("replicas after re-apply = %v, want 2", repaired.Spec.Replicas)
	}
	if got := repaired.Spec.Template.Spec.Containers[0].Image; got != "img:v2" {
		t.Fatalf("image after re-apply = %q, want img:v2", got)
	}
}

func TestApply_KeepsFieldsOwnedByOtherManagers(t *testing.T) {
	cs := fake.NewClientset()
	ctx := t.Context()
	services := cs.CoreV1().Services(applyTestNamespace)

	if err := applyService(ctx, cs, applyTestNamespace, desiredService()); err != nil {
		t.Fatalf("apply service: %v", err)
	}
	foreign := &corev1.Service{
		TypeMeta:   metav1.TypeMeta{APIVersion: corev1.SchemeGroupVersion.String(), Kind: "Service"},
		ObjectMeta: metav1.ObjectMeta{Name: applyTestName, Annotations: map[string]string{"external.example/owner": "keep"}},
	}
	data, err := json.Marshal(foreign)
	if err != nil {
		t.Fatalf("encode foreign apply: %v", err)
	}
	force := true
	if _, err := services.Patch(ctx, applyTestName, types.ApplyPatchType, data, metav1.PatchOptions{
		FieldManager: foreignFieldManager,
		Force:        &force,
	}); err != nil {
		t.Fatalf("foreign apply: %v", err)
	}

	if err := applyService(ctx, cs, applyTestNamespace, desiredService()); err != nil {
		t.Fatalf("re-apply service: %v", err)
	}
	svc, err := services.Get(ctx, applyTestName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get service: %v", err)
	}
	if got := svc.Annotations["external.example/owner"]; got != "keep" {
		t.Fatalf("foreign annotation = %q, want keep", got)
	}
	if len(svc.Spec.Ports) != 1 || svc.Spec.Ports[0].Port != 5001 {
		t.Fatalf("service ports = %+v, want the rendered port 5001", svc.Spec.Ports)
	}
}

func TestApply_ClassifiesPatchRejection(t *testing.T) {
	for _, tc := range applyCases() {
		t.Run(tc.name, func(t *testing.T) {
			cs := fake.NewClientset()
			cs.PrependReactor("patch", tc.resource, func(clienttesting.Action) (bool, runtime.Object, error) {
				return true, nil, apierrors.NewForbidden(
					schema.GroupResource{Resource: tc.resource}, applyTestName, errors.New("denied"))
			})

			err := tc.apply(t.Context(), cs)
			if !errors.Is(err, biz.ErrK8sForbidden) {
				t.Fatalf("apply error = %v, want wrapped %v", err, biz.ErrK8sForbidden)
			}
			if got := classifyApplyError(err); got != biz.BootstrapErrInsufficientRBAC {
				t.Fatalf("classifyApplyError = %q, want %q", got, biz.BootstrapErrInsufficientRBAC)
			}
			if !strings.Contains(err.Error(), "apply app runner "+tc.name) {
				t.Fatalf("error = %q, want it to name the applied resource", err.Error())
			}
		})
	}
}

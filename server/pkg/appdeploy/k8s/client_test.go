package k8s

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

var _ ProbeClient = (*realProbeClient)(nil)

func TestSetAppRunnerJoinTokenRejectsForeignSameNameSecret(t *testing.T) {
	const namespace = "ns"
	const name = "runner"
	environmentID := uuid.New()
	runnerID := uuid.New()
	existing := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels:    map[string]string{"app": "external"},
		},
		Data: map[string][]byte{
			appRunnerJoinTokenKey: []byte("external-token"),
			"other":               []byte("value"),
		},
	}
	clientset := fake.NewSimpleClientset(existing)
	client := &realProbeClient{cs: clientset}

	err := client.SetAppRunnerJoinToken(t.Context(), AppRunnerJoinTokenSpec{
		Name:      name,
		Namespace: namespace,
		Labels: map[string]string{
			appRunnerLabelApp:           appRunnerLabelAppValue,
			appRunnerLabelEnvironmentID: environmentID.String(),
			appRunnerLabelOwnerType:     appRunnerOwnerTypeEnvironment,
			appRunnerLabelOwnerID:       environmentID.String(),
			appRunnerLabelRunnerID:      runnerID.String(),
		},
		JoinToken: "runner-join-token",
	})
	if err == nil {
		t.Fatal("SetAppRunnerJoinToken succeeded for foreign Secret")
	}
	secret, err := clientset.CoreV1().Secrets(namespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get Secret: %v", err)
	}
	if got := string(secret.Data[appRunnerJoinTokenKey]); got != "external-token" {
		t.Fatalf("join token = %q, want external-token", got)
	}
	for _, action := range clientset.Actions() {
		if action.GetVerb() == "update" {
			t.Fatalf("foreign Secret was updated: %v", action)
		}
	}
}

func TestSetAppRunnerJoinTokenUpdatesOwnedSecretMetadata(t *testing.T) {
	const namespace = "ns"
	const name = "runner"
	environmentID := uuid.New()
	runnerID := uuid.New()
	ownerUID := types.UID("external-owner")
	ownershipLabels := map[string]string{
		appRunnerLabelApp:           appRunnerLabelAppValue,
		appRunnerLabelEnvironmentID: environmentID.String(),
		appRunnerLabelOwnerType:     appRunnerOwnerTypeEnvironment,
		appRunnerLabelOwnerID:       environmentID.String(),
		appRunnerLabelRunnerID:      runnerID.String(),
	}
	existing := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:            name,
			Namespace:       namespace,
			Labels:          maps.Clone(ownershipLabels),
			Annotations:     map[string]string{"external.example/key": "keep"},
			OwnerReferences: []metav1.OwnerReference{{Name: "external-owner", UID: ownerUID}},
		},
		Data: map[string][]byte{"other": []byte("value")},
	}
	existing.Labels["external.example/key"] = "keep"
	clientset := fake.NewSimpleClientset(existing)
	client := &realProbeClient{cs: clientset}
	desiredLabels := maps.Clone(ownershipLabels)

	err := client.SetAppRunnerJoinToken(t.Context(), AppRunnerJoinTokenSpec{
		Name:        name,
		Namespace:   namespace,
		Labels:      desiredLabels,
		Annotations: map[string]string{appRunnerAnnotationEnvironmentName: "production"},
		JoinToken:   "runner-join-token",
	})
	if err != nil {
		t.Fatalf("SetAppRunnerJoinToken: %v", err)
	}
	secret, err := clientset.CoreV1().Secrets(namespace).Get(t.Context(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get Secret: %v", err)
	}
	if got := string(secret.Data[appRunnerJoinTokenKey]); got != "runner-join-token" {
		t.Fatalf("join token = %q", got)
	}
	if got := string(secret.Data["other"]); got != "value" {
		t.Fatalf("other Secret data was replaced")
	}
	if got := secret.Labels["external.example/key"]; got != "keep" {
		t.Fatalf("external label = %q, want keep", got)
	}
	if got := secret.Annotations["external.example/key"]; got != "keep" {
		t.Fatalf("external annotation = %q, want keep", got)
	}
	if got := secret.Annotations[appRunnerAnnotationEnvironmentName]; got != "production" {
		t.Fatalf("environment annotation = %q, want production", got)
	}
	if len(secret.OwnerReferences) != 1 || secret.OwnerReferences[0].UID != ownerUID {
		t.Fatalf("owner references = %+v, want external owner preserved", secret.OwnerReferences)
	}
}

func TestMapK8sErrorPreservesAuthCause(t *testing.T) {
	cases := []struct {
		name string
		in   error
		want error
	}{
		{name: "unauthorized", in: apierrors.NewUnauthorized("bad token"), want: biz.ErrK8sUnauthorized},
		{name: "forbidden", in: apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "app-runner", errors.New("denied")), want: biz.ErrK8sForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mapK8sError(tc.in)
			if !errors.Is(got, tc.want) {
				t.Fatalf("mapK8sError() = %v, want errors.Is(..., %v)", got, tc.want)
			}
			var statusErr *apierrors.StatusError
			if !errors.As(got, &statusErr) {
				t.Fatalf("mapK8sError() = %v, want preserved StatusError cause", got)
			}
		})
	}
}

func TestRealProbeClientListAppRunnerNames_ListsEveryOwnedResourceName(t *testing.T) {
	environmentID := uuid.New()
	ownedLabels := map[string]string{
		appRunnerLabelApp:           appRunnerLabelAppValue,
		appRunnerLabelEnvironmentID: environmentID.String(),
	}
	client := &realProbeClient{cs: fake.NewSimpleClientset(
		deployment("owned-shared", ownedLabels),
		deployment("owned-isolated-one", ownedLabels),
		service("owned-service-only", ownedLabels),
		configMap("owned-configmap-only", ownedLabels),
		secret("owned-secret-only", ownedLabels),
		service("owned-shared", ownedLabels),
		deployment(apprunnerroute.BuildAppRunnerServiceName(environmentID), map[string]string{appRunnerLabelEnvironmentID: environmentID.String()}),
		deployment("foreign-other-app", map[string]string{appRunnerLabelApp: "other", appRunnerLabelEnvironmentID: environmentID.String()}),
		deployment("foreign-other-environment", map[string]string{appRunnerLabelApp: appRunnerLabelAppValue, appRunnerLabelEnvironmentID: uuid.NewString()}),
		service("foreign-service", map[string]string{appRunnerLabelEnvironmentID: environmentID.String()}),
	)}

	names, err := client.ListAppRunnerNames(context.Background(), AppRunnerListSpec{
		Namespace:     "ns",
		EnvironmentID: environmentID,
	})
	if err != nil {
		t.Fatalf("list app-runner names: %v", err)
	}
	want := []string{"owned-configmap-only", "owned-isolated-one", "owned-secret-only", "owned-service-only", "owned-shared"}
	if !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
}

func TestRealProbeClientDeleteAppRunner_PreservesForeignSameNameResource(t *testing.T) {
	environmentID := uuid.New()
	ownedLabels := map[string]string{
		appRunnerLabelApp:           appRunnerLabelAppValue,
		appRunnerLabelEnvironmentID: environmentID.String(),
	}
	foreignLabels := map[string]string{
		appRunnerLabelApp:           "other",
		appRunnerLabelEnvironmentID: environmentID.String(),
	}
	clientset := fake.NewSimpleClientset(
		service("collision", ownedLabels),
		secret("collision", foreignLabels),
		deployment("owned-deployment", ownedLabels),
		configMap("owned-configmap", ownedLabels),
		secret("owned-secret", ownedLabels),
	)
	client := &realProbeClient{cs: clientset}

	names, err := client.ListAppRunnerNames(context.Background(), AppRunnerListSpec{
		Namespace:     "ns",
		EnvironmentID: environmentID,
	})
	if err != nil {
		t.Fatalf("list app-runner names: %v", err)
	}
	for _, name := range names {
		if err := client.DeleteAppRunner(context.Background(), AppRunnerDeleteSpec{
			Name:          name,
			Namespace:     "ns",
			EnvironmentID: environmentID,
		}); err != nil {
			t.Fatalf("delete app-runner %q: %v", name, err)
		}
	}

	if _, err := clientset.CoreV1().Secrets("ns").Get(context.Background(), "collision", metav1.GetOptions{}); err != nil {
		t.Fatalf("foreign same-name secret was removed: %v", err)
	}
	remaining, err := client.ListAppRunnerNames(context.Background(), AppRunnerListSpec{
		Namespace:     "ns",
		EnvironmentID: environmentID,
	})
	if err != nil {
		t.Fatalf("list remaining app-runners: %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining owned app-runners = %v, want none", remaining)
	}
	for _, action := range clientset.Actions() {
		if action.GetVerb() != "delete" {
			continue
		}
		deleteAction, ok := action.(k8stesting.DeleteAction)
		if !ok {
			t.Fatalf("delete action has type %T", action)
		}
		preconditions := deleteAction.GetDeleteOptions().Preconditions
		if preconditions == nil || preconditions.UID == nil || *preconditions.UID == "" ||
			preconditions.ResourceVersion == nil || *preconditions.ResourceVersion == "" {
			t.Fatalf("delete %s/%s is missing UID/resourceVersion preconditions", action.GetResource().Resource, deleteAction.GetName())
		}
	}
}

func deployment(name string, labels map[string]string) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: testObjectMeta("deployment", name, labels)}
}

func service(name string, labels map[string]string) *corev1.Service {
	return &corev1.Service{ObjectMeta: testObjectMeta("service", name, labels)}
}

func configMap(name string, labels map[string]string) *corev1.ConfigMap {
	return &corev1.ConfigMap{ObjectMeta: testObjectMeta("configmap", name, labels)}
}

func secret(name string, labels map[string]string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: testObjectMeta("secret", name, labels)}
}

func testObjectMeta(kind, name string, labels map[string]string) metav1.ObjectMeta {
	return metav1.ObjectMeta{
		Name:            name,
		Namespace:       "ns",
		Labels:          labels,
		UID:             types.UID(kind + "-" + name),
		ResourceVersion: "1",
	}
}

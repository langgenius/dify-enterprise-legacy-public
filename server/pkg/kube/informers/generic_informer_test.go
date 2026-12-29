package informers

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/tools/cache"
)

// createTestPods creates a shared set of test pods for multiple test cases
func createTestPods() []*corev1.Pod {
	return []*corev1.Pod{
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pod1",
				Namespace: "default",
				Labels: map[string]string{
					"app":         "nginx",
					"environment": "production",
					"version":     "v1.0",
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pod2",
				Namespace: "default",
				Labels: map[string]string{
					"app":         "nginx",
					"environment": "staging",
					"version":     "v2.0",
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pod3",
				Namespace: "default",
				Labels: map[string]string{
					"app":         "apache",
					"environment": "production",
					"version":     "v1.0",
				},
			},
		},
		{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "pod4",
				Namespace: "kube-system",
				Labels: map[string]string{
					"app":         "kube-proxy",
					"environment": "system",
					"version":     "v1.0",
				},
			},
		},
	}
}

// createTestInformer creates a generic informer with shared test data
func createTestInformer(t *testing.T) (GenericInformer[*corev1.Pod], context.CancelFunc) {
	pods := createTestPods()

	// Convert to runtime.Object slice
	objs := make([]runtime.Object, len(pods))
	for i, pod := range pods {
		objs[i] = pod
	}

	// Create fake client with test data
	scheme := runtime.NewScheme()
	corev1.AddToScheme(scheme)
	fakeClient := fake.NewSimpleDynamicClient(scheme, objs...)

	config := &GenericInformerConfig{
		GroupVersionResource: GVRPod(),
	}

	informer, err := NewGenericInformerWithClient[*corev1.Pod](context.Background(), config, fakeClient)
	if err != nil {
		t.Fatalf("Failed to create informer: %v", err)
	}

	// Manually populate the informer's cache to work around fake client sync issue
	indexer := informer.GetIndexer()
	for _, pod := range pods {
		if err := indexer.Add(pod); err != nil {
			t.Fatalf("Failed to add pod to indexer: %v", err)
		}
	}

	// Start informer without waiting for sync (fake client doesn't sync properly)
	ctx, cancel := context.WithCancel(context.Background())
	if err := informer.Start(ctx, WithWaitForSync(false)); err != nil {
		t.Fatalf("Failed to start informer: %v", err)
	}

	return informer, cancel
}

// TestQueryByLabels tests label-based querying
func TestQueryByLabels(t *testing.T) {
	informer, cancel := createTestInformer(t)
	defer cancel()
	defer informer.Stop()

	// Test querying by app label
	nginxPods, err := informer.QueryByLabels(map[string]string{"app": "nginx"})
	if err != nil {
		t.Fatalf("Failed to query by labels: %v", err)
	}

	if len(nginxPods) != 2 {
		t.Errorf("Expected 2 nginx pods, got %d", len(nginxPods))
	}

	// Test querying by environment label
	prodPods, err := informer.QueryByLabels(map[string]string{"environment": "production"})
	if err != nil {
		t.Fatalf("Failed to query by environment: %v", err)
	}

	if len(prodPods) != 2 {
		t.Errorf("Expected 2 production pods, got %d", len(prodPods))
	}

	// Test querying with multiple labels
	multiPods, err := informer.QueryByLabels(map[string]string{"app": "nginx", "environment": "production"})
	if err != nil {
		t.Fatalf("Failed to query with multiple labels: %v", err)
	}

	if len(multiPods) != 1 {
		t.Errorf("Expected 1 pod matching multiple labels, got %d", len(multiPods))
	}

}

func TestGetAndList(t *testing.T) {
	informer, cancel := createTestInformer(t)
	defer cancel()
	defer informer.Stop()

	// Test Get operation
	pod, err := informer.Get("default", "pod1")
	if err != nil {
		t.Fatalf("Failed to get pod1: %v", err)
	}

	if pod.Name != "pod1" || pod.Namespace != "default" {
		t.Errorf("Expected pod1 in default namespace, got %s/%s", pod.Namespace, pod.Name)
	}

	// Test Get non-existent pod
	_, err = informer.Get("default", "non-existent")
	if err == nil {
		t.Error("Expected error when getting non-existent pod")
	}

	// Test List all pods
	allPods, err := informer.List()
	if err != nil {
		t.Fatalf("Failed to list all pods: %v", err)
	}

	if len(allPods) != 4 {
		t.Errorf("Expected 4 pods total, got %d", len(allPods))
	}

	// Test ListByNamespace
	defaultPods, err := informer.ListByNamespace("default")
	if err != nil {
		t.Fatalf("Failed to list pods in default namespace: %v", err)
	}

	if len(defaultPods) != 3 {
		t.Errorf("Expected 3 pods in default namespace, got %d", len(defaultPods))
	}

	kubeSystemPods, err := informer.ListByNamespace("kube-system")
	if err != nil {
		t.Fatalf("Failed to list pods in kube-system namespace: %v", err)
	}

	if len(kubeSystemPods) != 1 {
		t.Errorf("Expected 1 pod in kube-system namespace, got %d", len(kubeSystemPods))
	}

	// Test Get with kube-system pod
	pod4, err := informer.Get("kube-system", "pod4")
	if err != nil {
		t.Fatalf("Failed to get pod4: %v", err)
	}

	if pod4.Name != "pod4" {
		t.Errorf("Expected pod name 'pod4', got '%s'", pod4.Name)
	}

	if pod4.Namespace != "kube-system" {
		t.Errorf("Expected pod namespace 'kube-system', got '%s'", pod4.Namespace)
	}
}

// TestEventHandlers tests event handler functionality
func TestEventHandlers(t *testing.T) {
	// Create fake client
	scheme := runtime.NewScheme()
	corev1.AddToScheme(scheme)
	fakeClient := fake.NewSimpleDynamicClient(scheme)

	config := &GenericInformerConfig{
		GroupVersionResource: GVRPod(),
		Namespace:            "default",
	}

	informer, err := NewGenericInformerWithClient[*corev1.Pod](context.Background(), config, fakeClient)
	if err != nil {
		t.Fatalf("Failed to create informer: %v", err)
	}

	// Track events
	var addedPods, updatedPods, deletedPods int

	// Add event handler
	reg, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			addedPods++
		},
		UpdateFunc: func(oldObj, newObj any) {
			updatedPods++
		},
		DeleteFunc: func(obj any) {
			deletedPods++
		},
	})

	if err != nil {
		t.Fatalf("Failed to add event handler: %v", err)
	}

	if reg == nil {
		t.Error("Expected non-nil registration")
	}

	// Start informer without waiting for sync (fake client doesn't sync properly)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := informer.Start(ctx, WithWaitForSync(false)); err != nil {
		t.Fatalf("Failed to start informer: %v", err)
	}

	// Note: In a real test with a real cluster, we would create/update/delete pods
	// and verify that the event handlers are called. With the fake client,
	// we can only test that the handlers are registered without errors.

	informer.Stop()
}

// TestInformerLifecycle tests the start/stop lifecycle
func TestInformerLifecycle(t *testing.T) {
	// Create fake client
	scheme := runtime.NewScheme()
	corev1.AddToScheme(scheme)
	fakeClient := fake.NewSimpleDynamicClient(scheme)

	config := &GenericInformerConfig{
		GroupVersionResource: GVRPod(),
		Namespace:            "default",
	}

	informer, err := NewGenericInformerWithClient[*corev1.Pod](context.Background(), config, fakeClient)
	if err != nil {
		t.Fatalf("Failed to create informer: %v", err)
	}

	// Start informer without waiting for sync (fake client doesn't sync properly)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := informer.Start(ctx, WithWaitForSync(false)); err != nil {
		t.Fatalf("Failed to start informer: %v", err)
	}

	// Test double start (should return error)
	if err := informer.Start(ctx, WithWaitForSync(false)); err == nil {
		t.Error("Expected error when starting already started informer")
	}

	// Stop informer
	informer.Stop()

	// Test start after stop (should return error)
	if err := informer.Start(ctx, WithWaitForSync(false)); err == nil {
		t.Error("Expected error when starting stopped informer")
	}

	// Multiple stops should be safe
	informer.Stop()
	informer.Stop()
}

// BenchmarkQueryByLabels benchmarks label-based querying
func BenchmarkQueryByLabels(b *testing.B) {
	// Use shared test data for consistency
	pods := createTestPods()

	// Convert to runtime.Object slice
	objs := make([]runtime.Object, len(pods))
	for i, pod := range pods {
		objs[i] = pod
	}

	// Create fake client with test data
	scheme := runtime.NewScheme()
	corev1.AddToScheme(scheme)
	fakeClient := fake.NewSimpleDynamicClient(scheme, objs...)

	config := &GenericInformerConfig{
		GroupVersionResource: GVRPod(),
	}

	informer, err := NewGenericInformerWithClient[*corev1.Pod](context.Background(), config, fakeClient)
	if err != nil {
		b.Fatalf("Failed to create informer: %v", err)
	}

	// Manually populate the informer's cache to work around fake client sync issue
	indexer := informer.GetIndexer()
	for _, pod := range pods {
		if err := indexer.Add(pod); err != nil {
			b.Fatalf("Failed to add pod to indexer: %v", err)
		}
	}

	// Start informer without waiting for sync (fake client doesn't sync properly)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := informer.Start(ctx, WithWaitForSync(false)); err != nil {
		b.Fatalf("Failed to start informer: %v", err)
	}
	defer informer.Stop()

	// Benchmark querying with shared test data
	labelSelector := map[string]string{"app": "nginx"}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := informer.QueryByLabels(labelSelector)
		if err != nil {
			b.Fatalf("Query failed: %v", err)
		}
	}
}

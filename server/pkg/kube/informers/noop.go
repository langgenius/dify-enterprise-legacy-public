package informers

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/cache"
)

type noopGenericInformer[T runtime.Object] struct {
}

// AddEventHandler implements GenericInformer.
func (n *noopGenericInformer[T]) AddEventHandler(handler cache.ResourceEventHandler) (cache.ResourceEventHandlerRegistration, error) {
	panic("unimplemented")
}

// Get implements GenericInformer.
func (n *noopGenericInformer[T]) Get(namespace string, name string) (T, error) {
	panic("unimplemented")
}

// GetFromClient implements GenericInformer.
func (n *noopGenericInformer[T]) GetFromClient(ctx context.Context, namespace string, name string) (T, error) {
	panic("unimplemented")
}

// GetIndexer implements GenericInformer.
func (n *noopGenericInformer[T]) GetIndexer() cache.Indexer {
	panic("unimplemented")
}

// IsStarted implements GenericInformer.
func (n *noopGenericInformer[T]) IsStarted() bool {
	panic("unimplemented")
}

// IsStopped implements GenericInformer.
func (n *noopGenericInformer[T]) IsStopped() bool {
	panic("unimplemented")
}

// List implements GenericInformer.
func (n *noopGenericInformer[T]) List() ([]T, error) {
	panic("unimplemented")
}

// ListByNamespace implements GenericInformer.
func (n *noopGenericInformer[T]) ListByNamespace(namespace string) ([]T, error) {
	panic("unimplemented")
}

// QueryByAnnotations implements GenericInformer.
func (n *noopGenericInformer[T]) QueryByAnnotations(annotationSelector map[string]string) ([]T, error) {
	panic("unimplemented")
}

// QueryByLabels implements GenericInformer.
func (n *noopGenericInformer[T]) QueryByLabels(labelSelector map[string]string) ([]T, error) {
	panic("unimplemented")
}

// Start implements GenericInformer.
func (n *noopGenericInformer[T]) Start(ctx context.Context, opts ...StartOption) error {
	panic("unimplemented")
}

// Stop implements GenericInformer.
func (n *noopGenericInformer[T]) Stop() {
	panic("unimplemented")
}

func GetNoopGenericInformer[T runtime.Object]() GenericInformer[T] {
	return &noopGenericInformer[T]{}
}

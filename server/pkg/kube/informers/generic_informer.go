package informers

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/slice"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

const (
	defaultResyncPeriod = 3600 * time.Second
)

func GVRPod() schema.GroupVersionResource {
	return schema.GroupVersionResource{
		Group:    "",
		Version:  "v1",
		Resource: "pods",
	}
}

func GVRDifyPlugin() schema.GroupVersionResource {
	return schema.GroupVersionResource{
		Group:    "enterprise.dify.ai",
		Version:  "v1",
		Resource: "difyplugins",
	}
}

type Stoppable interface {
	Stop()
}

// GenericInformer provides a generic interface for Kubernetes resource informers
type GenericInformer[T runtime.Object] interface {
	// Start starts the informer, MUST blocks until synced (unless WithWaitForSync(false) is used)
	Start(ctx context.Context, opts ...StartOption) error
	// Stop stops the informer
	Stop()
	// GetIndexer returns the indexer
	GetIndexer() cache.Indexer
	// AddEventHandler adds an event handler
	AddEventHandler(handler cache.ResourceEventHandler) (cache.ResourceEventHandlerRegistration, error)
	// QueryByLabels queries resources by label selector
	QueryByLabels(labelSelector map[string]string) ([]T, error)
	QueryByAnnotations(annotationSelector map[string]string) ([]T, error)

	// Get retrieves a specific resource by namespace and name
	Get(namespace, name string) (T, error)
	GetFromClient(ctx context.Context, namespace, name string) (T, error)
	// List lists all resources
	List() ([]T, error)
	// ListByNamespace lists resources in a specific namespace
	ListByNamespace(namespace string) ([]T, error)
	IsStopped() bool
	IsStarted() bool
}

// GenericInformerConfig holds configuration for the generic informer
type GenericInformerConfig struct {
	// GroupVersionResource specifies the resource type
	GroupVersionResource schema.GroupVersionResource
	// Namespace limits the informer to a specific namespace (empty for all namespaces)
	Namespace string
	// ResyncPeriod is the resync period for the informer
	ResyncPeriod time.Duration
	// SchemeAdders registers additional types into the informer's scheme so that
	// unstructured objects from the API can be converted to the target type T.
	// Each function should follow the runtime.SchemeBuilder convention
	// (e.g. someGroupV1.AddToScheme).
	SchemeAdders []func(*runtime.Scheme) error
}

func (c *GenericInformerConfig) WithNamespace(namespace string) *GenericInformerConfig {
	c.Namespace = namespace
	return c
}

func DefaultInformerConfig(gvr schema.GroupVersionResource) *GenericInformerConfig {
	return &GenericInformerConfig{
		GroupVersionResource: gvr,
		ResyncPeriod:         defaultResyncPeriod,
	}
}

// genericInformer implements GenericInformer
type genericInformer[T runtime.Object] struct {
	config        *GenericInformerConfig
	dynamicClient dynamic.Interface
	informer      cache.SharedIndexInformer
	stopCh        chan struct{}
	mu            sync.RWMutex
	started       bool
	stopped       bool
	scheme        *runtime.Scheme
}

// NewGenericInformer creates a new generic informer
func NewGenericInformer[T runtime.Object](ctx context.Context, config *GenericInformerConfig, restConfig *rest.Config) (GenericInformer[T], error) {
	dynamicClient, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create dynamic client: %w", err)
	}

	return NewGenericInformerWithClient[T](ctx, config, dynamicClient)
}

// NewGenericInformerWithClient creates a new generic informer with an existing dynamic client
func NewGenericInformerWithClient[T runtime.Object](ctx context.Context, config *GenericInformerConfig, dynamicClient dynamic.Interface) (GenericInformer[T], error) {
	if config.ResyncPeriod == 0 {
		config.ResyncPeriod = 30 * time.Second
	}

	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	if err := plugincrdv1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	for _, adder := range config.SchemeAdders {
		if err := adder(scheme); err != nil {
			return nil, fmt.Errorf("failed to add custom types to scheme: %w", err)
		}
	}
	gi := &genericInformer[T]{
		config:        config,
		dynamicClient: dynamicClient,
		stopCh:        make(chan struct{}),
		scheme:        scheme,
	}

	// Create the informer
	if err := gi.createInformer(ctx); err != nil {
		return nil, err
	}

	return gi, nil
}

// createInformer creates the underlying SharedIndexInformer
func (gi *genericInformer[T]) createInformer(ctx context.Context) error {
	resource := gi.dynamicClient.Resource(gi.config.GroupVersionResource)

	// Create list/watch functions
	listFunc := func(options metav1.ListOptions) (runtime.Object, error) {
		if gi.config.Namespace != "" {
			return resource.Namespace(gi.config.Namespace).List(ctx, options)
		}
		return resource.List(ctx, options)
	}

	watchFunc := func(options metav1.ListOptions) (watch.Interface, error) {
		options.Watch = true
		if gi.config.Namespace != "" {
			return resource.Namespace(gi.config.Namespace).Watch(ctx, options)
		}
		return resource.Watch(ctx, options)
	}

	// Create the informer
	lw := &cache.ListWatch{
		ListFunc:  listFunc,
		WatchFunc: watchFunc,
	}

	objType := &unstructured.Unstructured{}
	gi.informer = cache.NewSharedIndexInformer(
		lw,
		objType,
		gi.config.ResyncPeriod,
		cache.Indexers{
			cache.NamespaceIndex: cache.MetaNamespaceIndexFunc,
			AnnotationIndex:      AnnotationIndexFunc,
			LabelIndex:           LabelIndexFunc,
		},
	)

	return nil
}

// StartOption configures the Start behavior
type StartOption func(*startOptions)

type startOptions struct {
	waitForSync bool
}

// WithWaitForSync enables or disables waiting for cache sync
func WithWaitForSync(wait bool) StartOption {
	return func(opts *startOptions) {
		opts.waitForSync = wait
	}
}

// Start starts the informer
func (gi *genericInformer[T]) Start(ctx context.Context, opts ...StartOption) error {
	gi.mu.Lock()
	defer gi.mu.Unlock()

	if gi.started {
		return fmt.Errorf("informer already started")
	}
	if gi.stopped {
		return fmt.Errorf("informer has been stopped")
	}

	gi.started = true

	// Apply options
	options := &startOptions{
		waitForSync: true, // default: wait for sync
	}
	for _, opt := range opts {
		opt(options)
	}

	// Start the informer in a goroutine
	go gi.informer.Run(gi.stopCh)

	// Wait for cache to sync with a timeout if enabled
	if options.waitForSync {
		syncCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()

		if !cache.WaitForCacheSync(syncCtx.Done(), gi.informer.HasSynced) {
			gi.Stop()
			return fmt.Errorf("failed to sync cache")
		}
	}

	return nil
}

// Stop stops the informer
func (gi *genericInformer[T]) Stop() {
	gi.mu.Lock()
	defer gi.mu.Unlock()

	if !gi.started || gi.stopped {
		return
	}

	close(gi.stopCh)
	gi.stopped = true
}

// GetIndexer returns the indexer
func (gi *genericInformer[T]) GetIndexer() cache.Indexer {
	return gi.informer.GetIndexer()
}

// AddEventHandler adds an event handler
func (gi *genericInformer[T]) AddEventHandler(handler cache.ResourceEventHandler) (cache.ResourceEventHandlerRegistration, error) {
	reg, err := gi.informer.AddEventHandler(handler)
	return reg, err
}

func (gi *genericInformer[T]) IsStopped() bool {
	return gi.stopped
}

func (gi *genericInformer[T]) IsStarted() bool {
	return gi.started
}

// convertObject converts an unstructured object to the target type T
func (gi *genericInformer[T]) convertObject(obj any) (T, error) {
	var zero T

	// First try direct type assertion
	if typedObj, ok := obj.(T); ok {
		return typedObj, nil
	}

	// If it's an unstructured object, convert it
	if unstruct, ok := obj.(*unstructured.Unstructured); ok {
		// Create a new instance of the underlying type
		// Handle pointer types by creating the pointed-to type
		targetType := reflect.TypeOf(zero)
		var target any

		if targetType.Kind() == reflect.Pointer {
			// For pointer types like *corev1.Pod, create the underlying type
			target = reflect.New(targetType.Elem()).Interface()
		} else {
			// For non-pointer types, create directly
			target = reflect.New(targetType).Interface()
		}

		if err := gi.scheme.Convert(unstruct, target, nil); err != nil {
			return zero, fmt.Errorf("failed to convert unstructured object: %w", err)
		}

		// Type assert back to T
		if converted, ok := target.(T); ok {
			return converted, nil
		}

		return zero, fmt.Errorf("conversion result is not of expected type")
	}

	return zero, fmt.Errorf("object is not of expected type or unstructured")
}

func (gi *genericInformer[T]) QueryByAnnotations(selector map[string]string) ([]T, error) {
	query := []string{}
	for k, v := range selector {
		query = append(query, fmt.Sprintf("%s=%s", k, v))
	}
	return gi.QueryByIndex(AnnotationIndex, query)
}

func (gi *genericInformer[T]) QueryByIndex(indexName string, query []string) ([]T, error) {
	if len(query) == 0 {
		return []T{}, nil
	}
	var keys []string
	var err error
	keys, err = gi.informer.GetIndexer().IndexKeys(indexName, query[0])
	if err != nil {
		return nil, err
	}
	for _, q := range query[1:] {
		indexedKeys, err := gi.informer.GetIndexer().IndexKeys(indexName, q)
		if err != nil {
			return nil, err
		}
		keys = slice.Intersect(keys, indexedKeys)
	}

	result := make([]T, 0)
	for _, key := range keys {
		obj, exists, err := gi.informer.GetIndexer().GetByKey(key)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		typedObj, err := gi.convertObject(obj)
		if err != nil {
			continue
		}
		result = append(result, typedObj)
	}

	return result, nil
}

// QueryByLabels queries resources by label selector
func (gi *genericInformer[T]) QueryByLabels(labelSelector map[string]string) ([]T, error) {
	query := []string{}
	for k, v := range labelSelector {
		query = append(query, fmt.Sprintf("%s=%s", k, v))
	}
	return gi.QueryByIndex(LabelIndex, query)
}

func (gi *genericInformer[T]) GetFromClient(ctx context.Context, namespace, name string) (T, error) {
	obj, err := gi.dynamicClient.Resource(gi.config.GroupVersionResource).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	var zero T
	if err != nil {
		return zero, err
	}
	return gi.convertObject(obj)
}

// Get retrieves a specific resource by namespace and name
func (gi *genericInformer[T]) Get(namespace, name string) (T, error) {
	var zero T

	var key string
	if namespace != "" {
		key = namespace + "/" + name
	} else {
		key = "default/" + name
	}

	obj, exists, err := gi.informer.GetIndexer().GetByKey(key)
	if err != nil {
		return zero, err
	}
	if !exists {
		return zero, errors.NewNotFound(gi.config.GroupVersionResource.GroupResource(), name)
	}

	return gi.convertObject(obj)
}

// List lists all resources
func (gi *genericInformer[T]) List() ([]T, error) {
	objs := gi.informer.GetIndexer().List()
	result := make([]T, 0, len(objs))

	for _, obj := range objs {
		typedObj, err := gi.convertObject(obj)
		if err != nil {
			continue // Skip objects that can't be converted
		}
		result = append(result, typedObj)
	}

	return result, nil
}

// ListByNamespace lists resources in a specific namespace
func (gi *genericInformer[T]) ListByNamespace(namespace string) ([]T, error) {
	objs := gi.informer.GetIndexer().List()
	var result []T

	for _, obj := range objs {
		typedObj, err := gi.convertObject(obj)
		if err != nil {
			continue // Skip objects that can't be converted
		}

		if metaObj, ok := any(typedObj).(metav1.Object); ok {
			if metaObj.GetNamespace() == namespace {
				result = append(result, typedObj)
			}
		}
	}

	return result, nil
}

// InformerManager manages multiple generic informers
type InformerManager struct {
	restConfig *rest.Config
	informers  map[string]Stoppable
	mu         sync.RWMutex
}

// NewInformerManager creates a new informer manager
func NewInformerManager(restConfig *rest.Config) *InformerManager {
	return &InformerManager{
		restConfig: restConfig,
		informers:  make(map[string]Stoppable),
	}
}

// GetOrCreateInformer gets an existing informer or creates a new one
// created informer is started automatically, so this method may block until informer is synced
func GetOrCreateInformer[T runtime.Object](ctx context.Context, im *InformerManager, config *GenericInformerConfig) (GenericInformer[T], error) {
	key := fmt.Sprintf("%s/%s/%s", config.GroupVersionResource.Group, config.GroupVersionResource.Version, config.GroupVersionResource.Resource)
	if config.Namespace != "" {
		key += "/" + config.Namespace
	}

	im.mu.Lock()
	defer im.mu.Unlock()

	if existing, exists := im.informers[key]; exists {
		if typedInformer, ok := existing.(GenericInformer[T]); ok {
			return typedInformer, nil
		}
		return nil, fmt.Errorf("informer exists but with different type")
	}

	informer, err := NewGenericInformer[T](ctx, config, im.restConfig)
	if err != nil {
		return nil, err
	}

	im.informers[key] = informer
	if !informer.IsStarted() {
		err := informer.Start(ctx)
		if err != nil {
			return nil, err
		}
	}
	return informer, nil
}

// RemoveInformer removes an informer from the manager
func (im *InformerManager) RemoveInformer(config *GenericInformerConfig) {
	key := config.GroupVersionResource.Version + "/" + config.GroupVersionResource.Resource
	if config.GroupVersionResource.Group != "" {
		key = config.GroupVersionResource.Group + "/" + key
	}
	if config.Namespace != "" {
		key += "/" + config.Namespace
	}

	im.mu.Lock()
	defer im.mu.Unlock()

	if informer, exists := im.informers[key]; exists {
		// Try to stop the informer if it has a Stop method
		if stoppable, ok := informer.(interface{ Stop() }); ok {
			stoppable.Stop()
		}
		delete(im.informers, key)
	}
}

// StopAll stops all managed informers
func (im *InformerManager) StopAll() {
	im.mu.Lock()
	defer im.mu.Unlock()

	for _, informer := range im.informers {
		informer.Stop()
	}
	im.informers = make(map[string]Stoppable)
}

func (im *InformerManager) Start(ctx context.Context) error {
	return nil
}

func (im *InformerManager) Stop(ctx context.Context) error {
	im.StopAll()
	return nil
}

package biz

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"golang.org/x/sync/singleflight"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	extclientset "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned"
	extinformers "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/informers/externalversions"
	extlisters "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/listers/api/v1beta1"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"
)

const (
	informerResync      = 10 * time.Minute
	defaultReadyTimeout = 180 * time.Second
	claimNamePrefix     = "sandbox-claim-"

	// defaultClusterDomain is the Kubernetes cluster DNS domain used to build a
	// sandbox's in-cluster address when a pod IP is not yet available.
	defaultClusterDomain = "cluster.local"
)

// ListSandboxesOptions controls optional suspended merging and tenant filtering
// in SandboxUsecase.ListSandboxes.
type ListSandboxesOptions struct {
	IncludeSuspended bool
	TenantID         string
}

// SandboxUsecase resolves logical sandboxes to Claims and coordinates their
// lifecycle with Redis. Cold archives only become visible via their manifest.
type SandboxUsecase struct {
	extCS            extclientset.Interface
	lister           extlisters.SandboxClaimNamespaceLister
	claimIndex       cache.Indexer
	warmPoolInformer informers.GenericInformer[*sandboxv1beta1.SandboxWarmPool]
	templateInformer informers.GenericInformer[*sandboxv1beta1.SandboxTemplate]
	resolver         *TemplateResolver

	namespace    string
	conf         *conf.Server_SandboxGateway
	readyTimeout time.Duration
	lockWait     time.Duration // optional override for lifecycleLockWait (defaults to 25s)
	logger       *slog.Logger
	inactivity   *InactivityTracker
	difyRedis    *redisutil.DifyRedis
	runtime      sandboxruntime.Client
	cold         *coldStore
	coldSlots    chan struct{}
	resumes      singleflight.Group
	metrics      *lifecycleMetrics
}

func NewSandboxUsecase(
	c *conf.Server,
	restConfig *rest.Config,
	extCS extclientset.Interface,
	resolver *TemplateResolver,
	inactivity *InactivityTracker,
	difyRedis *redisutil.DifyRedis,
	runtimeClient sandboxruntime.Client,
	cold *coldStore,
	logger *slog.Logger,
) (*SandboxUsecase, func(), error) {
	ctx := context.Background()
	namespace := c.SandboxGateway.Namespace

	if _, _, err := resolver.Resolve(""); err != nil {
		return nil, nil, fmt.Errorf("failed to resolve default warm pool: %w", err)
	}
	readyTimeout := c.SandboxGateway.GetSandboxReadyTimeout().AsDuration()
	if readyTimeout <= 0 {
		readyTimeout = defaultReadyTimeout
	}

	// Shared informer factory for SandboxClaims backed by the injected clientset.
	factory := extinformers.NewSharedInformerFactoryWithOptions(
		extCS, informerResync, extinformers.WithNamespace(namespace),
	)
	claimInformer := factory.Extensions().V1beta1().SandboxClaims()
	informer := claimInformer.Informer()
	if err := informer.AddIndexers(cache.Indexers{sandboxIDIndex: indexSandboxClaim}); err != nil {
		return nil, nil, fmt.Errorf("index SandboxClaims: %w", err)
	}

	stopCh := make(chan struct{})
	factory.Start(stopCh)
	synced := factory.WaitForCacheSync(stopCh)
	for typ, ok := range synced {
		if !ok {
			close(stopCh)
			return nil, nil, fmt.Errorf("failed to sync SandboxClaim informer cache: %v", typ)
		}
	}

	// Generic informers for existence checks (warm pool / template), backed by
	// the dynamic client so we don't need typed clientset calls per request.
	sandboxSchemeAdders := []func(*runtime.Scheme) error{sandboxv1beta1.AddToScheme}
	warmPoolInformer, err := informers.NewGenericInformer[*sandboxv1beta1.SandboxWarmPool](
		ctx,
		&informers.GenericInformerConfig{
			GroupVersionResource: schema.GroupVersionResource{
				Group:    sandboxv1beta1.GroupVersion.Group,
				Version:  sandboxv1beta1.GroupVersion.Version,
				Resource: "sandboxwarmpools",
			},
			Namespace:    namespace,
			ResyncPeriod: informerResync,
			SchemeAdders: sandboxSchemeAdders,
		},
		restConfig,
	)
	if err != nil {
		close(stopCh)
		factory.Shutdown()
		return nil, nil, fmt.Errorf("failed to create warm pool informer: %w", err)
	}
	if err := warmPoolInformer.Start(ctx); err != nil {
		warmPoolInformer.Stop()
		close(stopCh)
		factory.Shutdown()
		return nil, nil, fmt.Errorf("failed to start warm pool informer: %w", err)
	}

	templateInformer, err := informers.NewGenericInformer[*sandboxv1beta1.SandboxTemplate](
		ctx,
		&informers.GenericInformerConfig{
			GroupVersionResource: schema.GroupVersionResource{
				Group:    sandboxv1beta1.GroupVersion.Group,
				Version:  sandboxv1beta1.GroupVersion.Version,
				Resource: "sandboxtemplates",
			},
			Namespace:    namespace,
			ResyncPeriod: informerResync,
			SchemeAdders: sandboxSchemeAdders,
		},
		restConfig,
	)
	if err != nil {
		warmPoolInformer.Stop()
		close(stopCh)
		factory.Shutdown()
		return nil, nil, fmt.Errorf("failed to create template informer: %w", err)
	}
	if err := templateInformer.Start(ctx); err != nil {
		templateInformer.Stop()
		warmPoolInformer.Stop()
		close(stopCh)
		factory.Shutdown()
		return nil, nil, fmt.Errorf("failed to start template informer: %w", err)
	}

	effectiveCold := ResolveOSSColdConfig(c.SandboxGateway)
	uc := &SandboxUsecase{
		extCS:            extCS,
		lister:           claimInformer.Lister().SandboxClaims(namespace),
		claimIndex:       informer.GetIndexer(),
		warmPoolInformer: warmPoolInformer,
		templateInformer: templateInformer,
		resolver:         resolver,
		readyTimeout:     readyTimeout,
		namespace:        namespace,
		conf:             c.SandboxGateway,
		logger:           logger,
		inactivity:       inactivity,
		difyRedis:        difyRedis,
		runtime:          runtimeClient,
		cold:             cold,
		coldSlots:        make(chan struct{}, max(1, effectiveCold.MaxConcurrent)),
		metrics:          newLifecycleMetrics(nil),
	}
	cleanup := func() {
		templateInformer.Stop()
		warmPoolInformer.Stop()
		close(stopCh)
		factory.Shutdown()
	}

	return uc, cleanup, nil
}

func indexSandboxClaim(obj any) ([]string, error) {
	if id := obj.(*sandboxv1beta1.SandboxClaim).Labels[sandboxIDLabel]; id != "" {
		return []string{id}, nil
	}
	return nil, nil
}

func validSandboxID(id string) bool {
	return len(validation.IsDNS1123Subdomain(id)) == 0 && len(validation.IsValidLabelValue(id)) == 0
}

func (uc *SandboxUsecase) suspensionEnabled() bool {
	return uc.conf.GetWorkspaceCold().GetEnabled()
}

// cachedClaim resolves a logical ID, falling back to a pre-upgrade Claim
// whose Kubernetes name also served as its public ID.
func (uc *SandboxUsecase) cachedClaim(sandboxID string) (*sandboxv1beta1.SandboxClaim, error) {
	objects, err := uc.claimIndex.ByIndex(sandboxIDIndex, sandboxID)
	if err != nil {
		return nil, err
	}
	for _, obj := range objects {
		claim := obj.(*sandboxv1beta1.SandboxClaim)
		if isPublishedClaim(claim) {
			return claim, nil
		}
	}
	claim, err := uc.lister.Get(sandboxID)
	if k8serrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if claim.Labels[sandboxIDLabel] == "" && isPublishedClaim(claim) {
		return claim, nil
	}
	return nil, nil
}

func (uc *SandboxUsecase) claimHost(claim *sandboxv1beta1.SandboxClaim) (string, error) {
	status := claim.Status.SandboxStatus
	if len(status.PodIPs) > 0 && status.PodIPs[0] != "" {
		return status.PodIPs[0], nil
	}
	if status.Name != "" {
		return fmt.Sprintf("%s.%s.svc.%s", status.Name, uc.namespace, defaultClusterDomain), nil
	}
	return "", fmt.Errorf("sandbox %s has no reachable address yet", logicalSandboxID(claim))
}

// CreateSandbox provisions a fresh Claim and returns its stable logical ID.
func (uc *SandboxUsecase) CreateSandbox(ctx context.Context, tenantID, template string, spec *sandboxv1beta1.SandboxClaimSpec) (info *SandboxInfo, retErr error) {
	defer func() {
		if retErr != nil {
			uc.metrics.recordTransition(ctx, "create", "error", transitionErrorReason(retErr))
			return
		}
		uc.metrics.recordTransition(ctx, "create", "ok", "")
	}()

	var entropy [8]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return nil, err
	}
	prefix := "sbx-"
	if !uc.suspensionEnabled() {
		prefix = claimNamePrefix
	}
	sandboxID := fmt.Sprintf("%s%x", prefix, entropy)
	ctx, lock, release, err := uc.lockLifecycle(ctx, sandboxID, false)
	if err != nil {
		return nil, errSandboxUnavailable(err)
	}
	defer release()
	if !uc.suspensionEnabled() {
		// Old replicas look up and reap by Claim name. Seed its activity
		// before the Claim becomes visible to their informers.
		if err := uc.inactivity.activate(ctx, sandboxID, sandboxID, uc.inactivity.inactiveTTL); err != nil {
			return nil, errSandboxUnavailable(err)
		}
		defer uc.inactivity.KeepAlive(ctx, sandboxID, time.Minute)()
	}
	ready, err := uc.provisionClaim(ctx, sandboxID, tenantID, template, spec, false)
	if err != nil {
		return nil, err
	}
	if err := renewLifecycleLock(ctx, lock); err != nil {
		uc.discardClaim(ctx, ready)
		return nil, errSandboxUnavailable(err)
	}
	if err := uc.inactivity.activate(ctx, sandboxID, ready.Name, uc.inactivity.inactiveTTL); err != nil {
		uc.discardClaim(ctx, ready)
		return nil, errSandboxUnavailable(err)
	}
	uc.logger.Info("sandbox ready", "sandbox_id", sandboxID, "claim", ready.Name, "tenant_id", tenantID)
	return newSandboxInfo(ready), nil
}

func (uc *SandboxUsecase) provisionClaim(ctx context.Context, sandboxID, tenantID, template string, spec *sandboxv1beta1.SandboxClaimSpec, restoring bool) (*sandboxv1beta1.SandboxClaim, error) {
	resolvedTemplate, warmPool, err := uc.resolver.Resolve(template)
	if err != nil {
		return nil, err
	}

	if _, err := uc.templateInformer.Get(uc.namespace, resolvedTemplate); err != nil {
		if k8serrors.IsNotFound(err) {
			return nil, ErrTemplateNotFound
		}
		return nil, fmt.Errorf("failed to check template %s: %w", resolvedTemplate, err)
	}

	pool, err := uc.warmPoolInformer.Get(uc.namespace, warmPool)
	if err != nil {
		if k8serrors.IsNotFound(err) {
			return nil, ErrWarmPoolNotFound
		}
		return nil, fmt.Errorf("failed to check warm pool %s: %w", warmPool, err)
	}
	// The controller uses the WarmPool's template for the actual Pod.
	if restoring && pool.Spec.TemplateRef.Name != resolvedTemplate {
		return nil, fmt.Errorf("warm pool %s does not serve archived template %s", warmPool, resolvedTemplate)
	}

	claimSpec := spec
	if claimSpec == nil {
		claimSpec = &sandboxv1beta1.SandboxClaimSpec{
			Lifecycle: &sandboxv1beta1.Lifecycle{
				ShutdownTime: &metav1.Time{
					Time: time.Now().Add(EffectiveSandboxTTL(uc.conf)),
				},
				ShutdownPolicy:          sandboxv1beta1.ShutdownPolicyRetain,
				TTLSecondsAfterFinished: ptrInt32(120),
			},
		}
	} else {
		claimSpec = spec.DeepCopy()
	}
	claimSpec.WarmPoolRef = sandboxv1beta1.SandboxWarmPoolRef{Name: warmPool}

	annotations := map[string]string{templateAnnotation: pool.Spec.TemplateRef.Name}
	if tenantID != "" {
		annotations[tenantIDAnnotation] = tenantID
	}
	if restoring {
		annotations[initializingAnnotation] = "true"
	}

	claim := &sandboxv1beta1.SandboxClaim{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:   uc.namespace,
			Annotations: annotations,
		},
		Spec: *claimSpec,
	}
	if restoring || uc.suspensionEnabled() {
		claim.GenerateName = claimNamePrefix
		claim.Labels = map[string]string{sandboxIDLabel: sandboxID}
	} else {
		claim.Name = sandboxID
	}

	created, err := uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Create(ctx, claim, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to create sandbox claim: %w", err)
	}

	uc.logger.Info("sandbox claim created",
		"sandbox_id", sandboxID,
		"claim", created.Name,
		"template", resolvedTemplate,
		"warm_pool", warmPool,
	)

	ready, err := uc.waitForSandboxReady(ctx, created.Name)
	if err != nil {
		uc.discardClaim(ctx, created)
		return nil, err
	}
	return ready, nil
}

// publishClaim starts the inactivity window before making a ready Claim
// available to the proxy and reaper on every replica.
func (uc *SandboxUsecase) publishClaim(ctx context.Context, claim *sandboxv1beta1.SandboxClaim) error {
	if err := uc.inactivity.activate(ctx, logicalSandboxID(claim), claim.Name, uc.inactivity.inactiveTTL); err != nil {
		return fmt.Errorf("activate sandbox claim: %w", err)
	}
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{
		"uid":         claim.UID,
		"annotations": map[string]*string{initializingAnnotation: nil},
	}})
	if err != nil {
		return err
	}
	_, err = uc.extCS.ExtensionsV1beta1().SandboxClaims(uc.namespace).Patch(ctx, claim.Name, types.MergePatchType, patch, metav1.PatchOptions{})
	return err
}

// waitForSandboxReady polls the SandboxClaim informer cache until the Ready
// condition becomes True or the configured timeout expires.
func (uc *SandboxUsecase) waitForSandboxReady(ctx context.Context, claimName string) (*sandboxv1beta1.SandboxClaim, error) {
	timeout := uc.readyTimeout
	interval := 500 * time.Millisecond

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		claim, err := uc.lister.Get(claimName)
		if err == nil {
			if claim.DeletionTimestamp != nil {
				return nil, fmt.Errorf("sandbox claim %s is being terminated", claimName)
			}
			if isClaimExpired(claim) {
				return nil, fmt.Errorf("sandbox claim %s has already expired", claimName)
			}
			if isClaimReady(claim) {
				return claim, nil
			}
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("sandbox claim %s did not become ready within %s: %w", claimName, timeout, ctx.Err())
		case <-ticker.C:
		}
	}
}

func isClaimReady(claim *sandboxv1beta1.SandboxClaim) bool {
	return meta.IsStatusConditionTrue(claim.Status.Conditions, "Ready")
}

func isClaimExpired(claim *sandboxv1beta1.SandboxClaim) bool {
	ready := meta.FindStatusCondition(claim.Status.Conditions, "Ready")
	return ready != nil && ready.Reason == sandboxv1beta1.ClaimExpiredReason
}

// GetSandbox reports hot or suspended status without waking a sandbox.
func (uc *SandboxUsecase) GetSandbox(ctx context.Context, sandboxID string) (*SandboxInfo, error) {
	if !validSandboxID(sandboxID) {
		return nil, ErrSandboxNotFound(sandboxID)
	}
	claim, err := uc.cachedClaim(sandboxID)
	if err != nil {
		return nil, fmt.Errorf("failed to get sandbox %s: %w", sandboxID, err)
	}
	if claim != nil {
		return newSandboxInfo(claim), nil
	}
	if uc.cold != nil {
		readCtx, cancel := context.WithTimeout(ctx, ResolveOSSColdConfig(uc.conf).Timeout)
		defer cancel()
		manifest, exists, err := uc.cold.ReadManifest(readCtx, sandboxID)
		if err != nil {
			return nil, errSandboxUnavailable(err)
		}
		if exists && !uc.coldArchiveExpired(manifest, time.Now()) {
			return &SandboxInfo{
				ID:       sandboxID,
				Status:   StatusSuspended,
				TenantID: manifest.TenantID,
				Template: manifest.Template,
			}, nil
		}
	}
	return nil, ErrSandboxNotFound(sandboxID)
}

// ListSandboxes lists published hot Claims from the informer cache and, when
// opts.IncludeSuspended is true and cold storage is configured, merges
// unexpired suspended entries from the Redis summary index.
func (uc *SandboxUsecase) ListSandboxes(ctx context.Context, opts ListSandboxesOptions) ([]*SandboxInfo, error) {
	claims, err := uc.listClaims()
	if err != nil {
		return nil, fmt.Errorf("failed to list sandboxes: %w", err)
	}
	hotIDs := make(map[string]struct{}, len(claims))
	infos := make([]*SandboxInfo, 0, len(claims))
	for _, claim := range claims {
		if !isPublishedClaim(claim) {
			continue
		}
		id := logicalSandboxID(claim)
		if _, seen := hotIDs[id]; seen {
			continue
		}
		hotIDs[id] = struct{}{}
		info := newSandboxInfo(claim)
		if opts.TenantID != "" && info.TenantID != opts.TenantID {
			continue
		}
		infos = append(infos, info)
	}
	if opts.IncludeSuspended && uc.cold != nil {
		summaries, err := uc.ossColdIndex().List(ctx)
		if err != nil {
			return nil, errSandboxUnavailable(err)
		}
		now := time.Now()
		for _, id := range slices.Sorted(maps.Keys(summaries)) {
			if _, isHot := hotIDs[id]; isHot {
				continue
			}
			summary := summaries[id]
			if summary.ExpiresAt != nil && !now.Before(*summary.ExpiresAt) {
				continue
			}
			if opts.TenantID != "" && summary.TenantID != opts.TenantID {
				continue
			}
			infos = append(infos, &SandboxInfo{
				ID:       id,
				Status:   StatusSuspended,
				TenantID: summary.TenantID,
				Template: summary.Template,
			})
		}
	}
	return infos, nil
}

func (uc *SandboxUsecase) listClaims() ([]*sandboxv1beta1.SandboxClaim, error) {
	return uc.lister.List(labels.Everything())
}

func ptrInt32(v int32) *int32 { return &v }

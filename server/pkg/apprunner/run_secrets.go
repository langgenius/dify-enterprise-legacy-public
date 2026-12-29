package apprunner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const (
	defaultRunSecretsRefreshInterval = time.Minute
	runSecretsRefreshDeadline        = 10 * time.Second
	runSecretsExpiryPeriods          = 3
)

var (
	errRunSecretsUnavailable = errors.New("run secrets are unavailable")
	errRunSecretsExpired     = errors.New("run secrets have expired")
	errRunSecretsStopped     = errors.New("run secrets store is stopped")
)

type runSecretsEntry struct {
	snapshot  atomic.Pointer[worker.RunSecrets]
	bindingMu sync.Mutex
	revision  enterpriseclient.AssignedRevisionRef
	wake      chan struct{}
	cancel    context.CancelFunc
}

func (e *runSecretsEntry) Load() *worker.RunSecrets {
	return e.snapshot.Load()
}

func (e *runSecretsEntry) Store(snapshot *worker.RunSecrets) {
	e.snapshot.Store(snapshot)
}

func (e *runSecretsEntry) currentRevision() enterpriseclient.AssignedRevisionRef {
	e.bindingMu.Lock()
	defer e.bindingMu.Unlock()
	return e.revision
}

func (e *runSecretsEntry) rebind(next enterpriseclient.AssignedRevisionRef) error {
	e.bindingMu.Lock()
	defer e.bindingMu.Unlock()
	current := e.revision
	if revisionIdentity(next) != revisionIdentity(current) {
		return errors.New("run secrets revision identity changed")
	}
	if next.Generation < current.Generation {
		return errors.New("run secrets generation moved backwards")
	}
	if next.Generation == current.Generation {
		return nil
	}
	e.revision = next
	select {
	case e.wake <- struct{}{}:
	default:
	}
	return nil
}

func (e *runSecretsEntry) storeIfCurrent(
	revision enterpriseclient.AssignedRevisionRef,
	snapshot *worker.RunSecrets,
) {
	e.bindingMu.Lock()
	defer e.bindingMu.Unlock()
	if e.revision != revision {
		return
	}
	e.Store(snapshot)
}

type revisionFailureKey struct {
	deploymentID string
	revisionID   string
	generation   int64
}

type runSecretsStore struct {
	controlPlane    controlPlaneClient
	logger          *slog.Logger
	refreshInterval time.Duration
	// Failures reach the controller, which owns every revision state change:
	// the map holds the latest report per revision generation and survives an
	// absent consumer, while failureWake only signals, so reporting never
	// blocks the refresh loop.
	failuresMu  sync.Mutex
	failures    map[revisionFailureKey]revisionFailure
	failureWake chan struct{}

	mu      sync.Mutex
	entries map[string]*runSecretsEntry
	wg      sync.WaitGroup
	stopped bool
}

func newRunSecretsStore(
	controlPlane controlPlaneClient,
	logger *slog.Logger,
	refreshInterval time.Duration,
) *runSecretsStore {
	return &runSecretsStore{
		controlPlane:    controlPlane,
		logger:          logger,
		refreshInterval: refreshInterval,
		failures:        make(map[revisionFailureKey]revisionFailure),
		failureWake:     make(chan struct{}, 1),
		entries:         make(map[string]*runSecretsEntry),
	}
}

func (s *runSecretsStore) begin(
	parent context.Context,
	revision enterpriseclient.AssignedRevisionRef,
) (*runSecretsEntry, context.Context, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, nil, errRunSecretsStopped
	}
	if entry, ok := s.entries[revision.RevisionID]; ok && entry.cancel != nil {
		entry.cancel()
	}
	ctx, cancel := context.WithCancel(parent)
	entry := &runSecretsEntry{
		revision: revision,
		wake:     make(chan struct{}, 1),
		cancel:   cancel,
	}
	s.entries[revision.RevisionID] = entry
	s.wg.Add(1)
	return entry, ctx, nil
}

func (s *runSecretsStore) rebind(revision enterpriseclient.AssignedRevisionRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[revision.RevisionID]
	if entry == nil || entry.cancel == nil {
		return errors.New("run secrets refresh is not running")
	}
	return entry.rebind(revision)
}

func (s *runSecretsStore) done() {
	s.wg.Done()
}

func (s *runSecretsStore) slot(revisionID string) *runSecretsEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entries[revisionID]
}

func (s *runSecretsStore) admit(revisionID string, now time.Time) (*worker.RunSecrets, error) {
	snapshot, err := s.load(revisionID)
	if err != nil {
		return nil, err
	}
	if !now.Before(snapshot.ExpiresAt) {
		return nil, errRunSecretsExpired
	}
	return snapshot, nil
}

func (s *runSecretsStore) load(revisionID string) (*worker.RunSecrets, error) {
	slot := s.slot(revisionID)
	if slot == nil {
		return nil, errRunSecretsUnavailable
	}
	snapshot := slot.Load()
	if snapshot == nil {
		return nil, errRunSecretsUnavailable
	}
	return snapshot, nil
}

func (s *runSecretsStore) remove(revisionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[revisionID]
	if !ok {
		return
	}
	if entry.cancel != nil {
		entry.cancel()
	}
	delete(s.entries, revisionID)
}

func (s *runSecretsStore) removeEntry(revisionID string, entry *runSecretsEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries[revisionID] != entry {
		return
	}
	if entry.cancel != nil {
		entry.cancel()
	}
	delete(s.entries, revisionID)
}

func (s *runSecretsStore) stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	for _, entry := range s.entries {
		if entry.cancel != nil {
			entry.cancel()
		}
	}
	s.entries = make(map[string]*runSecretsEntry)
	s.mu.Unlock()
	s.wg.Wait()
}

func runSecretsRefreshInterval(configured int32) time.Duration {
	if configured == 0 {
		return defaultRunSecretsRefreshInterval
	}
	return time.Duration(configured) * time.Second
}

func jitteredRunSecretsInterval(interval time.Duration, unit float64) time.Duration {
	return time.Duration(float64(interval) * (0.8 + 0.2*unit))
}

func (r *Runner) startRunSecretsRefresh(
	ctx context.Context,
	revision enterpriseclient.AssignedRevisionRef,
	loadedRevision worker.LoadedRevision,
) error {
	r.mu.RLock()
	backgroundCtx := r.backgroundCtx
	r.mu.RUnlock()
	if backgroundCtx == nil {
		return errRunSecretsUnavailable
	}
	return r.runSecrets.startRefresh(ctx, backgroundCtx, revision, loadedRevision)
}

func (s *runSecretsStore) startRefresh(
	firstResolve context.Context,
	loopParent context.Context,
	revision enterpriseclient.AssignedRevisionRef,
	loadedRevision worker.LoadedRevision,
) error {
	slot, refreshCtx, err := s.begin(loopParent, revision)
	if err != nil {
		return errRunSecretsUnavailable
	}
	if err := s.refresh(firstResolve, revision, loadedRevision, slot); err != nil {
		s.removeEntry(revision.RevisionID, slot)
		s.done()
		return err
	}
	go s.refreshLoop(refreshCtx, loadedRevision, slot)
	return nil
}

func (s *runSecretsStore) refreshLoop(
	ctx context.Context,
	loadedRevision worker.LoadedRevision,
	entry *runSecretsEntry,
) {
	defer s.done()
	for {
		timer := time.NewTimer(jitteredRunSecretsInterval(s.refreshInterval, rand.Float64()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-entry.wake:
			timer.Stop()
		}
		revision := entry.currentRevision()
		if err := s.refresh(ctx, revision, loadedRevision, entry); err != nil && !errors.Is(err, context.Canceled) {
			if enterpriseclient.IsCredentialGone(err) {
				s.reportFailure(revisionFailure{
					deploymentID: revision.DeploymentID,
					revisionID:   revision.RevisionID,
					generation:   revision.Generation,
					stage:        FailureStageSecretPrepare,
					err:          err,
				})
			}
			s.logger.Warn("refresh app runner run secrets", "deployment_id", revision.DeploymentID, "revision_id", revision.RevisionID, "error", err)
		}
	}
}

func (s *runSecretsStore) reportFailure(failure revisionFailure) {
	s.failuresMu.Lock()
	s.failures[revisionFailureKey{
		deploymentID: failure.deploymentID,
		revisionID:   failure.revisionID,
		generation:   failure.generation,
	}] = failure
	s.failuresMu.Unlock()
	select {
	case s.failureWake <- struct{}{}:
	default:
	}
}

func (s *runSecretsStore) drainFailures() []revisionFailure {
	s.failuresMu.Lock()
	defer s.failuresMu.Unlock()
	drained := slices.Collect(maps.Values(s.failures))
	clear(s.failures)
	return drained
}

func (s *runSecretsStore) refresh(
	ctx context.Context,
	revision enterpriseclient.AssignedRevisionRef,
	loadedRevision worker.LoadedRevision,
	entry *runSecretsEntry,
) error {
	refreshCtx, cancel := context.WithTimeout(ctx, runSecretsRefreshDeadline)
	defer cancel()
	secrets, err := s.controlPlane.ResolveRevisionSecrets(refreshCtx, revision)
	if err != nil {
		if enterpriseclient.IsCredentialGone(err) {
			entry.storeIfCurrent(revision, nil)
			return worker.NewLoadFailure(appdeploy.PreparationFailureCredentialUnavailable, err)
		}
		return worker.NewLoadFailure(appdeploy.PreparationFailureRuntimeUnavailable, err)
	}
	snapshot, err := newRunSecretsSnapshot(
		secrets,
		loadedRevision.LoadPlan,
		time.Now(),
		s.refreshInterval,
	)
	if err != nil {
		return worker.NewLoadFailure(appdeploy.PreparationFailureInternal, err)
	}
	entry.storeIfCurrent(revision, snapshot)
	return nil
}

func newRunSecretsSnapshot(
	secrets enterpriseclient.RunSecrets,
	loadPlan worker.LoadPlan,
	now time.Time,
	refreshInterval time.Duration,
) (*worker.RunSecrets, error) {
	expectedEnv := make(map[string]struct{}, len(loadPlan.SecretEnvNames))
	for _, name := range loadPlan.SecretEnvNames {
		if _, ok := expectedEnv[name]; ok {
			return nil, errors.New("duplicate secret environment in load plan")
		}
		expectedEnv[name] = struct{}{}
	}
	if len(secrets.SecretEnv) != len(loadPlan.SecretEnvNames) {
		return nil, errors.New("secret environment closure does not match load plan")
	}
	for name := range expectedEnv {
		if _, ok := secrets.SecretEnv[name]; !ok {
			return nil, errors.New("secret environment closure does not match load plan")
		}
	}
	if err := checkTemplateSecretClosure(secrets.TemplateSecretEnv, loadPlan.TemplateSecretEnvNames); err != nil {
		return nil, err
	}
	expected := make(map[appdeploy.CredentialSlot]struct{}, len(loadPlan.CredentialSlots))
	for _, slot := range loadPlan.CredentialSlots {
		key := appdeploy.CredentialSlot{ProviderID: slot.ProviderID, Category: slot.Category}
		if _, ok := expected[key]; ok {
			return nil, errors.New("duplicate load plan credential slot")
		}
		expected[key] = struct{}{}
	}
	credentials := make([]worker.RunCredential, 0, len(secrets.Credentials))
	seen := make(map[appdeploy.CredentialSlot]struct{}, len(secrets.Credentials))
	for _, credential := range secrets.Credentials {
		var payload map[string]any
		if len(credential.Payload) == 0 || json.Unmarshal(credential.Payload, &payload) != nil || payload == nil {
			return nil, errors.New("invalid run credential payload")
		}
		slot := appdeploy.CredentialSlot{ProviderID: credential.ProviderID, Category: credential.Category}
		if _, ok := seen[slot]; ok {
			return nil, fmt.Errorf("duplicate run credential %s/%s", slot.ProviderID, slot.Category)
		}
		seen[slot] = struct{}{}
		credentials = append(credentials, worker.RunCredential{
			ProviderID: credential.ProviderID,
			Category:   credential.Category,
			Payload:    append([]byte(nil), credential.Payload...),
		})
	}
	if len(seen) != len(expected) {
		return nil, errors.New("credential closure does not match load plan")
	}
	for slot := range expected {
		if _, ok := seen[slot]; !ok {
			return nil, errors.New("credential closure does not match load plan")
		}
	}
	secretEnv := maps.Clone(secrets.SecretEnv)
	if secretEnv == nil {
		secretEnv = make(map[string]string)
	}
	templateSecretEnv := make([]worker.TemplateSecretEnv, 0, len(secrets.TemplateSecretEnv))
	for _, secret := range secrets.TemplateSecretEnv {
		templateSecretEnv = append(templateSecretEnv, worker.TemplateSecretEnv{
			TemplateID: secret.TemplateID,
			Key:        secret.Key,
			Value:      secret.Value,
		})
	}
	return &worker.RunSecrets{
		SecretEnv:         secretEnv,
		TemplateSecretEnv: templateSecretEnv,
		Credentials:       credentials,
		ExpiresAt:         now.Add(runSecretsExpiryPeriods * refreshInterval),
	}, nil
}

func checkTemplateSecretClosure(
	resolved []enterpriseclient.TemplateSecretEnv,
	planned []worker.TemplateSecretEnvName,
) error {
	expected := make(map[worker.TemplateSecretEnvName]struct{}, len(planned))
	for _, name := range planned {
		if _, ok := expected[name]; ok {
			return errors.New("duplicate template secret environment in load plan")
		}
		expected[name] = struct{}{}
	}
	if len(resolved) != len(expected) {
		return errors.New("template secret environment closure does not match load plan")
	}
	for _, secret := range resolved {
		name := worker.TemplateSecretEnvName{TemplateID: secret.TemplateID, Key: secret.Key}
		if _, ok := expected[name]; !ok {
			return errors.New("template secret environment closure does not match load plan")
		}
		delete(expected, name)
	}
	return nil
}

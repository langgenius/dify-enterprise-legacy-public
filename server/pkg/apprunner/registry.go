package apprunner

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

var (
	errRevisionNotAssigned              = errors.New("revision is not assigned to deployment")
	errRevisionNotServing               = errors.New("revision is not serving")
	errRunCanceled                      = errors.New("run was canceled before it started")
	errInvalidDeploymentState           = errors.New("invalid deployment state")
	errStaleDeploymentState             = errors.New("stale deployment state")
	errDeploymentCoordinatesMismatch    = errors.New("deployment coordinates mismatch")
	errObsoleteLoad                     = errors.New("obsolete revision load")
	errTaskAlreadyRunning               = errors.New("task is already running")
	errRevisionUnloadInProgress         = errors.New("revision unload is in progress")
	errRevisionOwnedByAnotherDeployment = errors.New("revision is assigned to another deployment")
)

type deploymentEntry struct {
	tenantID          string
	appID             string
	environmentID     string
	controlGeneration int64
	revisions         map[string]*revisionEntry
	serving           revisionAssignment
	preparing         revisionAssignment
}

type deploymentCoordinates struct {
	tenantID      string
	appID         string
	environmentID string
}

type deploymentState struct {
	deploymentID      string
	coordinates       deploymentCoordinates
	controlGeneration int64
	serving           revisionAssignment
	preparing         revisionAssignment
	retirements       []retirementState
}

type revisionAssignment struct {
	revisionID string
	generation int64
}

func (a revisionAssignment) matches(revisionID string, generation int64) bool {
	return a.revisionID == revisionID && a.generation == generation
}

type revisionEntry struct {
	state        RevisionState
	prepared     *PreparedRevision
	failure      *PreparationFailure
	runs         map[string]*activeRun
	quiesced     chan struct{}
	loadFailures int
	loadRetryAt  time.Time
}

func (e *revisionEntry) servesRuns() bool {
	return e.prepared != nil && e.state == RevisionReady
}

// A revision waiting out its backoff is left out of the assignment's load list
// entirely, so it neither takes a batch slot nor counts as deferred work.
func (e *revisionEntry) awaitingLoadRetry(now time.Time) bool {
	return e.state == RevisionFailed && now.Before(e.loadRetryAt)
}

type deploymentRegistry struct {
	mu          sync.RWMutex
	deployments map[string]*deploymentEntry
	// revisionOwners is written and deleted together with the deployment entry that
	// holds the revision, so a hit here can be followed into deployments unchecked.
	revisionOwners map[string]string
	results        receiptQueue
	pendingCancels map[runKey]time.Time
	now            func() time.Time
}

// cancelTombstoneTTL bounds how long a cancel that outran its run is remembered:
// past it no request identity naming that run still verifies.
const cancelTombstoneTTL = runtimeidentity.RequestIdentityLifetime + runtimeidentity.DefaultFutureSkew

func newDeploymentRegistry() *deploymentRegistry {
	return &deploymentRegistry{
		deployments:    make(map[string]*deploymentEntry),
		revisionOwners: make(map[string]string),
		results:        newReceiptQueue(),
		pendingCancels: make(map[runKey]time.Time),
		now:            func() time.Time { return time.Now().UTC() },
	}
}

func (r *deploymentRegistry) Summary() ReadySummary {
	r.mu.RLock()
	defer r.mu.RUnlock()

	summary := ReadySummary{AssignedDeployments: len(r.deployments)}
	for _, deployment := range r.deployments {
		revision := deployment.revisions[deployment.serving.revisionID]
		ready := revision != nil && revision.servesRuns()
		if ready {
			summary.ReadyDeployments++
		} else {
			summary.UnreadyDeployments++
		}
	}
	return summary
}

func (r *deploymentRegistry) StateCounts() telemetry.DeploymentStateCounts {
	r.mu.RLock()
	defer r.mu.RUnlock()

	counts := telemetry.DeploymentStateCounts{Assigned: len(r.deployments)}
	for _, deployment := range r.deployments {
		revision := deployment.revisions[selectedRevisionID(deployment)]
		state := RevisionPending
		if revision != nil && revision.state != "" {
			state = revision.state
		}
		switch state {
		case RevisionReady:
			counts.Ready++
		case RevisionLoading:
			counts.Loading++
		case RevisionPending:
			counts.Pending++
		case RevisionFailed:
			counts.Failed++
		}
	}
	return counts
}

// ServingObservations exports one entry per deployment: how the revision it
// serves is residing right now. A revision being unloaded is omitted.
func (r *deploymentRegistry) ServingObservations() []enterpriseclient.ServingObservation {
	r.mu.RLock()
	defer r.mu.RUnlock()

	observations := make([]enterpriseclient.ServingObservation, 0, len(r.deployments))
	for _, deploymentID := range sortedKeys(r.deployments) {
		deployment := r.deployments[deploymentID]
		revision := deployment.revisions[deployment.serving.revisionID]
		if revision == nil {
			continue
		}
		residency, reportable := assignmentResidency(revision.state)
		if !reportable {
			continue
		}
		observation := enterpriseclient.ServingObservation{
			DeploymentID: deploymentID,
			RevisionID:   deployment.serving.revisionID,
			Residency:    residency,
		}
		if revision.state == RevisionFailed && revision.failure != nil {
			observation.FailureStage = string(revision.failure.Stage)
			observation.Message = appdeploy.TruncateFailureMessage(revision.failure.Message)
		}
		observations = append(observations, observation)
	}
	return observations
}

func assignmentResidency(state RevisionState) (enterpriseclient.AssignmentResidency, bool) {
	switch state {
	case RevisionReady:
		return enterpriseclient.AssignmentResidencyResident, true
	case RevisionFailed:
		return enterpriseclient.AssignmentResidencyFailed, true
	case RevisionUnloading:
		return "", false
	default:
		return enterpriseclient.AssignmentResidencyLoading, true
	}
}

func selectedRevisionID(deployment *deploymentEntry) string {
	if deployment.serving.revisionID != "" {
		return deployment.serving.revisionID
	}
	if deployment.preparing.revisionID != "" {
		return deployment.preparing.revisionID
	}
	return ""
}

func (d *deploymentEntry) coordinates() deploymentCoordinates {
	return deploymentCoordinates{tenantID: d.tenantID, appID: d.appID, environmentID: d.environmentID}
}

func (d *deploymentEntry) currentAt(revisionID string, generation int64) (*revisionEntry, bool) {
	revision := d.revisions[revisionID]
	if revision == nil || revision.state == RevisionUnloading {
		return nil, false
	}
	if d.serving.matches(revisionID, generation) || d.preparing.matches(revisionID, generation) {
		return revision, true
	}
	return nil, false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (r *deploymentRegistry) allRevisionIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.deployments)*2)
	for _, deployment := range r.deployments {
		for revisionID := range deployment.revisions {
			ids = append(ids, revisionID)
		}
	}
	sort.Strings(ids)
	return ids
}

func (r *deploymentRegistry) BeginLoad(deploymentID, revisionID string, generation int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	deployment := r.deployments[deploymentID]
	if deployment == nil {
		return false, errObsoleteLoad
	}
	revision, ok := deployment.currentAt(revisionID, generation)
	if !ok {
		return false, errObsoleteLoad
	}
	if revision.servesRuns() {
		return false, nil
	}
	revision.state = RevisionLoading
	revision.failure = nil
	return true, nil
}

func (r *deploymentRegistry) MarkLoadFailedIfCurrent(
	deploymentID, revisionID string,
	generation int64,
	failureStage FailureStage,
	err error,
) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	deployment := r.deployments[deploymentID]
	if deployment == nil {
		return false
	}
	revision, ok := deployment.currentAt(revisionID, generation)
	if !ok {
		return false
	}
	revision.markFailed(r.now(), failureStage, err)
	return true
}

func (e *revisionEntry) markFailed(now time.Time, failureStage FailureStage, err error) {
	e.state = RevisionFailed
	failure := &PreparationFailure{Stage: failureStage, At: now}
	if err != nil {
		failure.Message = err.Error()
	}
	e.failure = failure
	e.loadRetryAt = now.Add(reconcileRetryDelay(e.loadFailures))
	e.loadFailures++
}

// NextLoadRetryDeadline is zero when no revision is waiting out a load backoff.
func (r *deploymentRegistry) NextLoadRetryDeadline() time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()
	var next time.Time
	for _, deployment := range r.deployments {
		for _, revision := range deployment.revisions {
			if !revision.awaitingLoadRetry(now) {
				continue
			}
			if next.IsZero() || revision.loadRetryAt.Before(next) {
				next = revision.loadRetryAt
			}
		}
	}
	return next
}

func (r *deploymentRegistry) CommitLoaded(
	deploymentID, revisionID string,
	generation int64,
	prepared PreparedRevision,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	deployment := r.deployments[deploymentID]
	if deployment == nil {
		return errObsoleteLoad
	}
	revision, ok := deployment.currentAt(revisionID, generation)
	if !ok {
		return errObsoleteLoad
	}
	committed := prepared
	revision.prepared = &committed
	revision.state = RevisionReady
	revision.failure = nil
	revision.loadFailures = 0
	revision.loadRetryAt = time.Time{}
	return nil
}

package biz

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// recoveryScanRepo serves a fixed ledger the way a keyset store does: a page
// starts after the cursor it is given, never at an offset.
type recoveryScanRepo struct {
	DeploymentRepo
	targets   []DeploymentRecoveryTarget
	snapshots map[uuid.UUID]LifecycleSnapshot
	loadErr   map[uuid.UUID]error
	scans     []DeploymentRecoveryScan
	loaded    []uuid.UUID
}

func (r *recoveryScanRepo) ListRecoveryTargets(
	_ context.Context,
	scan DeploymentRecoveryScan,
) ([]DeploymentRecoveryTarget, error) {
	r.scans = append(r.scans, scan)
	start := 0
	if scan.After != nil {
		for i, target := range r.targets {
			if target.OperationID == scan.After.OperationID {
				start = i + 1
				break
			}
		}
	}
	end := min(start+scan.Limit, len(r.targets))
	return r.targets[start:end], nil
}

func (r *recoveryScanRepo) LoadLifecycleSnapshot(_ context.Context, deploymentID uuid.UUID) (LifecycleSnapshot, error) {
	r.loaded = append(r.loaded, deploymentID)
	if err := r.loadErr[deploymentID]; err != nil {
		return LifecycleSnapshot{}, err
	}
	return r.snapshots[deploymentID], nil
}

type recoveryOperationRepo struct {
	DeploymentOperationRepo
	failed []FinalizeDeploymentOperationCmd
	err    error
}

func (r *recoveryOperationRepo) FailProcessing(_ context.Context, cmd FinalizeDeploymentOperationCmd) error {
	if r.err != nil {
		return r.err
	}
	r.failed = append(r.failed, cmd)
	return nil
}

type recoveryScanFixture struct {
	repo       *recoveryScanRepo
	operations *recoveryOperationRepo
	recovery   *DeploymentRecovery
	processing time.Time
}

func newRecoveryScanFixture() *recoveryScanFixture {
	repo := &recoveryScanRepo{
		snapshots: map[uuid.UUID]LifecycleSnapshot{},
		loadErr:   map[uuid.UUID]error{},
	}
	operations := &recoveryOperationRepo{}
	lifecycle := NewDeploymentLifecycle(DeploymentLifecycleParams{
		Deployments: repo,
		Operations:  operations,
		Logger:      discardLogger(),
	})
	return &recoveryScanFixture{
		repo:       repo,
		operations: operations,
		recovery:   NewDeploymentRecovery(repo, operations, nil, lifecycle, nil, discardLogger()),
		processing: time.Date(2026, time.August, 20, 9, 0, 0, 0, time.UTC),
	}
}

// appendTarget adds one scannable operation. Each target is a second older
// than the last so the keyset order is the insertion order.
func (f *recoveryScanFixture) appendTarget(snapshot LifecycleSnapshot, loadErr error) uuid.UUID {
	deploymentID := uuid.New()
	f.processing = f.processing.Add(time.Second)
	f.repo.targets = append(f.repo.targets, DeploymentRecoveryTarget{
		OperationID:  uuid.New(),
		ProcessingAt: f.processing,
		DeploymentID: &deploymentID,
	})
	f.repo.snapshots[deploymentID] = snapshot
	if loadErr != nil {
		f.repo.loadErr[deploymentID] = loadErr
	}
	return deploymentID
}

func (f *recoveryScanFixture) appendOrphan() uuid.UUID {
	f.processing = f.processing.Add(time.Second)
	target := DeploymentRecoveryTarget{OperationID: uuid.New(), ProcessingAt: f.processing}
	f.repo.targets = append(f.repo.targets, target)
	return target.OperationID
}

func idleSnapshot() LifecycleSnapshot {
	return LifecycleSnapshot{
		Ref:     DeploymentRef{EnvironmentID: uuid.New()},
		Control: DeploymentControlState{Admission: AdmissionStateOpen},
	}
}

// inconsistentSnapshot names the same revision in both roles, which no
// transition can produce and every classifier reports as inconsistent.
func inconsistentSnapshot() LifecycleSnapshot {
	revisionID := uuid.New()
	return LifecycleSnapshot{
		Ref: DeploymentRef{EnvironmentID: uuid.New()},
		Control: DeploymentControlState{
			ServingRevisionID:   &revisionID,
			CandidateRevisionID: &revisionID,
			Admission:           AdmissionStateOpen,
		},
	}
}

// A row that never settles must not keep the rows behind it from being
// reached: the cursor moves past it inside the same round.
func TestRecoveryScanReachesRowsBehindAFullPageOfPoison(t *testing.T) {
	f := newRecoveryScanFixture()
	poison := errors.New("storage unavailable")
	for range recoveryPageSize {
		f.appendTarget(idleSnapshot(), poison)
	}
	reachable := f.appendTarget(idleSnapshot(), nil)

	result, err := f.recovery.Run(t.Context(), time.Now().UTC(), time.Hour, 2*recoveryPageSize)

	require.NoError(t, err)
	require.Equal(t, recoveryPageSize+1, result.Scanned)
	require.Equal(t, recoveryPageSize, result.Failed)
	require.Contains(t, f.repo.loaded, reachable)
	require.Len(t, f.repo.scans, 2)
	require.Nil(t, f.repo.scans[0].After)
	require.NotNil(t, f.repo.scans[1].After)
	require.Equal(t, f.repo.targets[recoveryPageSize-1].OperationID, f.repo.scans[1].After.OperationID)
	require.Equal(t, f.repo.targets[recoveryPageSize-1].ProcessingAt, f.repo.scans[1].After.ProcessingAt)
}

func TestRecoveryScanStopsAtTheRoundLimit(t *testing.T) {
	f := newRecoveryScanFixture()
	for range 3 {
		f.appendTarget(idleSnapshot(), nil)
	}

	result, err := f.recovery.Run(t.Context(), time.Now().UTC(), time.Hour, 2)

	require.NoError(t, err)
	require.Equal(t, 2, result.Scanned)
	require.Len(t, f.repo.loaded, 2)
}

func TestRecoveryScanCountsInconsistentRowsAndKeepsGoing(t *testing.T) {
	f := newRecoveryScanFixture()
	f.appendTarget(inconsistentSnapshot(), nil)
	settled := f.appendTarget(idleSnapshot(), nil)

	result, err := f.recovery.Run(t.Context(), time.Now().UTC(), time.Hour, recoveryPageSize)

	require.NoError(t, err)
	require.Equal(t, 2, result.Scanned)
	require.Equal(t, 1, result.Inconsistent)
	require.Zero(t, result.Failed)
	require.Contains(t, f.repo.loaded, settled)
}

// An operation the crash caught before its deployment row existed has no
// lifecycle state to classify, so recovery finalizes it as interrupted.
func TestRecoveryFinalizesOperationWithoutDeployment(t *testing.T) {
	f := newRecoveryScanFixture()
	orphan := f.appendOrphan()
	now := time.Date(2026, time.August, 20, 12, 0, 0, 0, time.UTC)

	result, err := f.recovery.Run(t.Context(), now, time.Hour, recoveryPageSize)

	require.NoError(t, err)
	require.Equal(t, 1, result.Recovered)
	require.Empty(t, f.repo.loaded)
	require.Len(t, f.operations.failed, 1)
	require.Equal(t, orphan, f.operations.failed[0].ID)
	require.Equal(t, DeploymentOperationFailureCodeDeploymentInterrupted, f.operations.failed[0].Failure.Code)
	require.Equal(t, now, f.operations.failed[0].FinalizedAt)
}

// The scan asks the store for operations that entered processing before the
// stale deadline, so a request still within its window is never swept.
func TestRecoveryScanAsksForOperationsPastTheStaleDeadline(t *testing.T) {
	f := newRecoveryScanFixture()
	now := time.Date(2026, time.August, 20, 12, 0, 0, 0, time.UTC)

	_, err := f.recovery.Run(t.Context(), now, 10*time.Minute, recoveryPageSize)

	require.NoError(t, err)
	require.Len(t, f.repo.scans, 1)
	require.Equal(t, now.Add(-10*time.Minute), f.repo.scans[0].ProcessingBefore)
	require.Equal(t, recoveryPageSize, f.repo.scans[0].Limit)
}

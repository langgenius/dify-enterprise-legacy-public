package worker

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakeMetricsSink struct {
	mu sync.Mutex

	submits       []submitRecord
	queueWaits    int
	taskDur       []taskDurationRecord
	taskTimeouts  int
	framesDropped map[string]int
	staleFrames   int
	cancels       map[string]int
	restarts      map[string]int
}

type submitRecord struct {
	result, reason, responseMode string
}

type taskDurationRecord struct {
	result, reason, responseMode string
}

func (s *fakeMetricsSink) RecordSubmit(_ context.Context, result, reason, responseMode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.submits = append(s.submits, submitRecord{result, reason, responseMode})
}

func (s *fakeMetricsSink) RecordQueueWait(_ context.Context, _ time.Duration, _ string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queueWaits++
}

func (s *fakeMetricsSink) RecordTaskDuration(_ context.Context, _ time.Duration, result, reason, responseMode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taskDur = append(s.taskDur, taskDurationRecord{result, reason, responseMode})
}

func (s *fakeMetricsSink) RecordTaskTimeout(_ context.Context, _ string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taskTimeouts++
}

func (s *fakeMetricsSink) RecordFrameDropped(_ context.Context, frameType string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.framesDropped == nil {
		s.framesDropped = map[string]int{}
	}
	s.framesDropped[frameType]++
}

func (s *fakeMetricsSink) RecordStaleFrame(_ context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.staleFrames++
}

func (s *fakeMetricsSink) RecordCancel(_ context.Context, outcome string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancels == nil {
		s.cancels = map[string]int{}
	}
	s.cancels[outcome]++
}

func (s *fakeMetricsSink) RecordRestart(_ context.Context, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.restarts == nil {
		s.restarts = map[string]int{}
	}
	s.restarts[reason]++
}

func (s *fakeMetricsSink) cancelCount(outcome string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancels[outcome]
}

func (s *fakeMetricsSink) restartCount(reason string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restarts[reason]
}

func (s *fakeMetricsSink) restartReasons() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.restarts)
}

func (s *fakeMetricsSink) submitRecords() []submitRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]submitRecord(nil), s.submits...)
}

func (s *fakeMetricsSink) taskDurations() []taskDurationRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]taskDurationRecord(nil), s.taskDur...)
}

func (s *fakeMetricsSink) timeouts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.taskTimeouts
}

func (s *fakeMetricsSink) queueWaitCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queueWaits
}

func TestWorkerSubmitRecordsAccepted(t *testing.T) {
	sink := &fakeMetricsSink{}
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactoryAndMetrics(stubConfig(t, 1), fw, sink)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	_, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins", TaskID: "t", WorkflowID: "wf_1"})
	require.NoError(t, err)

	results := map[string]int{}
	for _, r := range sink.submitRecords() {
		results[r.result]++
	}
	require.Positive(t, results["accepted"], "a submit with room records accepted")
}

func TestWorkerSubmitRecordsQueueFullWhenSaturated(t *testing.T) {
	sink := &fakeMetricsSink{}
	fw := newFakeWorkerFactory()
	release := make(chan struct{})
	fw.prep = func(_ int, w *fakeProcess) {
		w.runTaskRelease = release
	}
	mgr := newPoolWithFactoryAndMetrics(stubConfig(t, 1), fw, sink)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins")

	_, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins", TaskID: "t0", WorkflowID: "wf_1"})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return fw.worker(0).runs() >= 1
	}, time.Second, time.Millisecond, "worker must have dequeued and entered RunTask")

	for range 4 {
		_, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins", TaskID: "t", WorkflowID: "wf_1"})
		require.NoError(t, err)
	}
	_, err = mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins", TaskID: "overflow", WorkflowID: "wf_1"})
	require.ErrorIs(t, err, ErrQueueFull)

	close(release)

	reasons := map[string]int{}
	for _, r := range sink.submitRecords() {
		if r.reason != "" {
			reasons[r.reason]++
		}
	}
	require.Positive(t, reasons["queue_full"], "queue_full must be recorded when the queue is full")
}

func TestWorkerSubmitRecordsStoppedAfterStop(t *testing.T) {
	sink := &fakeMetricsSink{}
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactoryAndMetrics(stubConfig(t, 1), fw, sink)
	require.NoError(t, mgr.Start(context.Background()))

	mgr.Stop()
	_, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins", TaskID: "t", WorkflowID: "wf_1"})
	require.Error(t, err)

	reasons := map[string]int{}
	for _, r := range sink.submitRecords() {
		if r.reason != "" {
			reasons[r.reason]++
		}
	}
	require.Positive(t, reasons["stopped"], "stopped must be recorded after Stop")
}

func TestWorkerMetricsSinkRecordsTaskDurationAndQueueWait(t *testing.T) {
	sink := &fakeMetricsSink{}
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactoryAndMetrics(stubConfig(t, 1), fw, sink)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_ok", WorkflowID: "wf_1", RevisionID: "ins_1", ResponseMode: "blocking"})
	require.NoError(t, err)
	select {
	case outcome := <-exec.Outcome:
		require.Nil(t, outcome.Error)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for result")
	}

	require.Eventually(t, func() bool {
		return len(sink.taskDurations()) >= 1 && sink.queueWaitCalls() >= 1
	}, time.Second, 5*time.Millisecond)

	durs := sink.taskDurations()
	require.Equal(t, "success", durs[0].result, "a completed task records a success duration")
	require.Equal(t, "blocking", durs[0].responseMode)
}

func TestWorkerMetricsSinkRecordsTaskTimeout(t *testing.T) {
	sink := &fakeMetricsSink{}
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		w.runTaskErr = context.DeadlineExceeded
	}
	cfg := stubConfig(t, 1)
	mgr := newPoolWithFactoryAndMetrics(cfg, fw, sink)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_timeout", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case outcome := <-exec.Outcome:
		require.NotNil(t, outcome.Error)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for timeout error")
	}

	require.Eventually(t, func() bool {
		return sink.timeouts() == 1
	}, time.Second, 5*time.Millisecond)
}

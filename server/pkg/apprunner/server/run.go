package server

import (
	"context"
	"errors"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

func serveRun(ctx kratoshttp.Context, delivery *runDelivery) error {
	// Nothing reads the run's events once this returns, so a run that ended early is
	// told to stop delivering rather than left forwarding to a reader that is gone.
	defer delivery.session.Cancel(errResponseClosed)
	if delivery.mode == apprunner.ResponseModeStreaming {
		return streamRun(ctx, delivery)
	}
	return blockRun(ctx, delivery)
}

type runSession interface {
	WorkflowRunID() string
	Events() <-chan apprunner.Event
	Wait(context.Context) (apprunner.RunTerminal, error)
	Cancel(cause error)
}

var (
	errClientDisconnected = errors.New("client disconnected")
	errResponseClosed     = errors.New("response closed")
)

// runDelivery reports how a response reached its client exactly once, over a
// context that outlives the request: a client that vanished is worth recording.
type runDelivery struct {
	session runSession
	target  apprunner.WorkflowTarget
	metrics *telemetry.Metrics
	ctx     context.Context
	mode    string
	start   time.Time

	recorded     bool
	ttftObserved bool
}

func newRunDelivery(
	reqCtx context.Context,
	metrics *telemetry.Metrics,
	target apprunner.WorkflowTarget,
	mode string,
	session runSession,
	start time.Time,
) *runDelivery {
	return &runDelivery{
		session: session,
		target:  target,
		metrics: metrics,
		ctx:     context.WithoutCancel(reqCtx),
		mode:    mode,
		start:   start,
	}
}

func (d *runDelivery) observeDelivery(outcome string) {
	if d.recorded {
		return
	}
	d.recorded = true
	d.metrics.ObserveDelivery(d.ctx, d.mode, outcome)
}

func (d *runDelivery) delivered(err error) error {
	if err != nil {
		d.observeDelivery(telemetry.DeliveryWriteFailed)
		return err
	}
	d.observeDelivery(telemetry.DeliveryCompleted)
	return nil
}

func (d *runDelivery) firstToken(ctx context.Context) {
	if d.ttftObserved {
		return
	}
	d.ttftObserved = true
	d.metrics.ObserveRuntimeTTFT(ctx, apprunner.ResponseModeStreaming, time.Since(d.start))
}

func (d *runDelivery) clientGone() error {
	d.session.Cancel(errClientDisconnected)
	d.observeDelivery(telemetry.DeliveryClientDisconnected)
	return nil
}

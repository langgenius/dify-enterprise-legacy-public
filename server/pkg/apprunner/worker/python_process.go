package worker

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

type pythonProcess struct {
	id        int
	cfg       Config
	logger    *slog.Logger
	socketDir string
	conn      net.Conn
	pid       int
	terminate func() error
	writeMu   contextLock
	stopOnce  sync.Once

	pending     *pendingTable
	telemetryCh chan businessTelemetryEvent
	metrics     WorkerMetricsSink

	readerErrMu sync.Mutex
	readerErr   error

	onReaderExit func(error)

	telemetrySink BusinessTelemetrySink
}

type businessTelemetryEvent struct {
	workflow *telemetry.WorkflowRunEvent
	node     *telemetry.NodeExecutionEvent
}

func (p *Pool) newPythonProcess(workerID int, socketDir string, logger *slog.Logger) *pythonProcess {
	python := &pythonProcess{
		id:            workerID,
		cfg:           p.cfg,
		logger:        logger,
		socketDir:     socketDir,
		pending:       newPendingTable(),
		telemetryCh:   make(chan businessTelemetryEvent, telemetryBuffer),
		metrics:       p.metrics,
		telemetrySink: p.currentTelemetrySink(),
	}
	return python
}

func (p *Pool) finishProcessStartup(ctx context.Context, listener net.Listener, python *pythonProcess) error {
	startupCtx, cancel := context.WithTimeout(ctx, p.cfg.StartupTimeout)
	defer cancel()
	defer listener.Close()

	type acceptResult struct {
		conn net.Conn
		err  error
	}
	acceptCh := make(chan acceptResult, 1)
	go func() {
		if unixListener, ok := listener.(*net.UnixListener); ok {
			_ = unixListener.SetDeadline(time.Now().Add(p.cfg.StartupTimeout))
		}
		conn, err := listener.Accept()
		acceptCh <- acceptResult{conn: conn, err: err}
	}()

	select {
	case result := <-acceptCh:
		if result.err != nil {
			if result.conn != nil {
				_ = result.conn.Close()
			}
			python.Stop()
			return fmt.Errorf("accept worker socket: %w", result.err)
		}
		python.conn = result.conn
	case <-startupCtx.Done():
		_ = listener.Close()
		result := <-acceptCh
		if result.conn != nil {
			_ = result.conn.Close()
		}
		python.Stop()
		return fmt.Errorf("python worker startup timeout: %w", startupCtx.Err())
	}

	go python.readLoop()
	go python.telemetryLoop()

	if err := python.Ping(startupCtx); err != nil {
		python.Stop()
		return fmt.Errorf("ping python worker: %w", err)
	}
	return nil
}

func (p *pythonProcess) Stop() {
	p.stopOnce.Do(func() {
		if p.conn != nil {
			_ = p.conn.Close()
		}
		if p.terminate != nil {
			if err := p.terminate(); err != nil {
				p.logger.Warn("terminate worker failed",
					"worker_id", p.id, "pid", p.pid, "error", err)
			}
		}
		if p.socketDir != "" {
			_ = os.RemoveAll(p.socketDir)
		}
	})
}

// readLoop is the single reader: it owns the read end of conn and is the only
// producer of reader errors.
func (p *pythonProcess) readLoop() {
	for {
		env, err := p.readFrame()
		if err != nil {
			p.failReader(err)
			return
		}
		p.route(env)
	}
}

func (p *pythonProcess) route(env frameEnvelope) {
	if env.Type == "node_telemetry" || env.Type == "workflow_telemetry" {
		entry, ok := p.pending.lookup(env.RequestID)
		if !ok || entry.telemetryHandler == nil {
			p.recordStale()
			return
		}
		entry.telemetryHandler(env)
		return
	}

	entry, ok := p.pending.lookup(env.RequestID)
	if !ok {
		p.recordStale()
		p.logger.Warn("apprunner ipc dropped frame for unknown request",
			"worker_id", p.id, "type", env.Type, "request_id", env.RequestID)
		return
	}
	// The pending channel is buffered and its consumer never blocks on downstream
	// I/O, so this send only parks while the consumer is mid-iteration. done
	// unblocks a send to a deregistered entry.
	select {
	case entry.ch <- env:
	case <-entry.done:
		p.recordStale()
	}
}

func (p *pythonProcess) failReader(err error) {
	p.readerErrMu.Lock()
	if p.readerErr == nil {
		p.readerErr = err
	}
	p.readerErrMu.Unlock()
	p.pending.closeAll()
	close(p.telemetryCh)
	p.onReaderExit(err)
}

func (p *pythonProcess) lastReaderErr() error {
	p.readerErrMu.Lock()
	defer p.readerErrMu.Unlock()
	if p.readerErr != nil {
		return p.readerErr
	}
	return errReaderClosed
}

func (p *pythonProcess) telemetryLoop() {
	for event := range p.telemetryCh {
		if event.workflow != nil {
			_ = p.telemetrySink.EmitWorkflowRunEvent(context.Background(), *event.workflow)
			continue
		}
		_ = p.telemetrySink.EmitNodeExecutionEvent(context.Background(), *event.node)
	}
}

func (p *pythonProcess) telemetryHandler(loadedRevision LoadedRevision, task RunTask) func(frameEnvelope) {
	return func(env frameEnvelope) {
		var event businessTelemetryEvent
		switch env.Type {
		case "node_telemetry":
			node, ok := buildNodeExecutionEvent(loadedRevision, task, env.Data)
			if !ok {
				return
			}
			event.node = &node
		case "workflow_telemetry":
			workflow, ok := buildWorkflowRunEvent(loadedRevision, task, env.Data)
			if !ok {
				return
			}
			event.workflow = &workflow
		default:
			return
		}
		select {
		case p.telemetryCh <- event:
		default:
			p.recordDrop(env.Type)
		}
	}
}

func (p *pythonProcess) recordDrop(frameType string) {
	p.metrics.RecordFrameDropped(context.Background(), frameType)
}

func (p *pythonProcess) recordStale() {
	p.metrics.RecordStaleFrame(context.Background())
}

// The caller consumes the channel until the terminal frame or ctx end, then
// invokes deregister; on write failure call deregisters itself.
func (p *pythonProcess) call(ctx context.Context, env frameEnvelope, buf int, telemetryHandler func(frameEnvelope)) (<-chan frameEnvelope, func(), error) {
	ch, ok := p.pending.register(env.RequestID, buf, telemetryHandler)
	if !ok {
		return nil, func() {}, p.lastReaderErr()
	}
	deregister := func() { p.pending.deregister(env.RequestID) }
	if err := p.writeFrame(ctx, env); err != nil {
		deregister()
		return nil, func() {}, err
	}
	return ch, deregister, nil
}

package worker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	ipcFrameHeaderSize = 4
	ipcMaxFrameSize    = 16 << 20
	workerStopTimeout  = 2 * time.Second

	runStreamBuffer = 256
	controlBuffer   = 1
	telemetryBuffer = 256
)

func NewTransportID(prefix string) string {
	return fmt.Sprintf("%s_%s", prefix, uuid.NewString())
}

var (
	errReaderClosed = errors.New("worker reader closed")

	// errLocalFrame marks a send failure that happened before any byte reached the
	// worker: the request is at fault, the worker is healthy, restarting fixes nothing.
	errLocalFrame = errors.New("local ipc frame error")

	errFrameTooLarge = fmt.Errorf("%w: ipc frame too large", errLocalFrame)
)

type pendingEntry struct {
	ch               chan frameEnvelope
	done             chan struct{}
	telemetryHandler func(frameEnvelope)
}

type pendingTable struct {
	mu      sync.Mutex
	pending map[string]pendingEntry
	closed  bool
}

// contextLock is a zero-value, context-aware mutex: IPC writes share one stream,
// but cancellation must still bound time spent waiting for an earlier writer.
type contextLock struct {
	once  sync.Once
	token chan struct{}
}

func (l *contextLock) lock(ctx context.Context) error {
	l.once.Do(func() {
		l.token = make(chan struct{}, 1)
		l.token <- struct{}{}
	})
	select {
	case <-l.token:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *contextLock) unlock() {
	l.token <- struct{}{}
}

func newPendingTable() *pendingTable {
	return &pendingTable{pending: make(map[string]pendingEntry)}
}

func (t *pendingTable) register(requestID string, buf int, telemetryHandler func(frameEnvelope)) (chan frameEnvelope, bool) {
	entry := pendingEntry{ch: make(chan frameEnvelope, buf), done: make(chan struct{}), telemetryHandler: telemetryHandler}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil, false
	}
	t.pending[requestID] = entry
	return entry.ch, true
}

// deregister closes the entry's done channel so a reader mid-send (which already
// passed lookup) unblocks instead of stalling on an abandoned channel.
func (t *pendingTable) deregister(requestID string) {
	t.mu.Lock()
	if entry, ok := t.pending[requestID]; ok {
		close(entry.done)
		delete(t.pending, requestID)
	}
	t.mu.Unlock()
}

func (t *pendingTable) lookup(requestID string) (pendingEntry, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	entry, ok := t.pending[requestID]
	return entry, ok
}

// Callers reading a pending channel then observe a closed channel (zero envelope)
// and must fall back to the reader error.
func (t *pendingTable) closeAll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.closed = true
	for id, entry := range t.pending {
		close(entry.ch)
		delete(t.pending, id)
	}
}

type workerSocket struct {
	dir      string
	path     string
	listener net.Listener
}

func newWorkerSocket(id int) (workerSocket, error) {
	dir, err := os.MkdirTemp("", fmt.Sprintf("apprunner-worker-%d-", id))
	if err != nil {
		return workerSocket{}, fmt.Errorf("create worker socket dir: %w", err)
	}
	path := filepath.Join(dir, "worker.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		_ = os.RemoveAll(dir)
		return workerSocket{}, fmt.Errorf("listen worker socket: %w", err)
	}
	return workerSocket{dir: dir, path: path, listener: listener}, nil
}

func (p *pythonProcess) writeFrame(ctx context.Context, env frameEnvelope) error {
	if p.conn == nil {
		return fmt.Errorf("worker socket is not connected")
	}
	if err := p.writeMu.lock(ctx); err != nil {
		return fmt.Errorf("wait for ipc writer: %w", err)
	}
	defer p.writeMu.unlock()

	if deadline, ok := ctx.Deadline(); ok {
		_ = p.conn.SetWriteDeadline(deadline)
	} else {
		_ = p.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	}
	defer p.conn.SetWriteDeadline(time.Time{})

	payload, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("%w: marshal ipc frame: %w", errLocalFrame, err)
	}
	if len(payload) > ipcMaxFrameSize {
		return errFrameTooLarge
	}
	header := make([]byte, ipcFrameHeaderSize)
	binary.BigEndian.PutUint32(header, uint32(len(payload)))
	if _, err := p.conn.Write(header); err != nil {
		return fmt.Errorf("write ipc frame header: %w", err)
	}
	if _, err := p.conn.Write(payload); err != nil {
		return fmt.Errorf("write ipc frame payload: %w", err)
	}
	return nil
}

func (p *pythonProcess) readFrame() (frameEnvelope, error) {
	header := make([]byte, ipcFrameHeaderSize)
	if _, err := io.ReadFull(p.conn, header); err != nil {
		return frameEnvelope{}, fmt.Errorf("read ipc frame header: %w", err)
	}
	size := binary.BigEndian.Uint32(header)
	if size == 0 || size > ipcMaxFrameSize {
		return frameEnvelope{}, fmt.Errorf("invalid ipc frame size %d", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(p.conn, payload); err != nil {
		return frameEnvelope{}, fmt.Errorf("read ipc frame payload: %w", err)
	}
	var env frameEnvelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return frameEnvelope{}, fmt.Errorf("decode ipc frame: %w", err)
	}
	if strings.TrimSpace(env.Type) == "" {
		return frameEnvelope{}, fmt.Errorf("ipc frame type is required")
	}
	return env, nil
}

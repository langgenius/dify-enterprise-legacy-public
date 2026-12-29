package worker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"time"
)

// forkServerClient correlates responses to requests purely by order, so requests
// are serialized and any Encode/Read error is fatal to the conn: it is closed
// immediately and the next call dials a fresh one, rather than risking that call
// reading a response meant for the one that just failed.
type forkServerClient struct {
	controlSocketPath string

	mu     sync.Mutex
	conn   net.Conn
	r      *bufio.Reader
	enc    *json.Encoder
	broken bool
}

// retryFor absorbs the race between starting the fork-server process and it
// binding the socket; retryFor <= 0 means a single attempt.
func newForkServerClientWithRetry(ctx context.Context, controlSocketPath string, retryFor time.Duration) (*forkServerClient, error) {
	deadline := time.Now().Add(retryFor)
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		conn, err := net.Dial("unix", controlSocketPath)
		if err == nil {
			return &forkServerClient{
				controlSocketPath: controlSocketPath,
				conn:              conn,
				r:                 bufio.NewReader(conn),
				enc:               json.NewEncoder(conn),
			}, nil
		}
		if retryFor <= 0 {
			return nil, fmt.Errorf("dial fork-server control socket: %w", err)
		}
		wait := time.Until(deadline)
		if wait <= 0 {
			return nil, fmt.Errorf("dial fork-server control socket: %w", err)
		}
		if wait > 20*time.Millisecond {
			wait = 20 * time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
}

func (c *forkServerClient) redialLocked() error {
	if !c.broken {
		return nil
	}
	conn, err := net.Dial("unix", c.controlSocketPath)
	if err != nil {
		return fmt.Errorf("reconnect fork-server control socket: %w", err)
	}
	_ = c.conn.Close()
	c.conn = conn
	c.r = bufio.NewReader(conn)
	c.enc = json.NewEncoder(conn)
	c.broken = false
	return nil
}

func (c *forkServerClient) failLocked() {
	c.broken = true
	_ = c.conn.Close()
}

type forkSpawnResponse struct {
	OK     bool   `json:"ok"`
	PID    int    `json:"pid"`
	Handle string `json:"handle"`
	Error  string `json:"error"`
}

type forkSpawnRequest struct {
	Cmd      string `json:"cmd"`
	Socket   string `json:"socket"`
	WorkerID int    `json:"worker_id"`
}

type forkTerminateRequest struct {
	Cmd      string `json:"cmd"`
	WorkerID int    `json:"worker_id"`
	Handle   string `json:"handle"`
}

func (c *forkServerClient) roundTrip(ctx context.Context, command string, request any) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.redialLocked(); err != nil {
		return nil, err
	}

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
		defer func() { _ = c.conn.SetDeadline(time.Time{}) }()
	}

	if err := c.enc.Encode(request); err != nil {
		c.failLocked()
		return nil, fmt.Errorf("send %s request: %w", command, err)
	}
	line, err := c.r.ReadBytes('\n')
	if err != nil {
		c.failLocked()
		return nil, fmt.Errorf("read %s response: %w", command, err)
	}
	return line, nil
}

// Terminate takes the handle, not the pid: a recycled pid must never name a live worker.
func (c *forkServerClient) Spawn(ctx context.Context, workerSocketPath string, workerID int) (int, string, error) {
	line, err := c.roundTrip(ctx, "spawn", forkSpawnRequest{Cmd: "spawn", Socket: workerSocketPath, WorkerID: workerID})
	if err != nil {
		return 0, "", err
	}
	var resp forkSpawnResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return 0, "", fmt.Errorf("parse spawn response: %w", err)
	}
	if !resp.OK {
		return 0, "", fmt.Errorf("fork-server spawn worker %d: %s", workerID, resp.Error)
	}
	return resp.PID, resp.Handle, nil
}

type forkTerminateResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// The fork-server owns the kill and reap under a single-threaded control loop, so
// termination cannot race an async reap into a recycled pid. Terminating a worker
// that already exited answers ok rather than an error.
func (c *forkServerClient) Terminate(ctx context.Context, workerID int, handle string) error {
	line, err := c.roundTrip(ctx, "terminate", forkTerminateRequest{Cmd: "terminate", WorkerID: workerID, Handle: handle})
	if err != nil {
		return err
	}
	var resp forkTerminateResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("parse terminate response: %w", err)
	}
	if !resp.OK {
		return fmt.Errorf("fork-server terminate worker %d: %s", workerID, resp.Error)
	}
	return nil
}

func (c *forkServerClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn.Close()
}

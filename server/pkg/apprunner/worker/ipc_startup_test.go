package worker

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type acceptOnCloseListener struct {
	conn       net.Conn
	closed     chan struct{}
	acceptDone chan struct{}
	closeOnce  sync.Once
}

func (l *acceptOnCloseListener) Accept() (net.Conn, error) {
	<-l.closed
	close(l.acceptDone)
	return l.conn, nil
}

func (l *acceptOnCloseListener) Close() error {
	l.closeOnce.Do(func() {
		close(l.closed)
	})
	return nil
}

func (l *acceptOnCloseListener) Addr() net.Addr {
	return testNetAddr("accept-on-close")
}

type closeTrackingConn struct {
	net.Conn
	closed    chan struct{}
	closeOnce sync.Once
}

func (c *closeTrackingConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.closed)
	})
	return c.Conn.Close()
}

type testNetAddr string

func (a testNetAddr) Network() string { return string(a) }
func (a testNetAddr) String() string  { return string(a) }

func TestFinishWorkerStartupClosesConcurrentAcceptedConnectionOnCancellation(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	trackedConn := &closeTrackingConn{
		Conn:   serverConn,
		closed: make(chan struct{}),
	}
	listener := &acceptOnCloseListener{
		conn:       trackedConn,
		closed:     make(chan struct{}),
		acceptDone: make(chan struct{}),
	}
	pool := &Pool{cfg: Config{StartupTimeout: time.Second}}
	worker := &pythonProcess{logger: slog.Default()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := pool.finishProcessStartup(ctx, listener, worker)

	require.ErrorIs(t, err, context.Canceled)
	requireClosed(t, listener.closed)
	requireClosed(t, listener.acceptDone)
	requireClosed(t, trackedConn.closed)
}

func requireClosed(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	default:
		require.Fail(t, "channel is not closed")
	}
}

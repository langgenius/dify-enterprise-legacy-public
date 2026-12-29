package worker

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type forkServerConfig struct {
	Logger          *slog.Logger
	PythonBin       string
	ScriptPath      string
	PluginDaemon    string
	DifyFileAPI     string
	WorkerExtraEnvs []string
	SSRFProxy       appdeploy.SSRFProxy
	StartupTimeout  time.Duration
}

func newForkServerConfig(cfg Config) forkServerConfig {
	return forkServerConfig{
		Logger:          cfg.Logger,
		PythonBin:       cfg.PythonBin,
		ScriptPath:      cfg.ScriptPath,
		PluginDaemon:    cfg.PluginDaemon,
		DifyFileAPI:     cfg.DifyFileAPI,
		WorkerExtraEnvs: cfg.WorkerExtraEnvs,
		SSRFProxy:       cfg.SSRFProxy,
		StartupTimeout:  cfg.StartupTimeout,
	}
}

type forkServer struct {
	cfg    forkServerConfig
	wg     *sync.WaitGroup
	mu     sync.RWMutex
	client *forkServerClient
	cmd    *exec.Cmd
	dir    string
}

func newForkServer(cfg forkServerConfig, wg *sync.WaitGroup) *forkServer {
	return &forkServer{cfg: cfg, wg: wg}
}

func (f *forkServer) currentClient() *forkServerClient {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.client
}

func (f *forkServer) start(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "apprunner-forkserver-")
	if err != nil {
		return fmt.Errorf("create fork-server dir: %w", err)
	}
	client, cmd, err := f.spawn(ctx, dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	f.mu.Lock()
	f.client = client
	f.cmd = cmd
	f.dir = dir
	f.mu.Unlock()
	return nil
}

func (f *forkServer) startSupervisor(ctx context.Context) {
	f.mu.RLock()
	dir := f.dir
	f.mu.RUnlock()
	f.wg.Add(1)
	go f.supervise(ctx, dir)
}

func (f *forkServer) spawn(ctx context.Context, dir string) (*forkServerClient, *exec.Cmd, error) {
	logger := f.cfg.Logger
	ctrl := filepath.Join(dir, "control.sock")
	_ = os.Remove(ctrl)

	cmd := exec.CommandContext(ctx, f.cfg.PythonBin, f.cfg.ScriptPath, "--fork-server", "--control-socket", ctrl)
	cmd.Env = workerEnv(f.cfg)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("fork-server stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("fork-server stderr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start fork-server: %w", err)
	}

	ready := make(chan struct{}, 1)
	go scanForkServerStdout(logger, stdout, ready)
	go logPipe(logger, stderr, "fork-server-stderr", -1)

	startupTimer := time.NewTimer(f.cfg.StartupTimeout)
	defer startupTimer.Stop()
	select {
	case <-ready:
	case <-startupTimer.C:
		killUnregisteredForkServer(cmd)
		return nil, nil, fmt.Errorf("fork-server not ready within %s", f.cfg.StartupTimeout)
	case <-ctx.Done():
		killUnregisteredForkServer(cmd)
		return nil, nil, ctx.Err()
	}

	client, err := newForkServerClientWithRetry(ctx, ctrl, f.cfg.StartupTimeout)
	if err != nil {
		killUnregisteredForkServer(cmd)
		return nil, nil, fmt.Errorf("connect fork-server: %w", err)
	}
	return client, cmd, nil
}

// workerEnv is the environment every forked worker inherits, so everything the
// python side reads out of its own environment is decided here.
func workerEnv(cfg forkServerConfig) []string {
	env := append(os.Environ(),
		"APPRUNNER_PLUGIN_DAEMON_BASE_URL="+cfg.PluginDaemon,
		"APPRUNNER_DIFY_FILE_API_BASE_URL="+cfg.DifyFileAPI,
		"SSRF_PROXY_ALL_URL="+cfg.SSRFProxy.AllURL,
		"SSRF_PROXY_HTTP_URL="+cfg.SSRFProxy.HTTPURL,
		"SSRF_PROXY_HTTPS_URL="+cfg.SSRFProxy.HTTPSURL,
	)
	return append(env, cfg.WorkerExtraEnvs...)
}

// The forked worker children inherit this same stdout pipe, so every line that is
// not FORK_SERVER_READY is worker-printed output and must be sanitized like
// logPipe's stderr path before it reaches slog.
func scanForkServerStdout(logger *slog.Logger, stdout io.Reader, ready chan<- struct{}) {
	err := readProcessLogLines(stdout, func(line string, truncated bool) {
		if truncated {
			logger.Warn("process log line exceeded limit", "stream", "fork-server stdout", "limit_bytes", processLogLineLimit)
		}
		if strings.Contains(line, "FORK_SERVER_READY") {
			select {
			case ready <- struct{}{}:
			default:
			}
			return
		}
		logger.Info("apprunner fork-server", "line", sanitizeWorkerLogMessage(line))
	})
	if err != nil {
		logger.Warn("read apprunner fork-server stdout", "error", err)
	}
}

func (f *forkServer) supervise(ctx context.Context, dir string) {
	defer f.wg.Done()
	logger := f.cfg.Logger
	for {
		f.mu.RLock()
		cmd := f.cmd
		f.mu.RUnlock()
		if cmd == nil {
			return
		}
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return
		}
		logger.Warn("apprunner fork-server exited unexpectedly; restarting")

		var client *forkServerClient
		var newCmd *exec.Cmd
		for {
			if ctx.Err() != nil {
				return
			}
			c, nc, err := f.spawn(ctx, dir)
			if err == nil {
				client, newCmd = c, nc
				break
			}
			logger.Error("apprunner fork-server restart failed; retrying", "error", err)
			timer := time.NewTimer(workerRestartInitialDelay)
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return
			}
		}
		f.mu.Lock()
		if ctx.Err() != nil {
			f.mu.Unlock()
			_ = client.Close()
			killUnregisteredForkServer(newCmd)
			return
		}
		old := f.client
		f.client = client
		f.cmd = newCmd
		f.mu.Unlock()
		if old != nil {
			_ = old.Close()
		}
		logger.Info("apprunner fork-server restarted")
	}
}

func killUnregisteredForkServer(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
}

// rollbackStart owns Wait because the supervisor has not started before the
// worker pool commits. Once committed, stop leaves Wait to supervise instead.
func (f *forkServer) rollbackStart() {
	f.mu.Lock()
	cmd := f.cmd
	client := f.client
	dir := f.dir
	f.cmd = nil
	f.client = nil
	f.dir = ""
	f.mu.Unlock()

	if client != nil {
		_ = client.Close()
	}
	killUnregisteredForkServer(cmd)
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (f *forkServer) stop() {
	f.mu.Lock()
	cmd := f.cmd
	client := f.client
	dir := f.dir
	f.cmd = nil
	f.client = nil
	f.dir = ""
	f.mu.Unlock()

	if client != nil {
		_ = client.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (p *Pool) forkWorker(ctx context.Context, client *forkServerClient, workerID int) (*workerProcess, error) {
	socket, err := newWorkerSocket(workerID)
	if err != nil {
		return nil, err
	}
	defer socket.listener.Close()

	spawnCtx, cancel := context.WithTimeout(ctx, p.cfg.StartupTimeout)
	defer cancel()
	pid, handle, err := client.Spawn(spawnCtx, socket.path, workerID)
	if err != nil {
		_ = os.RemoveAll(socket.dir)
		return nil, fmt.Errorf("fork-server spawn worker %d: %w", workerID, err)
	}

	python := p.newPythonProcess(workerID, socket.dir, p.cfg.Logger)
	python.pid = pid
	python.terminate = func() error {
		// context.Background, not ctx: Stop may run during shutdown when ctx is already
		// cancelled, but the worker still has to be terminated.
		tctx, cancel := context.WithTimeout(context.Background(), workerStopTimeout)
		defer cancel()
		return client.Terminate(tctx, workerID, handle)
	}
	process := newWorkerProcess(handle, python)
	python.onReaderExit = process.reportExit

	if err := p.finishProcessStartup(ctx, socket.listener, python); err != nil {
		return nil, err
	}
	return process, nil
}

// forkedWorkerFactory reads the live fork-server client on each spawn, so a
// fork-server restart (which replaces the client) reaches new workers.
type forkedWorkerFactory struct {
	pool *Pool
}

func (f forkedWorkerFactory) New(ctx context.Context, workerID int) (*workerProcess, error) {
	client := f.pool.forkServer.currentClient()
	if client == nil {
		return nil, fmt.Errorf("fork-server not running")
	}
	return f.pool.forkWorker(ctx, client, workerID)
}

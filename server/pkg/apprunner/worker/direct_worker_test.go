package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"time"
)

type testPythonProcessFactory struct {
	pool *Pool
}

func (f testPythonProcessFactory) New(ctx context.Context, workerID int) (*workerProcess, error) {
	return f.pool.startTestPythonProcess(ctx, workerID)
}

func newPoolWithTestPythonProcessFactory(cfg Config) *Pool {
	p := newPool(cfg, newWorkerMetrics())
	p.factory = testPythonProcessFactory{pool: p}
	return p
}

func (p *Pool) startTestPythonProcess(ctx context.Context, workerID int) (*workerProcess, error) {
	logger := p.cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	socket, err := newWorkerSocket(workerID)
	if err != nil {
		return nil, err
	}
	defer socket.listener.Close()

	cmd := exec.CommandContext(ctx, p.cfg.PythonBin, p.cfg.ScriptPath, "--socket", socket.path, "--worker-id", strconv.Itoa(workerID))
	cmd.Env = append(os.Environ(),
		"APPRUNNER_WORKER_SOCKET="+socket.path,
		"APPRUNNER_WORKER_ID="+strconv.Itoa(workerID),
		"APPRUNNER_PLUGIN_DAEMON_BASE_URL="+p.cfg.PluginDaemon,
	)
	cmd.Env = append(cmd.Env, p.cfg.WorkerExtraEnvs...)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(socket.dir)
		return nil, fmt.Errorf("open test worker stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = os.RemoveAll(socket.dir)
		return nil, fmt.Errorf("open test worker stderr: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(socket.dir)
		return nil, fmt.Errorf("start test worker: %w", err)
	}

	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	go logPipe(logger, stdout, "stdout", workerID)
	go logPipe(logger, stderr, "stderr", workerID)

	python := p.newPythonProcess(workerID, socket.dir, logger)
	python.pid = cmd.Process.Pid
	process := newWorkerProcess(NewTransportID("proc"), python)
	python.onReaderExit = process.reportExit
	python.terminate = func() error {
		killErr := cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(workerStopTimeout):
			return errors.New("wait for test worker after kill")
		}
		if killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			return fmt.Errorf("kill test worker: %w", killErr)
		}
		return nil
	}

	if err := p.finishProcessStartup(ctx, socket.listener, python); err != nil {
		return nil, err
	}
	return process, nil
}

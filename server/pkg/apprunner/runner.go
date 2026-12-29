package apprunner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const (
	defaultGraphonRunnerScriptPath   = "/app/hack/runtime/app-runner/graphon_runner_server.py"
	graphonRunnerScriptPathEnv       = "APPRUNNER_GRAPHON_RUNNER_SCRIPT"
	graphonPythonBinEnv              = "APPRUNNER_GRAPHON_PYTHON_BIN"
	graphonSourceDirEnv              = "APPRUNNER_GRAPHON_DIR"
	slimModeEnv                      = "APPRUNNER_SLIM_MODE"
	slimBinaryEnv                    = "APPRUNNER_SLIM_BINARY"
	slimPluginDirEnv                 = "APPRUNNER_SLIM_PLUGIN_FOLDER"
	appRunnerControlJoinTokenEnv     = "APP_RUNNER_CONTROL_JOIN_TOKEN"
	appRunnerControlJoinTokenFileEnv = "APP_RUNNER_CONTROL_JOIN_TOKEN_FILE"
	tracerScope                      = "github.com/langgenius/dify-enterprise/pkg/app-runner"
)

type controlPlaneClient interface {
	Reconcile(context.Context, enterpriseclient.AppliedRunnerState, enterpriseclient.RunnerReceiptBatch) (enterpriseclient.ReconcileResponse, error)
	FetchRevisionBundle(context.Context, enterpriseclient.AssignedRevisionRef) (enterpriseclient.RevisionBundle, error)
	ResolveRevisionSecrets(context.Context, enterpriseclient.AssignedRevisionRef) (enterpriseclient.RunSecrets, error)
	BeginRun(context.Context, enterpriseclient.BeginRunRequest) (*enterpriseclient.RunAdmission, error)
	CommitChatTurn(context.Context, enterpriseclient.CommitChatTurnRequest) error
}

type Runner struct {
	config   *conf.Server
	logger   *slog.Logger
	metrics  *telemetry.Metrics
	registry *deploymentRegistry
	workers  *worker.Pool

	controlPlane    controlPlaneClient
	dslStore        *dslStore
	runSecrets      *runSecretsStore
	chatCommitSleep func(time.Duration)

	startedAt time.Time

	controlPlaneHealth controlPlaneHealth

	// mu guards the runner state below it.
	mu       sync.RWMutex
	runnerID string
	// initialDesiredStateApplied reports that the controller installed its first
	// full desired state, not that every deployment in it loaded: a failed load
	// is reported per deployment and must not hold the whole runner unready.
	initialDesiredStateApplied bool
	backgroundCtx              context.Context
	backgroundCancel           context.CancelFunc

	// Self-synchronizing; no runner lock applies.
	backgroundWG sync.WaitGroup
	controller   *reconcileController
	// runtimePolicy is published by the controller goroutine and read by every
	// run, so admission never waits on a control-plane RPC.
	runtimePolicy atomic.Pointer[appdeploy.RuntimePolicy]
}

func NewRunner(cfg *conf.Server, logger *slog.Logger, controlPlane *enterpriseclient.AppDeployClient) (*Runner, error) {
	if controlPlane == nil {
		return nil, errors.New("control plane client is required")
	}
	return newRunner(cfg, logger, controlPlane)
}

func NewDebugRunner(cfg *conf.Server, logger *slog.Logger) (*DebugRunner, error) {
	plane := newLocalControlPlane()
	runner, err := newRunner(cfg, logger, plane)
	if err != nil {
		return nil, err
	}
	return &DebugRunner{Runner: runner, plane: plane}, nil
}

func newRunner(cfg *conf.Server, logger *slog.Logger, controlPlane controlPlaneClient) (*Runner, error) {
	registry := newDeploymentRegistry()
	graphon := cfg.GetAdvanced().GetGraphon()
	scriptPath := graphonRunnerScriptPath(graphon.GetScriptPath())
	ssrfProxy := ssrfProxyFromConfig(cfg)
	if !ssrfProxy.Configured() {
		logger.Warn("no ssrf proxy is configured, so every outbound http call an app makes will be refused")
	}
	workers := worker.NewPool(worker.Config{
		WorkerPoolSize:        graphon.GetWorkerPoolSize(),
		QueueSize:             cfg.GetRuntime().GetInflightRequestLimit(),
		Logger:                logger,
		PluginDaemon:          pluginDaemonBaseURL(cfg),
		DifyFileAPI:           strings.TrimSpace(cfg.GetDifyFileApi().GetBaseUrl()),
		PythonBin:             graphonPythonBin(graphon.GetPythonBin()),
		ScriptPath:            scriptPath,
		AllowedScriptRoots:    graphonRunnerScriptAllowedRoots(scriptPath),
		StartupTimeout:        time.Duration(graphon.GetStartupTimeoutMs()) * time.Millisecond,
		CancelGrace:           time.Duration(graphon.GetCancelGraceMs()) * time.Millisecond,
		WorkerExtraEnvs:       graphonWorkerEnvs(graphon),
		SSRFProxy:             ssrfProxy,
		RuntimeSignalsEnabled: cfg.GetObservability().GetRuntimeSignalsEnabled(),
	})
	metrics, err := telemetry.NewMetrics(registry, workers, telemetry.MetricsOptions{
		RuntimeSignalsEnabled:      cfg.GetObservability().GetRuntimeSignalsEnabled(),
		TelemetryLogsStdoutEnabled: cfg.GetObservability().GetTelemetryLogsStdoutEnabled(),
	})
	if err != nil {
		return nil, fmt.Errorf("create metrics: %w", err)
	}
	workers.SetTelemetrySink(metrics)

	runner := &Runner{
		config:       cfg,
		logger:       logger,
		metrics:      metrics,
		registry:     registry,
		workers:      workers,
		controlPlane: controlPlane,
		dslStore:     newDSLStore(dslStoreDir(cfg)),
		runSecrets: newRunSecretsStore(
			controlPlane,
			logger,
			runSecretsRefreshInterval(cfg.GetRuntime().GetRunSecretsRefreshIntervalSec()),
		),
		chatCommitSleep: time.Sleep,
		startedAt:       time.Now().UTC(),
	}
	runner.controller = newReconcileController(runner)
	return runner, nil
}

func graphonWorkerEnvs(graphon *conf.Server_Advanced_Graphon) []string {
	envs := []string{slimModeEnv + "=" + strings.TrimSpace(graphon.GetSlimMode())}
	values := []struct {
		name  string
		value string
	}{
		{name: graphonSourceDirEnv, value: graphon.GetSourceDir()},
		{name: slimBinaryEnv, value: graphon.GetSlimBinary()},
		{name: slimPluginDirEnv, value: graphon.GetSlimPluginDir()},
	}
	for _, value := range values {
		if path := strings.TrimSpace(value.value); path != "" {
			envs = append(envs, value.name+"="+path)
		}
	}
	return envs
}

func ssrfProxyFromConfig(cfg *conf.Server) appdeploy.SSRFProxy {
	proxy := cfg.GetSsrfProxy()
	return appdeploy.SSRFProxy{
		AllURL:   strings.TrimSpace(proxy.GetAllUrl()),
		HTTPURL:  strings.TrimSpace(proxy.GetHttpUrl()),
		HTTPSURL: strings.TrimSpace(proxy.GetHttpsUrl()),
	}
}

func pluginDaemonBaseURL(cfg *conf.Server) string {
	if strings.TrimSpace(cfg.GetAdvanced().GetGraphon().GetSlimMode()) != slimModeRemote {
		return ""
	}
	return strings.TrimSpace(cfg.GetPluginDaemon().GetBaseUrl())
}

// The `dsl_cache` config key is frozen: the control plane renders it and the
// runner consumes it from separate images.
func dslStoreDir(cfg *conf.Server) string {
	return cfg.GetDslCache().GetDir()
}

func graphonPythonBin(configuredBin string) string {
	if bin := strings.TrimSpace(os.Getenv(graphonPythonBinEnv)); bin != "" {
		return bin
	}
	return strings.TrimSpace(configuredBin)
}

func graphonRunnerScriptPath(configuredPath string) string {
	if path := strings.TrimSpace(os.Getenv(graphonRunnerScriptPathEnv)); path != "" {
		return path
	}
	if path := strings.TrimSpace(configuredPath); path != "" {
		return path
	}
	return defaultGraphonRunnerScriptPath
}

func graphonRunnerScriptAllowedRoots(scriptPath string) []string {
	path := strings.TrimSpace(scriptPath)
	if path == "" {
		path = defaultGraphonRunnerScriptPath
	}
	return []string{filepath.Dir(filepath.Clean(path))}
}

func (r *Runner) Metrics() *telemetry.Metrics {
	return r.metrics
}

func (r *Runner) includeContent() bool {
	return r.config.GetObservability().GetIncludeContent()
}

func (r *Runner) RuntimeSignalsEnabled() bool {
	return r.config.GetObservability().GetRuntimeSignalsEnabled()
}

func (r *Runner) Start(ctx context.Context, runnerID string) error {
	runnerID = strings.TrimSpace(runnerID)
	if runnerID == "" {
		return fmt.Errorf("runner id is required")
	}
	if err := r.initFilesystem(); err != nil {
		return err
	}
	backgroundCtx, backgroundCancel := context.WithCancel(ctx)
	r.mu.Lock()
	r.runnerID = runnerID
	r.backgroundCtx = backgroundCtx
	r.backgroundCancel = backgroundCancel
	r.mu.Unlock()

	if err := r.workers.Start(backgroundCtx); err != nil {
		backgroundCancel()
		return err
	}

	// A transient control-plane failure at startup must not crash the process:
	// returning an error fails kratos AfterStart, which calls os.Exit(1) and puts the
	// pod in a crashloop. Readiness keeps it out of the load balancer meanwhile.
	if err := r.controller.reconcile(ctx); err != nil {
		if !isTransientControlPlaneError(err) && !isRuntimeReconcileError(err) {
			backgroundCancel()
			r.workers.Stop()
			return err
		}
		r.logger.Warn("apprunner startup assignment reconcile failed; continuing and scheduling retry", "error", err)
	}

	r.backgroundWG.Go(func() { r.controller.run(backgroundCtx) })
	return nil
}

func (r *Runner) Stop(ctx context.Context) error {
	r.mu.Lock()
	cancel := r.backgroundCancel
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	backgroundDone := make(chan struct{})
	go func() {
		r.runSecrets.stop()
		r.backgroundWG.Wait()
		close(backgroundDone)
	}()
	var backgroundErr error
	select {
	case <-ctx.Done():
		backgroundErr = ctx.Err()
	case <-backgroundDone:
	}

	r.mu.Lock()
	r.backgroundCancel = nil
	r.backgroundCtx = nil
	r.mu.Unlock()
	stopErr := r.workers.StopContext(ctx)
	return errors.Join(backgroundErr, stopErr)
}

func (r *Runner) RunnerID() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.runnerID
}

func (r *Runner) initFilesystem() error {
	dir := filepath.Clean(dslStoreDir(r.config))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create dir %s: %w", dir, err)
	}
	return nil
}

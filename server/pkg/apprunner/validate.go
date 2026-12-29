package apprunner

import (
	"fmt"
	"net"
	"strings"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/observability"
)

const (
	slimModeLocal  = "local"
	slimModeRemote = "remote"
)

func ValidateConfig(bc *conf.Bootstrap) error {
	if bc == nil || bc.Server == nil {
		return fmt.Errorf("server config is required")
	}

	c := bc.Server
	if strings.TrimSpace(c.RuntimeListenAddr) == "" {
		return fmt.Errorf("server.runtime_listen_addr is required")
	}
	if err := validateCommon(c); err != nil {
		return err
	}
	if c.ControlPlane == nil {
		return fmt.Errorf("server.control_plane is required")
	}
	if strings.TrimSpace(c.ControlPlane.InnerSecret) == "" {
		return fmt.Errorf("server.control_plane.inner_secret is required")
	}
	if strings.TrimSpace(c.ControlPlane.GrpcEndpoint) == "" {
		return fmt.Errorf("server.control_plane.grpc_endpoint is required")
	}
	if c.Runtime.MaxParallelLoads <= 0 {
		return fmt.Errorf("server.runtime.max_parallel_loads must be > 0")
	}
	if interval := c.Runtime.RunSecretsRefreshIntervalSec; interval != 0 && (interval < 15 || interval > 300) {
		return fmt.Errorf("server.runtime.run_secrets_refresh_interval_sec must be 0 or between 15 and 300")
	}
	if time.Duration(c.Advanced.Graphon.CancelGraceMs)*time.Millisecond != appdeploy.RuntimeCancelGrace {
		return fmt.Errorf("server.advanced.graphon.cancel_grace_ms must match the AppDeploy runtime timing contract")
	}
	if c.Advanced.Polling == nil {
		return fmt.Errorf("server.advanced.polling is required")
	}
	if err := appdeploy.ValidateAssignmentReconcileInterval(time.Duration(c.Advanced.Polling.ReconcileIntervalSec) * time.Second); err != nil {
		return fmt.Errorf("server.advanced.polling.reconcile_interval_sec: %w", err)
	}
	return nil
}

func ValidateDebugConfig(bc *conf.Bootstrap) error {
	if bc == nil || bc.Server == nil {
		return fmt.Errorf("server config is required")
	}
	c := bc.Server
	if err := validateDebugListenAddr(c.DebugListenAddr); err != nil {
		return err
	}
	return validateCommon(c)
}

func validateCommon(c *conf.Server) error {
	if c.Runtime == nil {
		return fmt.Errorf("server.runtime is required")
	}
	if c.Runtime.InflightRequestLimit <= 0 {
		return fmt.Errorf("server.runtime.inflight_request_limit must be > 0")
	}
	if c.DslCache == nil {
		return fmt.Errorf("server.dsl_cache is required")
	}
	if strings.TrimSpace(c.DslCache.Dir) == "" {
		return fmt.Errorf("server.dsl_cache.dir is required")
	}
	if c.Advanced == nil || c.Advanced.Graphon == nil {
		return fmt.Errorf("server.advanced.graphon is required")
	}
	graphon := c.Advanced.Graphon
	if strings.TrimSpace(graphon.PythonBin) == "" {
		return fmt.Errorf("server.advanced.graphon.python_bin is required")
	}
	if strings.TrimSpace(graphon.ScriptPath) == "" {
		return fmt.Errorf("server.advanced.graphon.script_path is required")
	}
	if graphon.StartupTimeoutMs <= 0 {
		return fmt.Errorf("server.advanced.graphon.startup_timeout_ms must be > 0")
	}
	if graphon.CancelGraceMs <= 0 {
		return fmt.Errorf("server.advanced.graphon.cancel_grace_ms must be > 0")
	}
	if graphon.WorkerPoolSize <= 0 {
		return fmt.Errorf("server.advanced.graphon.worker_pool_size must be > 0")
	}
	if err := validateSlim(c); err != nil {
		return err
	}
	return validateObservability(c.Observability)
}

func validateSlim(c *conf.Server) error {
	mode := strings.TrimSpace(c.GetAdvanced().GetGraphon().GetSlimMode())
	switch mode {
	case slimModeLocal:
		if strings.TrimSpace(c.GetAdvanced().GetGraphon().GetSlimBinary()) == "" {
			return fmt.Errorf("server.advanced.graphon.slim_binary is required when slim_mode is %q", slimModeLocal)
		}
		if strings.TrimSpace(c.GetAdvanced().GetGraphon().GetSlimPluginDir()) == "" {
			return fmt.Errorf("server.advanced.graphon.slim_plugin_dir is required when slim_mode is %q", slimModeLocal)
		}
		return nil
	case slimModeRemote:
		if strings.TrimSpace(c.GetPluginDaemon().GetBaseUrl()) == "" {
			return fmt.Errorf("server.plugin_daemon.base_url is required when server.advanced.graphon.slim_mode is %q", slimModeRemote)
		}
		return nil
	default:
		return fmt.Errorf(
			"server.advanced.graphon.slim_mode must be one of {%q, %q}; got %q",
			slimModeLocal, slimModeRemote, mode,
		)
	}
}

func validateDebugListenAddr(addr string) error {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("server.debug_listen_addr must be a loopback host:port: %w", err)
	}
	if !strings.EqualFold(host, "localhost") {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("server.debug_listen_addr must use a loopback host")
		}
	}
	return nil
}

func validateObservability(o *conf.Server_Observability) error {
	if o == nil || !o.GetEnabled() {
		return nil
	}

	cfg := observability.Config{
		Endpoint:           o.GetOtlpEndpoint(),
		Protocol:           o.GetOtlpProtocol(),
		Headers:            o.GetOtlpHeaders(),
		AuthHeader:         o.GetOtlpAuthHeader(),
		TracesSamplerRatio: o.GetTracesSamplerRatio(),
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("server.observability: %w", err)
	}
	return nil
}

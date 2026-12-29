package resourcegroup

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_resource_group", parseCaddyfile)
}

// EnterpriseConfig is the gateway-facing configuration used to build the
// shared enterprise inner API client.
type EnterpriseConfig struct {
	Endpoint           string         `json:"endpoint,omitempty"`
	APIKey             string         `json:"api_key,omitempty"`
	Timeout            caddy.Duration `json:"timeout,omitempty"`
	RetryCount         int            `json:"retry_count,omitempty"`
	RetryInterval      caddy.Duration `json:"retry_interval,omitempty"`
	MaxIdleConns       int            `json:"max_idle_conns,omitempty"`
	Keepalive          caddy.Duration `json:"keepalive,omitempty"`
	InsecureSkipVerify bool           `json:"insecure_skip_verify,omitempty"`
}

func (c EnterpriseConfig) clientConfig() enterpriseclient.Config {
	return enterpriseclient.Config{
		Endpoint:           c.Endpoint,
		APIKey:             c.APIKey,
		Timeout:            time.Duration(c.Timeout),
		RetryCount:         c.RetryCount,
		RetryInterval:      time.Duration(c.RetryInterval),
		MaxIdleConns:       c.MaxIdleConns,
		Keepalive:          time.Duration(c.Keepalive),
		InsecureSkipVerify: c.InsecureSkipVerify,
	}
}

// Middleware resolves the app identity and resource groups for Dify app-facing
// requests.
type Middleware struct {
	Enterprise EnterpriseConfig `json:"enterprise"`

	client   releaseResolver
	resolver requestResolver
	logger   *slog.Logger
}

type requestResolver interface {
	Resolve(ctx context.Context, identity enforcement.ExtractedIdentity) (*RequestResolution, error)
}

type releaseResolver interface {
	requestResolver
	ReleaseAdmission(ctx context.Context, admission *enforcement.RequestAdmission) error
	Close()
}

func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_resource_group",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) Provision(ctx caddy.Context) error {
	if m.logger == nil {
		m.logger = slog.Default()
	}
	if m.resolver != nil {
		return nil
	}
	if m.Enterprise.Endpoint == "" {
		return fmt.Errorf("enterprise.endpoint is required")
	}

	client, err := enterpriseclient.New(m.Enterprise.clientConfig())
	if err != nil {
		return fmt.Errorf("create enterprise client: %w", err)
	}

	m.client = client
	m.resolver = client
	return nil
}

func (m *Middleware) Cleanup() error {
	if m.client != nil {
		m.client.Close()
	}
	return nil
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	identity, ok := ExtractIdentity(r)
	if !ok || m.resolver == nil {
		return next.ServeHTTP(w, r)
	}

	resolved, err := m.resolver.Resolve(r.Context(), identity)
	if err != nil {
		m.logger.Warn("failed to resolve request resource-group state", "path", r.URL.Path, "error", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return nil
	}
	if resolved == nil || resolved.AppID == "" {
		return next.ServeHTTP(w, r)
	}

	if resolved.Blocked {
		setBlockedHeaders(w, resolved.BlockGroupID, resolved.BlockReason)
		w.WriteHeader(http.StatusTooManyRequests)
		return nil
	}
	defer m.releaseAdmission(resolved)
	return next.ServeHTTP(w, r)
}

func (m *Middleware) releaseAdmission(resolved *RequestResolution) {
	if m.client == nil || resolved == nil || resolved.Admission == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.client.ReleaseAdmission(ctx, resolved.Admission); err != nil {
		m.logger.Warn("failed to release enterprise admission", "app_id", resolved.AppID, "error", err)
	}
}

func setBlockedHeaders(w http.ResponseWriter, groupID string, reason string) {
	if groupID != "" {
		w.Header().Set("X-RateLimit-Group", groupID)
	}
	if reason != "" {
		w.Header().Set("X-RateLimit-Reason", reason+"_exceeded")
	}
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		for d.NextBlock(0) {
			switch d.Val() {
			case "enterprise_endpoint":
				value, err := singleArg(d)
				if err != nil {
					return err
				}
				m.Enterprise.Endpoint = value
			case "enterprise_api_key":
				value, err := singleArg(d)
				if err != nil {
					return err
				}
				m.Enterprise.APIKey = value
			case "enterprise_timeout":
				duration, err := parseDurationArg(d, "enterprise_timeout")
				if err != nil {
					return err
				}
				m.Enterprise.Timeout = caddy.Duration(duration)
			case "enterprise_retry_count":
				value, err := singleArg(d)
				if err != nil {
					return err
				}
				count, err := strconv.Atoi(value)
				if err != nil {
					return d.Errf("invalid enterprise_retry_count: %v", err)
				}
				m.Enterprise.RetryCount = count
			case "enterprise_retry_interval":
				duration, err := parseDurationArg(d, "enterprise_retry_interval")
				if err != nil {
					return err
				}
				m.Enterprise.RetryInterval = caddy.Duration(duration)
			case "enterprise_max_idle_conns":
				value, err := singleArg(d)
				if err != nil {
					return err
				}
				count, err := strconv.Atoi(value)
				if err != nil {
					return d.Errf("invalid enterprise_max_idle_conns: %v", err)
				}
				m.Enterprise.MaxIdleConns = count
			case "enterprise_keepalive":
				duration, err := parseDurationArg(d, "enterprise_keepalive")
				if err != nil {
					return err
				}
				m.Enterprise.Keepalive = caddy.Duration(duration)
			case "enterprise_insecure_skip_verify":
				if d.NextArg() {
					return d.ArgErr()
				}
				m.Enterprise.InsecureSkipVerify = true
			default:
				return d.Errf("unrecognized subdirective %q", d.Val())
			}
		}
	}
	return nil
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	m := new(Middleware)
	err := m.UnmarshalCaddyfile(h.Dispenser)
	return m, err
}

func singleArg(d *caddyfile.Dispenser) (string, error) {
	if !d.NextArg() {
		return "", d.ArgErr()
	}
	value := d.Val()
	if d.NextArg() {
		return "", d.ArgErr()
	}
	return value, nil
}

func parseDurationArg(d *caddyfile.Dispenser, name string) (time.Duration, error) {
	value, err := singleArg(d)
	if err != nil {
		return 0, err
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, d.Errf("invalid %s: %v", name, err)
	}
	return duration, nil
}

var (
	_ caddy.Provisioner           = (*Middleware)(nil)
	_ caddy.CleanerUpper          = (*Middleware)(nil)
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)

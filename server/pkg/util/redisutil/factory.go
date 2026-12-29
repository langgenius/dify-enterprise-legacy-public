package redisutil

import (
	"crypto/tls"
	"fmt"
	"os"
	"strings"

	commonconf "github.com/langgenius/dify-enterprise/pkg/apis/common"
	goredis "github.com/redis/go-redis/v9"
)

// Redis deployment mode identifiers used in Data.Redis.mode. Keep these in
// sync with the Helm chart / Compose env docs — users type one of these
// strings into REDIS_MODE.
const (
	RedisModeStandalone = "standalone"
	RedisModeSentinel   = "sentinel"
)

// RedisConf is the minimum surface NewClientFromConf needs from a generated
// Redis message. It is satisfied by commonconf.Redis, which every service
// embeds via Data.Redis.
type RedisConf interface {
	GetMode() string
	GetStandalone() *commonconf.RedisStandalone
	GetSentinel() *commonconf.RedisSentinel
	GetCommon() *commonconf.RedisCommon
}

// NewClientFromConf builds a UniversalClient for the Redis deployment mode
// declared on r. mode is a case-insensitive string and must be one of
// "standalone" or "sentinel" — an empty or unknown mode is a hard error,
// so operators can't silently end up with the wrong topology.
func NewClientFromConf(r RedisConf, ping bool) (goredis.UniversalClient, error) {
	switch normalizeMode(r.GetMode()) {
	case RedisModeSentinel:
		return newSentinelFromConf(r.GetSentinel(), r.GetCommon(), ping)
	case RedisModeStandalone:
		return newStandaloneFromConf(r.GetStandalone(), r.GetCommon(), ping)
	case "":
		return nil, fmt.Errorf("redis mode is required (set REDIS_MODE to one of %q or %q)",
			RedisModeStandalone, RedisModeSentinel)
	default:
		return nil, fmt.Errorf("unknown redis mode %q (want %q or %q)",
			r.GetMode(), RedisModeStandalone, RedisModeSentinel)
	}
}

func normalizeMode(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func newSentinelFromConf(
	sentinel *commonconf.RedisSentinel,
	common *commonconf.RedisCommon,
	ping bool,
) (goredis.UniversalClient, error) {
	addrs := splitAndTrimCSV(sentinel.GetAddrs())
	if len(addrs) == 0 {
		return nil, fmt.Errorf("redis mode=sentinel requires sentinel.addrs to be non-empty")
	}
	if sentinel.GetServiceName() == "" {
		return nil, fmt.Errorf("redis mode=sentinel requires sentinel.service_name")
	}

	// DialTimeout is governed by common.dial_timeout (default 10s).
	dialTimeout := durationOr(common.GetDialTimeout().AsDuration(), defaultDialTimeout)

	opts := &goredis.FailoverOptions{
		MasterName:       sentinel.GetServiceName(),
		SentinelAddrs:    addrs,
		SentinelUsername: sentinel.GetSentinelUsername(),
		SentinelPassword: sentinel.GetSentinelPassword(),
		DB:               int(common.GetDb()),
		Username:         common.GetUsername(),
		Password:         common.GetPassword(),
		DialTimeout:      dialTimeout,
		ReadTimeout:      durationOr(common.GetReadTimeout().AsDuration(), defaultReadTimeout),
		WriteTimeout:     durationOr(common.GetWriteTimeout().AsDuration(), defaultWriteTimeout),
		MaxRetries:       intOr(int(common.GetMaxRetries()), defaultMaxRetries),
		MinRetryBackoff:  defaultMinRetryBackoff,
		MaxRetryBackoff:  defaultMaxRetryBackoff,
		PipelinePoolSize: pipelinePoolSizeShared,
	}
	if common.GetUseSsl() {
		opts.TLSConfig = newTLSConfig()
	}

	// Azure Entra ID: streaming credentials replace static username/password.
	if common.GetUseAzureManagedIdentity() {
		if err := applyEntraIDToFailoverOptions(opts); err != nil {
			return nil, err
		}
	}

	client := goredis.NewFailoverClient(opts)
	if ping {
		if err := testConnectionWithRetry(client); err != nil {
			return nil, err
		}
	}
	return client, nil
}

func newStandaloneFromConf(
	standalone *commonconf.RedisStandalone,
	common *commonconf.RedisCommon,
	ping bool,
) (goredis.UniversalClient, error) {
	host := standalone.GetAddr()
	if host == "" {
		return nil, fmt.Errorf("redis mode=standalone requires standalone.addr")
	}
	port := standalone.GetPort()
	if port == 0 {
		return nil, fmt.Errorf("redis mode=standalone requires standalone.port")
	}

	// When Azure Entra ID is enabled, build Options directly so we can set
	// the StreamingCredentialsProvider (not available via ConnectionConfig).
	if common.GetUseAzureManagedIdentity() {
		return newStandaloneWithEntraID(host, int(port), common, ping)
	}

	// DialTimeout / MaxRetries are plumbed through ConnectionConfig and
	// NewClient falls back to package defaults when they arrive as zero —
	// proto3 can't tell "unset" from "explicitly zero", and zero here would
	// mean "fail immediately", which is never what an operator wants.
	return NewClient(ConnectionConfig{
		Addr:         host,
		Port:         int(port),
		Username:     common.GetUsername(),
		Password:     common.GetPassword(),
		UseSsl:       common.GetUseSsl(),
		Db:           int(common.GetDb()),
		WriteTimeout: common.GetWriteTimeout().AsDuration(),
		ReadTimeout:  common.GetReadTimeout().AsDuration(),
		DialTimeout:  common.GetDialTimeout().AsDuration(),
		MaxRetries:   int(common.GetMaxRetries()),
	}, ping)
}

// newTLSConfig returns the shared TLS floor used by the sentinel path.
// The standalone NewClient path sets the same MinVersion explicitly; both
// funnel through TLS 1.2+, so sentinel vs standalone pick the same floor.
func newTLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12}
}

// splitAndTrimCSV turns "a, b ,,c" into []string{"a", "b", "c"} and returns
// nil for an empty input. Sentinel addrs is a single comma-separated string
// so kratos YAML can populate it straight from REDIS_SENTINEL_ADDRS.
func splitAndTrimCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// NewClientFromDSNAuto creates a Redis client from a DSN string, automatically
// using Azure Entra ID streaming credentials when REDIS_USE_AZURE_MANAGED_IDENTITY
// is "true". This is the single entry point for DSN-based client creation in the
// gateway, so Caddy modules don't need to duplicate the env-var check.
func NewClientFromDSNAuto(dsn string, ping bool) (goredis.UniversalClient, error) {
	if strings.EqualFold(os.Getenv("REDIS_USE_AZURE_MANAGED_IDENTITY"), "true") {
		return newClientFromDSNWithEntraID(dsn, ping)
	}
	return newClientFromDSN(dsn, ping)
}

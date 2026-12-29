package redisutil

import (
	"cmp"
	"context"
	"crypto/tls"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// ConnectionConfig represents the configuration for a Redis connection.
// DialTimeout and MaxRetries, when zero, fall back to package defaults —
// proto3 can't distinguish zero from unset, so we treat both as "use the
// default" rather than "connect with a 0-second timeout".
type ConnectionConfig struct {
	Addr         string
	Port         int
	Username     string
	Password     string
	UseSsl       bool
	Db           int
	WriteTimeout time.Duration
	ReadTimeout  time.Duration
	DialTimeout  time.Duration
	MaxRetries   int
}

const (
	// defaultDialTimeout is the timeout for establishing new connections.
	defaultDialTimeout = 10 * time.Second
	// defaultReadTimeout / defaultWriteTimeout are the per-command socket I/O
	// timeouts. 1s leaves headroom for normal Go GC pauses, Redis background
	// fork pauses, and modest cross-AZ RTT, while still surfacing a truly
	// stuck server quickly. 200ms (the prior value) false-positived on those
	// routine jitter sources and triggered avoidable retry storms.
	defaultReadTimeout  = 1 * time.Second
	defaultWriteTimeout = 1 * time.Second
	// defaultMaxRetries is the maximum number of retries before giving up.
	defaultMaxRetries = 3
	// defaultMinRetryBackoff is the minimum backoff between retries.
	defaultMinRetryBackoff = 100 * time.Millisecond
	// defaultMaxRetryBackoff is the maximum backoff between retries.
	defaultMaxRetryBackoff = 3 * time.Second
	// pingTimeout is the timeout for ping test during connection initialization.
	pingTimeout = 10 * time.Second
	// maxPingRetries is the maximum number of ping retries during initialization.
	// This is set high to handle DNS resolution delays in Kubernetes during pod startup.
	maxPingRetries = 10
	// initialPingRetryInterval is the initial interval between ping retries.
	// Uses exponential backoff: 1s, 2s, 4s, 8s, 8s, 8s... (capped at maxPingRetryInterval)
	initialPingRetryInterval = 1 * time.Second
	// maxPingRetryInterval is the maximum interval between ping retries.
	maxPingRetryInterval = 8 * time.Second
	// pipelinePoolSizeShared runs pipelines on the main pool instead of a
	// separate pipeline pool.
	pipelinePoolSizeShared = -1

	poolSizeParam         = "pool_size"
	pipelinePoolSizeParam = "pipeline_pool_size"
)

// durationOr returns v when v > 0, otherwise fallback. Used to interpret
// "zero or unset" durations from proto3 (where the two are indistinguishable)
// as "use the default".
func durationOr(v, fallback time.Duration) time.Duration {
	if v <= 0 {
		return fallback
	}
	return v
}

// intOr returns v when v > 0, otherwise fallback. Same rationale as durationOr.
func intOr(v, fallback int) int {
	if v <= 0 {
		return fallback
	}
	return v
}

// NewClient creates a new Redis client with the given configuration.
// If ping is true, it will test the connection before returning.
func NewClient(config ConnectionConfig, ping bool) (goredis.UniversalClient, error) {
	addr := fmt.Sprintf("%s:%d", config.Addr, config.Port)
	rdb := goredis.NewClient(&goredis.Options{
		Addr:     addr,
		DB:       int(config.Db),
		Username: config.Username,
		Password: config.Password,
		TLSConfig: func() *tls.Config {
			if config.UseSsl {
				// MinVersion is also the Go default on this toolchain, but
				// setting it explicitly is documentation and keeps parity
				// with newTLSConfig() used by the sentinel path.
				return &tls.Config{MinVersion: tls.VersionTLS12}
			}
			return nil
		}(),
		WriteTimeout:     durationOr(config.WriteTimeout, defaultWriteTimeout),
		ReadTimeout:      durationOr(config.ReadTimeout, defaultReadTimeout),
		DialTimeout:      durationOr(config.DialTimeout, defaultDialTimeout),
		MaxRetries:       intOr(config.MaxRetries, defaultMaxRetries),
		MinRetryBackoff:  defaultMinRetryBackoff,
		MaxRetryBackoff:  defaultMaxRetryBackoff,
		PipelinePoolSize: pipelinePoolSizeShared,
	})

	if ping {
		err := testConnectionWithRetry(rdb)
		if err != nil {
			return nil, err
		}
	}

	return rdb, nil
}

// applyDSNDefaults sets the package connection settings on options parsed from a
// standalone DSN. Pool sizes given in the DSN are kept.
func applyDSNDefaults(opt *goredis.Options) {
	opt.DialTimeout = defaultDialTimeout
	opt.MaxRetries = defaultMaxRetries
	opt.MinRetryBackoff = defaultMinRetryBackoff
	opt.MaxRetryBackoff = defaultMaxRetryBackoff
	opt.PipelinePoolSize = cmp.Or(opt.PipelinePoolSize, pipelinePoolSizeShared)
}

type poolSizes struct {
	pool     int
	pipeline int
}

// parsePoolSizes reads the pool size parameters of a sentinel or cluster DSN,
// using the names and validation goredis.ParseURL applies to standalone DSNs.
func parsePoolSizes(query url.Values) (poolSizes, error) {
	pool, err := intParam(query, poolSizeParam)
	if err != nil {
		return poolSizes{}, err
	}
	if pool < 0 {
		return poolSizes{}, fmt.Errorf("invalid %s in DSN: must be non-negative", poolSizeParam)
	}
	pipeline, err := intParam(query, pipelinePoolSizeParam)
	if err != nil {
		return poolSizes{}, err
	}
	return poolSizes{pool: pool, pipeline: cmp.Or(pipeline, pipelinePoolSizeShared)}, nil
}

func intParam(query url.Values, name string) (int, error) {
	raw := query.Get(name)
	if raw == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s in DSN: %w", name, err)
	}
	return v, nil
}

// NewClientFromDSN creates a new Redis client from a DSN string.
// Supports standard redis:// and rediss:// schemes, as well as:
// - redis+sentinel:// for Redis Sentinel
// - redis+cluster:// for Redis Cluster
// If ping is true, it will test the connection before returning.
func newClientFromDSN(dsn string, ping bool) (goredis.UniversalClient, error) {
	if strings.HasPrefix(dsn, "redis+sentinel://") || strings.HasPrefix(dsn, "rediss+sentinel://") {
		return newClientFromSentinelDSN(dsn, ping)
	}

	if strings.HasPrefix(dsn, "redis+cluster://") || strings.HasPrefix(dsn, "rediss+cluster://") {
		return newClientFromClusterDSN(dsn, ping)
	}

	// Standard Redis URL parsing
	opt, err := goredis.ParseURL(dsn)
	if err != nil {
		return nil, err
	}
	applyDSNDefaults(opt)
	client := goredis.NewClient(opt)
	if ping {
		err := testConnectionWithRetry(client)
		if err != nil {
			return nil, err
		}
	}
	return client, nil
}

// newClientFromSentinelDSN parses a Sentinel DSN and creates a failover client.
// Expected format: redis+sentinel://:password@host1:port1,host2:port2/db?sentinelService=mymaster
func newClientFromSentinelDSN(dsn string, ping bool) (goredis.UniversalClient, error) {
	useTLS := strings.HasPrefix(dsn, "rediss+sentinel://")

	// Replace sentinel scheme with redis scheme for URL parsing
	parseDSN := strings.Replace(dsn, "redis+sentinel://", "redis://", 1)
	parseDSN = strings.Replace(parseDSN, "rediss+sentinel://", "redis://", 1)

	u, err := url.Parse(parseDSN)
	if err != nil {
		return nil, fmt.Errorf("failed to parse Sentinel DSN: %w", err)
	}

	password := ""
	if u.User != nil {
		password, _ = u.User.Password()
	}

	username := ""
	if u.User != nil {
		username = u.User.Username()
	}

	db := 0
	if u.Path != "" && u.Path != "/" {
		dbStr := strings.TrimPrefix(u.Path, "/")
		db, err = strconv.Atoi(dbStr)
		if err != nil {
			return nil, fmt.Errorf("invalid database number in DSN: %s", dbStr)
		}
	}

	// Extract sentinel service name from query parameters
	query := u.Query()
	serviceName := query.Get("sentinelService")
	if serviceName == "" {
		return nil, fmt.Errorf("sentinelService parameter is required for Sentinel DSN")
	}

	// Parse sentinel addresses (host:port,host:port,...)
	sentinelAddrs := []string{}
	if u.Host != "" {
		// Split by comma to get multiple sentinel addresses
		hosts := strings.SplitSeq(u.Host, ",")
		for host := range hosts {
			if host != "" {
				sentinelAddrs = append(sentinelAddrs, host)
			}
		}
	}

	if len(sentinelAddrs) == 0 {
		return nil, fmt.Errorf("no sentinel addresses found in DSN")
	}

	sizes, err := parsePoolSizes(query)
	if err != nil {
		return nil, err
	}

	failoverOpts := &goredis.FailoverOptions{
		MasterName:       serviceName,
		SentinelAddrs:    sentinelAddrs,
		DB:               db,
		Username:         username,
		Password:         password,
		DialTimeout:      defaultDialTimeout,
		MaxRetries:       defaultMaxRetries,
		MinRetryBackoff:  defaultMinRetryBackoff,
		MaxRetryBackoff:  defaultMaxRetryBackoff,
		PoolSize:         sizes.pool,
		PipelinePoolSize: sizes.pipeline,
	}

	if useTLS {
		failoverOpts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	client := goredis.NewFailoverClient(failoverOpts)

	if ping {
		err := testConnectionWithRetry(client)
		if err != nil {
			return nil, err
		}
	}

	return client, nil
}

// newClientFromClusterDSN parses a Cluster DSN and creates a cluster client.
// Expected format: redis+cluster://:password@node1:port1,node2:port2,node3:port3
// Note: Redis Cluster does not support multiple databases, so DB parameter is ignored
func newClientFromClusterDSN(dsn string, ping bool) (goredis.UniversalClient, error) {
	useTLS := strings.HasPrefix(dsn, "rediss+cluster://")

	// Replace cluster scheme with redis scheme for URL parsing
	parseDSN := strings.Replace(dsn, "redis+cluster://", "redis://", 1)
	parseDSN = strings.Replace(parseDSN, "rediss+cluster://", "redis://", 1)

	u, err := url.Parse(parseDSN)
	if err != nil {
		return nil, fmt.Errorf("failed to parse Cluster DSN: %w", err)
	}

	password := ""
	if u.User != nil {
		password, _ = u.User.Password()
	}

	username := ""
	if u.User != nil {
		username = u.User.Username()
	}

	// Parse cluster node addresses (host:port,host:port,...)
	clusterAddrs := []string{}
	if u.Host != "" {
		// Split by comma to get multiple node addresses
		hosts := strings.SplitSeq(u.Host, ",")
		for host := range hosts {
			if host != "" {
				clusterAddrs = append(clusterAddrs, host)
			}
		}
	}

	if len(clusterAddrs) == 0 {
		return nil, fmt.Errorf("no cluster node addresses found in DSN")
	}

	sizes, err := parsePoolSizes(u.Query())
	if err != nil {
		return nil, err
	}

	clusterOpts := &goredis.ClusterOptions{
		Addrs:            clusterAddrs,
		Username:         username,
		Password:         password,
		DialTimeout:      defaultDialTimeout,
		MaxRetries:       defaultMaxRetries,
		MinRetryBackoff:  defaultMinRetryBackoff,
		MaxRetryBackoff:  defaultMaxRetryBackoff,
		PoolSize:         sizes.pool,
		PipelinePoolSize: sizes.pipeline,
	}

	if useTLS {
		clusterOpts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	clusterClient := goredis.NewClusterClient(clusterOpts)

	if ping {
		err := testConnectionWithRetry(clusterClient)
		if err != nil {
			return nil, err
		}
	}

	return clusterClient, nil
}

// testConnectionWithRetry tests the connection with retries using exponential backoff.
// This is particularly important for cloud environments (like AWS ElastiCache)
// where initial connections may fail due to DNS resolution delays or network
// initialization timing issues during pod startup.
func testConnectionWithRetry(client goredis.UniversalClient) error {
	var lastErr error
	retryInterval := initialPingRetryInterval

	for i := range maxPingRetries {
		ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
		_, err := client.Ping(ctx).Result()
		cancel()
		if err == nil {
			if i > 0 {
				// Log successful connection after retries for debugging
				fmt.Printf("Redis connection established after %d attempt(s)\n", i+1)
			}
			return nil
		}
		lastErr = err

		// Don't sleep after the last attempt
		if i < maxPingRetries-1 {
			fmt.Printf("Redis connection attempt %d/%d failed: %v, retrying in %v...\n", i+1, maxPingRetries, err, retryInterval)
			time.Sleep(retryInterval)
			// Exponential backoff with cap
			retryInterval *= 2
			if retryInterval > maxPingRetryInterval {
				retryInterval = maxPingRetryInterval
			}
		}
	}
	return fmt.Errorf("failed to connect to Redis after %d attempts: %w", maxPingRetries, lastErr)
}

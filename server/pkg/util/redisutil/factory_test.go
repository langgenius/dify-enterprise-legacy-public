package redisutil

import (
	"crypto/tls"
	"strings"
	"testing"
	"time"

	commonconf "github.com/langgenius/dify-enterprise/pkg/apis/common"
	goredis "github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/types/known/durationpb"
)

// fakeRedisConf is a hand-rolled stand-in that satisfies the RedisConf
// interface without depending on commonconf.Redis directly. Each test builds
// one with only the fields it cares about.
type fakeRedisConf struct {
	mode       string
	standalone *commonconf.RedisStandalone
	sentinel   *commonconf.RedisSentinel
	common     *commonconf.RedisCommon
}

func (f *fakeRedisConf) GetMode() string                            { return f.mode }
func (f *fakeRedisConf) GetStandalone() *commonconf.RedisStandalone { return f.standalone }
func (f *fakeRedisConf) GetSentinel() *commonconf.RedisSentinel     { return f.sentinel }
func (f *fakeRedisConf) GetCommon() *commonconf.RedisCommon         { return f.common }

func TestNewClientFromConf_Sentinel(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeSentinel,
		sentinel: &commonconf.RedisSentinel{
			Addrs:       "s1:26379,s2:26379",
			ServiceName: "mymaster",
		},
		common: &commonconf.RedisCommon{Db: 1},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if c == nil {
		t.Fatal("expected non-nil UniversalClient")
	}
}

func TestNewClientFromConf_SentinelMissingServiceName(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeSentinel,
		sentinel: &commonconf.RedisSentinel{
			Addrs: "s1:26379",
		},
		common: &commonconf.RedisCommon{},
	}
	_, err := NewClientFromConf(r, false)
	if err == nil {
		t.Fatal("expected error for missing service_name, got nil")
	}
	if !strings.Contains(err.Error(), "service_name") {
		t.Fatalf("error should mention service_name, got: %v", err)
	}
}

func TestNewClientFromConf_Standalone(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeStandalone,
		standalone: &commonconf.RedisStandalone{
			Addr: "redis.example.com",
			Port: 6379,
		},
		common: &commonconf.RedisCommon{Password: "pw", Db: 2},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, ok := c.(*goredis.Client); !ok {
		t.Fatalf("expected *goredis.Client, got %T", c)
	}
}

func TestNewClientFromConf_StandaloneMissingAddr(t *testing.T) {
	r := &fakeRedisConf{
		mode:       RedisModeStandalone,
		standalone: &commonconf.RedisStandalone{Port: 6379},
		common:     &commonconf.RedisCommon{},
	}
	_, err := NewClientFromConf(r, false)
	if err == nil {
		t.Fatal("expected error for missing standalone.addr, got nil")
	}
}

func TestNewClientFromConf_EmptyModeRejected(t *testing.T) {
	// Mode must be set explicitly; there is no silent fallback.
	r := &fakeRedisConf{mode: ""}
	_, err := NewClientFromConf(r, false)
	if err == nil {
		t.Fatal("expected error for empty mode, got nil")
	}
	if !strings.Contains(err.Error(), "required") {
		t.Fatalf("error should say mode is required, got: %v", err)
	}
}

func TestNewClientFromConf_UnknownMode(t *testing.T) {
	r := &fakeRedisConf{mode: "galaxy"}
	_, err := NewClientFromConf(r, false)
	if err == nil {
		t.Fatal("expected error for unknown mode, got nil")
	}
	if !strings.Contains(err.Error(), "galaxy") {
		t.Fatalf("error should echo the bad mode, got: %v", err)
	}
}

// "cluster" is now an unsupported mode and travels the same default
// rejection path as any other unknown value.
func TestNewClientFromConf_ClusterIsUnknownMode(t *testing.T) {
	r := &fakeRedisConf{
		mode:   "cluster",
		common: &commonconf.RedisCommon{},
	}
	_, err := NewClientFromConf(r, false)
	if err == nil {
		t.Fatal("expected error for mode=cluster, got nil")
	}
	if !strings.Contains(err.Error(), "cluster") {
		t.Fatalf("error should echo the bad mode, got: %v", err)
	}
}

// TestNewClientFromConf_StandalonePropagatesOptions asserts the standalone
// path actually writes auth / DB / timeouts / retry budget onto the underlying
// go-redis *Options. Regression guard against the earlier bug where
// MaxRetries and DialTimeout were silently dropped on the standalone branch.
func TestNewClientFromConf_StandalonePropagatesOptions(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeStandalone,
		standalone: &commonconf.RedisStandalone{
			Addr: "redis.example.com",
			Port: 6380,
		},
		common: &commonconf.RedisCommon{
			Username:     "alice",
			Password:     "s3cret",
			Db:           4,
			ReadTimeout:  durationpb.New(250 * time.Millisecond),
			WriteTimeout: durationpb.New(300 * time.Millisecond),
			DialTimeout:  durationpb.New(7 * time.Second),
			MaxRetries:   5,
		},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	client, ok := c.(*goredis.Client)
	if !ok {
		t.Fatalf("expected *goredis.Client, got %T", c)
	}
	opts := client.Options()

	if opts.Addr != "redis.example.com:6380" {
		t.Errorf("Addr: got %q, want redis.example.com:6380", opts.Addr)
	}
	if opts.Username != "alice" {
		t.Errorf("Username: got %q, want alice", opts.Username)
	}
	if opts.Password != "s3cret" {
		t.Errorf("Password: got %q, want s3cret", opts.Password)
	}
	if opts.DB != 4 {
		t.Errorf("DB: got %d, want 4", opts.DB)
	}
	if opts.ReadTimeout != 250*time.Millisecond {
		t.Errorf("ReadTimeout: got %v, want 250ms", opts.ReadTimeout)
	}
	if opts.WriteTimeout != 300*time.Millisecond {
		t.Errorf("WriteTimeout: got %v, want 300ms", opts.WriteTimeout)
	}
	if opts.DialTimeout != 7*time.Second {
		t.Errorf("DialTimeout: got %v, want 7s", opts.DialTimeout)
	}
	if opts.MaxRetries != 5 {
		t.Errorf("MaxRetries: got %d, want 5", opts.MaxRetries)
	}
}

// Zero/unset DialTimeout / ReadTimeout / WriteTimeout / MaxRetries must fall
// back to package defaults. proto3 cannot distinguish zero from unset, and
// zero on any of these would mean "fail immediately" / "use go-redis's own
// default" — neither is what an operator who left the field unset intends.
func TestNewClientFromConf_StandaloneFallbacksForZeroTimeout(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeStandalone,
		standalone: &commonconf.RedisStandalone{
			Addr: "h",
			Port: 6379,
		},
		common: &commonconf.RedisCommon{},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	opts := c.(*goredis.Client).Options()
	if opts.DialTimeout != defaultDialTimeout {
		t.Errorf("DialTimeout: got %v, want %v (default fallback)", opts.DialTimeout, defaultDialTimeout)
	}
	if opts.ReadTimeout != defaultReadTimeout {
		t.Errorf("ReadTimeout: got %v, want %v (default fallback)", opts.ReadTimeout, defaultReadTimeout)
	}
	if opts.WriteTimeout != defaultWriteTimeout {
		t.Errorf("WriteTimeout: got %v, want %v (default fallback)", opts.WriteTimeout, defaultWriteTimeout)
	}
	if opts.MaxRetries != defaultMaxRetries {
		t.Errorf("MaxRetries: got %d, want %d (default fallback)", opts.MaxRetries, defaultMaxRetries)
	}
}

// Same propagation assertions for the sentinel path so the two modes can't
// silently diverge again. go-redis NewFailoverClient returns a *redis.Client
// whose exposed Options() is *redis.Options, so data-plane auth / DB /
// timeouts are observable; master name + sentinel addrs get translated into
// the client's internal Dialer and are checked by construction error paths.
func TestNewClientFromConf_SentinelPropagatesOptions(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeSentinel,
		sentinel: &commonconf.RedisSentinel{
			Addrs:       "s1:26379,s2:26379",
			ServiceName: "mymaster",
		},
		common: &commonconf.RedisCommon{
			Username:    "alice",
			Password:    "s3cret",
			Db:          3,
			DialTimeout: durationpb.New(4 * time.Second),
			MaxRetries:  7,
		},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	client, ok := c.(*goredis.Client)
	if !ok {
		t.Fatalf("sentinel path should return a *goredis.Client, got %T", c)
	}
	opts := client.Options()

	if opts.Username != "alice" || opts.Password != "s3cret" {
		t.Errorf("data-plane auth not propagated: user=%q pw=%q", opts.Username, opts.Password)
	}
	if opts.DB != 3 {
		t.Errorf("DB: got %d, want 3", opts.DB)
	}
	if opts.DialTimeout != 4*time.Second {
		t.Errorf("DialTimeout: got %v, want 4s", opts.DialTimeout)
	}
	if opts.MaxRetries != 7 {
		t.Errorf("MaxRetries: got %d, want 7", opts.MaxRetries)
	}
}

// When common.dial_timeout is unset the factory must fall back to
// defaultDialTimeout, not to 0 (which go-redis would treat as "fail
// immediately").
func TestNewClientFromConf_SentinelDialTimeoutFallback(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeSentinel,
		sentinel: &commonconf.RedisSentinel{
			Addrs:       "s1:26379",
			ServiceName: "mymaster",
		},
		common: &commonconf.RedisCommon{},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	opts := c.(*goredis.Client).Options()
	if opts.DialTimeout != defaultDialTimeout {
		t.Errorf("DialTimeout: got %v, want %v", opts.DialTimeout, defaultDialTimeout)
	}
	if opts.ReadTimeout != defaultReadTimeout {
		t.Errorf("ReadTimeout: got %v, want %v", opts.ReadTimeout, defaultReadTimeout)
	}
	if opts.WriteTimeout != defaultWriteTimeout {
		t.Errorf("WriteTimeout: got %v, want %v", opts.WriteTimeout, defaultWriteTimeout)
	}
}

// TLS floor on the sentinel factory branch: common.use_ssl=true must produce
// a TLS 1.2+ config. Covers the factory's TLS wiring, which is distinct from
// the DSN path exercised elsewhere.
func TestNewClientFromConf_SentinelTLSFloor(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeSentinel,
		sentinel: &commonconf.RedisSentinel{
			Addrs:       "s1:26379",
			ServiceName: "mymaster",
		},
		common: &commonconf.RedisCommon{UseSsl: true},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	opts := c.(*goredis.Client).Options()
	if opts.TLSConfig == nil {
		t.Fatal("expected TLSConfig to be set when common.use_ssl=true")
	}
	if opts.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion: got %x, want %x (TLS 1.2)",
			opts.TLSConfig.MinVersion, tls.VersionTLS12)
	}
}

// TestBuildStandaloneOptionsForEntraID verifies that the standalone EntraID
// option builder sets TLS and clears static credentials.
// Does not require real Azure credentials.
func TestBuildStandaloneOptionsForEntraID(t *testing.T) {
	common := &commonconf.RedisCommon{Db: 2}
	opts := buildStandaloneOptionsForEntraID("myredis.redis.cache.windows.net", 6380, common, nil)

	if opts.Addr != "myredis.redis.cache.windows.net:6380" {
		t.Errorf("Addr: got %q, want %q", opts.Addr, "myredis.redis.cache.windows.net:6380")
	}
	if opts.DB != 2 {
		t.Errorf("DB: got %d, want 2", opts.DB)
	}
	if opts.TLSConfig == nil {
		t.Fatal("expected TLSConfig to be set")
	}
	if opts.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion: got %x, want %x (TLS 1.2)",
			opts.TLSConfig.MinVersion, tls.VersionTLS12)
	}
	if opts.Username != "" {
		t.Errorf("Username should be empty, got %q", opts.Username)
	}
	if opts.Password != "" {
		t.Errorf("Password should be empty, got %q", opts.Password)
	}
}

// TestPatchFailoverOptionsForEntraID verifies that the sentinel EntraID
// patcher clears static creds, sets TLS when absent, and preserves existing
// TLS config.
func TestPatchFailoverOptionsForEntraID(t *testing.T) {
	t.Run("adds TLS when nil", func(t *testing.T) {
		opts := &goredis.FailoverOptions{
			Username: "user",
			Password: "secret",
		}
		patchFailoverOptionsForEntraID(opts, nil)

		if opts.Username != "" {
			t.Errorf("Username should be cleared, got %q", opts.Username)
		}
		if opts.Password != "" {
			t.Errorf("Password should be cleared, got %q", opts.Password)
		}
		if opts.TLSConfig == nil {
			t.Fatal("expected TLSConfig to be set")
		}
		if opts.TLSConfig.MinVersion != tls.VersionTLS12 {
			t.Errorf("MinVersion: got %x, want %x", opts.TLSConfig.MinVersion, tls.VersionTLS12)
		}
	})

	t.Run("preserves existing TLS", func(t *testing.T) {
		custom := &tls.Config{MinVersion: tls.VersionTLS13}
		opts := &goredis.FailoverOptions{TLSConfig: custom}
		patchFailoverOptionsForEntraID(opts, nil)

		if opts.TLSConfig != custom {
			t.Error("existing TLSConfig should be preserved")
		}
	})
}

// Mirror of the sentinel TLS test for the standalone factory branch.
func TestNewClientFromConf_StandaloneTLSFloor(t *testing.T) {
	r := &fakeRedisConf{
		mode: RedisModeStandalone,
		standalone: &commonconf.RedisStandalone{
			Addr: "localhost",
			Port: 6379,
		},
		common: &commonconf.RedisCommon{UseSsl: true},
	}
	c, err := NewClientFromConf(r, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	opts := c.(*goredis.Client).Options()
	if opts.TLSConfig == nil {
		t.Fatal("expected TLSConfig to be set when common.use_ssl=true")
	}
	if opts.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Errorf("MinVersion: got %x, want %x (TLS 1.2)",
			opts.TLSConfig.MinVersion, tls.VersionTLS12)
	}
}

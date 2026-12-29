package redisutil

import (
	"testing"

	commonconf "github.com/langgenius/dify-enterprise/pkg/apis/common"
	goredis "github.com/redis/go-redis/v9"
)

func TestNewClientFromDSN_StandardRedis(t *testing.T) {
	// Test standard Redis URL (without ping to avoid connection requirement)
	dsn := "redis://:password@localhost:6379/0"
	client, err := newClientFromDSN(dsn, false)
	if err != nil {
		t.Fatalf("Failed to create client from standard Redis DSN: %v", err)
	}
	if client == nil {
		t.Fatal("Expected client to be non-nil")
	}

	// Verify it's a standard client by type assertion
	stdClient, ok := client.(*goredis.Client)
	if !ok {
		t.Fatal("Expected client to be *goredis.Client")
	}

	opts := stdClient.Options()
	if opts.Addr != "localhost:6379" {
		t.Errorf("Expected address 'localhost:6379', got '%s'", opts.Addr)
	}
	if opts.DB != 0 {
		t.Errorf("Expected DB 0, got %d", opts.DB)
	}
	if opts.Password != "password" {
		t.Errorf("Expected password 'password', got '%s'", opts.Password)
	}
}

func TestNewClientFromDSN_Sentinel(t *testing.T) {
	// Test Sentinel URL (without ping to avoid connection requirement)
	dsn := "redis+sentinel://:password@sentinel1:26379,sentinel2:26379,sentinel3:26379/0?sentinelService=mymaster"
	client, err := newClientFromDSN(dsn, false)
	if err != nil {
		t.Fatalf("Failed to create client from Sentinel DSN: %v", err)
	}
	if client == nil {
		t.Fatal("Expected client to be non-nil")
	}

	// Verify it's a failover client by type assertion
	failoverClient, ok := client.(*goredis.Client)
	if !ok {
		t.Fatal("Expected client to be *goredis.Client (failover)")
	}

	opts := failoverClient.Options()
	if opts.DB != 0 {
		t.Errorf("Expected DB 0, got %d", opts.DB)
	}
	if opts.Password != "password" {
		t.Errorf("Expected password 'password', got '%s'", opts.Password)
	}
}

func TestNewClientFromDSN_SentinelWithTLS(t *testing.T) {
	// Test Sentinel URL with TLS (without ping to avoid connection requirement)
	dsn := "rediss+sentinel://:password@sentinel1:26379,sentinel2:26379/1?sentinelService=mymaster"
	client, err := newClientFromDSN(dsn, false)
	if err != nil {
		t.Fatalf("Failed to create client from Sentinel DSN with TLS: %v", err)
	}
	if client == nil {
		t.Fatal("Expected client to be non-nil")
	}

	// Verify it's a failover client by type assertion
	failoverClient, ok := client.(*goredis.Client)
	if !ok {
		t.Fatal("Expected client to be *goredis.Client (failover with TLS)")
	}

	opts := failoverClient.Options()
	if opts.DB != 1 {
		t.Errorf("Expected DB 1, got %d", opts.DB)
	}
	if opts.TLSConfig == nil {
		t.Error("Expected TLS config to be set for rediss+sentinel scheme")
	}
}

func TestNewClientFromDSN_SentinelMissingServiceName(t *testing.T) {
	// Test Sentinel URL without service name - should fail
	dsn := "redis+sentinel://:password@sentinel1:26379,sentinel2:26379/0"
	_, err := newClientFromDSN(dsn, false)
	if err == nil {
		t.Fatal("Expected error for Sentinel DSN without sentinelService parameter")
	}
	if err.Error() != "sentinelService parameter is required for Sentinel DSN" {
		t.Errorf("Expected specific error message, got: %v", err)
	}
}

func TestNewClientFromDSN_SentinelNoAddresses(t *testing.T) {
	// Test Sentinel URL without addresses - should fail
	dsn := "redis+sentinel://:password@/0?sentinelService=mymaster"
	_, err := newClientFromDSN(dsn, false)
	if err == nil {
		t.Fatal("Expected error for Sentinel DSN without addresses")
	}
	if err.Error() != "no sentinel addresses found in DSN" {
		t.Errorf("Expected specific error message, got: %v", err)
	}
}

func TestNewClientFromDSN_InvalidScheme(t *testing.T) {
	// Test invalid Redis URL scheme
	dsn := "invalid://:password@localhost:6379/0"
	_, err := newClientFromDSN(dsn, false)
	if err == nil {
		t.Fatal("Expected error for invalid URL scheme")
	}
}

func TestNewClientFromDSN_Cluster(t *testing.T) {
	// Test Cluster URL (without ping to avoid connection requirement)
	dsn := "redis+cluster://:password@node1:6379,node2:6379,node3:6379"
	client, err := newClientFromDSN(dsn, false)
	if err != nil {
		t.Fatalf("Failed to create client from Cluster DSN: %v", err)
	}
	if client == nil {
		t.Fatal("Expected client to be non-nil")
	}

	// Verify it's a cluster client by type assertion
	clusterClient, ok := client.(*goredis.ClusterClient)
	if !ok {
		t.Fatal("Expected client to be *goredis.ClusterClient")
	}

	opts := clusterClient.Options()
	if opts.Password != "password" {
		t.Errorf("Expected password 'password', got '%s'", opts.Password)
	}

	// Cluster clients don't support DB selection (always 0)
	// Just verify the client was created successfully
	if err := client.Close(); err != nil {
		t.Errorf("Failed to close client: %v", err)
	}
}

func TestNewClientFromDSN_ClusterWithTLS(t *testing.T) {
	// Test Cluster URL with TLS (without ping to avoid connection requirement)
	dsn := "rediss+cluster://:password@node1:6379,node2:6379"
	client, err := newClientFromDSN(dsn, false)
	if err != nil {
		t.Fatalf("Failed to create client from Cluster DSN with TLS: %v", err)
	}
	if client == nil {
		t.Fatal("Expected client to be non-nil")
	}

	// Verify it's a cluster client by type assertion
	clusterClient, ok := client.(*goredis.ClusterClient)
	if !ok {
		t.Fatal("Expected client to be *goredis.ClusterClient")
	}

	opts := clusterClient.Options()
	if opts.TLSConfig == nil {
		t.Error("Expected TLS config to be set for rediss+cluster scheme")
	}

	if err := client.Close(); err != nil {
		t.Errorf("Failed to close client: %v", err)
	}
}

func TestNewClientFromSentinelDSN_ParsesAddressesCorrectly(t *testing.T) {
	tests := []struct {
		name       string
		dsn        string
		expectedDB int
	}{
		{
			name:       "Three sentinels",
			dsn:        "redis+sentinel://:pass@s1:26379,s2:26379,s3:26379/0?sentinelService=mymaster",
			expectedDB: 0,
		},
		{
			name:       "Two sentinels with DB 1",
			dsn:        "redis+sentinel://:pass@s1:26379,s2:26379/1?sentinelService=primary",
			expectedDB: 1,
		},
		{
			name:       "Single sentinel",
			dsn:        "redis+sentinel://:pass@sentinel:26379/0?sentinelService=master",
			expectedDB: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := newClientFromSentinelDSN(tt.dsn, false)
			if err != nil {
				t.Fatalf("Failed to create client: %v", err)
			}
			if client == nil {
				t.Fatal("Expected client to be non-nil")
			}

			// Type assert to get options
			failoverClient, ok := client.(*goredis.Client)
			if !ok {
				t.Fatal("Expected client to be *goredis.Client (failover)")
			}

			opts := failoverClient.Options()
			if opts.DB != tt.expectedDB {
				t.Errorf("Expected DB %d, got %d", tt.expectedDB, opts.DB)
			}

			// Verify the client type is correct by checking we can close it
			if err := client.Close(); err != nil {
				t.Errorf("Failed to close client: %v", err)
			}
		})
	}
}

func TestNewClientFromClusterDSN_ParsesAddressesCorrectly(t *testing.T) {
	tests := []struct {
		name string
		dsn  string
	}{
		{
			name: "Three cluster nodes",
			dsn:  "redis+cluster://:pass@node1:6379,node2:6379,node3:6379",
		},
		{
			name: "Two cluster nodes",
			dsn:  "redis+cluster://:pass@node1:6379,node2:6379",
		},
		{
			name: "Single cluster node",
			dsn:  "redis+cluster://:pass@node:6379",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := newClientFromClusterDSN(tt.dsn, false)
			if err != nil {
				t.Fatalf("Failed to create client: %v", err)
			}
			if client == nil {
				t.Fatal("Expected client to be non-nil")
			}

			// Type assert to verify it's a cluster client
			clusterClient, ok := client.(*goredis.ClusterClient)
			if !ok {
				t.Fatal("Expected client to be *goredis.ClusterClient")
			}

			// Verify we can get options
			opts := clusterClient.Options()
			if opts == nil {
				t.Error("Expected Options() to return non-nil")
			}

			// Verify the client type is correct by checking we can close it
			if err := client.Close(); err != nil {
				t.Errorf("Failed to close client: %v", err)
			}
		})
	}
}

func TestNewClientFromDSN_ClusterNoAddresses(t *testing.T) {
	// Test Cluster URL without addresses - should fail
	dsn := "redis+cluster://:password@"
	_, err := newClientFromDSN(dsn, false)
	if err == nil {
		t.Fatal("Expected error for Cluster DSN without addresses")
	}
	if err.Error() != "no cluster node addresses found in DSN" {
		t.Errorf("Expected specific error message, got: %v", err)
	}
}

// TestClientTypeCompatibility ensures all client types return UniversalClient interface
func TestClientTypeCompatibility(t *testing.T) {
	tests := []struct {
		name string
		dsn  string
	}{
		{"Standard Redis", "redis://:password@localhost:6379/0"},
		{"Sentinel", "redis+sentinel://:password@sentinel1:26379/0?sentinelService=mymaster"},
		{"Cluster", "redis+cluster://:password@node1:6379,node2:6379"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := newClientFromDSN(tt.dsn, false)
			if err != nil {
				t.Fatalf("Failed to create client: %v", err)
			}

			// Verify it satisfies the UniversalClient interface
			var _ goredis.UniversalClient = client

			// Verify client is not nil and can be closed
			if client == nil {
				t.Fatal("Expected client to be non-nil")
			}

			// Clean up
			if err := client.Close(); err != nil {
				t.Errorf("Failed to close client: %v", err)
			}
		})
	}
}

func poolSizesOf(t *testing.T, c goredis.UniversalClient) (pool, pipeline int) {
	t.Helper()
	switch client := c.(type) {
	case *goredis.Client:
		return client.Options().PoolSize, client.Options().PipelinePoolSize
	case *goredis.ClusterClient:
		return client.Options().PoolSize, client.Options().PipelinePoolSize
	default:
		t.Fatalf("unexpected client type %T", c)
		return 0, 0
	}
}

func TestClientsShareMainPoolForPipelines(t *testing.T) {
	sentinelConf := &fakeRedisConf{
		mode:     RedisModeSentinel,
		sentinel: &commonconf.RedisSentinel{Addrs: "s1:26379", ServiceName: "mymaster"},
		common:   &commonconf.RedisCommon{},
	}
	standaloneConf := &fakeRedisConf{
		mode:       RedisModeStandalone,
		standalone: &commonconf.RedisStandalone{Addr: "localhost", Port: 6379},
		common:     &commonconf.RedisCommon{},
	}

	tests := []struct {
		name  string
		build func() (goredis.UniversalClient, error)
	}{
		{"NewClient", func() (goredis.UniversalClient, error) {
			return NewClient(ConnectionConfig{Addr: "localhost", Port: 6379}, false)
		}},
		{"standard DSN", func() (goredis.UniversalClient, error) {
			return newClientFromDSN("redis://localhost:6379/0", false)
		}},
		{"sentinel DSN", func() (goredis.UniversalClient, error) {
			return newClientFromDSN("redis+sentinel://s1:26379/0?sentinelService=mymaster", false)
		}},
		{"cluster DSN", func() (goredis.UniversalClient, error) {
			return newClientFromDSN("redis+cluster://n1:7000,n2:7001", false)
		}},
		{"standalone conf", func() (goredis.UniversalClient, error) {
			return NewClientFromConf(standaloneConf, false)
		}},
		{"sentinel conf", func() (goredis.UniversalClient, error) {
			return NewClientFromConf(sentinelConf, false)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := tt.build()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			t.Cleanup(func() { _ = c.Close() })
			if _, got := poolSizesOf(t, c); got != pipelinePoolSizeShared {
				t.Errorf("PipelinePoolSize: got %d, want %d", got, pipelinePoolSizeShared)
			}
		})
	}
}

func TestEntraIDOptionsShareMainPoolForPipelines(t *testing.T) {
	standalone := buildStandaloneOptionsForEntraID("myredis.redis.cache.windows.net", 6380, &commonconf.RedisCommon{}, nil)
	if standalone.PipelinePoolSize != pipelinePoolSizeShared {
		t.Errorf("standalone PipelinePoolSize: got %d, want %d", standalone.PipelinePoolSize, pipelinePoolSizeShared)
	}

	dsn := &goredis.Options{}
	applyDSNDefaults(dsn)
	if dsn.PipelinePoolSize != pipelinePoolSizeShared {
		t.Errorf("DSN PipelinePoolSize: got %d, want %d", dsn.PipelinePoolSize, pipelinePoolSizeShared)
	}
}

var dsnPrefixes = map[string]string{
	"standard": "redis://localhost:6379/0?",
	"sentinel": "redis+sentinel://s1:26379/0?sentinelService=mymaster&",
	"cluster":  "redis+cluster://n1:7000,n2:7001?",
}

func TestNewClientFromDSN_PoolSettings(t *testing.T) {
	tests := []struct {
		query        string
		wantPool     int
		wantPipeline int
	}{
		{"pool_size=7", 7, pipelinePoolSizeShared},
		{"pool_size=7&pipeline_pool_size=5", 7, 5},
		{"pool_size=7&pipeline_pool_size=-1", 7, pipelinePoolSizeShared},
		{"pool_size=7&pipeline_pool_size=0", 7, pipelinePoolSizeShared},
	}
	for kind, prefix := range dsnPrefixes {
		for _, tt := range tests {
			t.Run(kind+"/"+tt.query, func(t *testing.T) {
				c, err := newClientFromDSN(prefix+tt.query, false)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				t.Cleanup(func() { _ = c.Close() })
				pool, pipeline := poolSizesOf(t, c)
				if pool != tt.wantPool || pipeline != tt.wantPipeline {
					t.Errorf("got pool=%d pipeline=%d, want pool=%d pipeline=%d",
						pool, pipeline, tt.wantPool, tt.wantPipeline)
				}
			})
		}
	}
}

func TestNewClientFromDSN_InvalidPoolSettings(t *testing.T) {
	for kind, prefix := range dsnPrefixes {
		for _, query := range []string{"pool_size=abc", "pool_size=-1", "pipeline_pool_size=abc"} {
			t.Run(kind+"/"+query, func(t *testing.T) {
				c, err := newClientFromDSN(prefix+query, false)
				if err == nil {
					_ = c.Close()
					t.Fatal("expected an error, got nil")
				}
			})
		}
	}
}

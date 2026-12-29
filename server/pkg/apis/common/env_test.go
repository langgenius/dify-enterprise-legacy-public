package common

import (
	"maps"
	"net/url"
	"strings"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
)

func setDBEnv(t *testing.T, overrides map[string]string) {
	t.Helper()
	defaults := map[string]string{
		"DB_ENGINE":          "postgres",
		"ENTERPRISE_DB_USER": "user",
		"ENTERPRISE_DB_PASS": "pass",
		"DB_HOST":            "localhost",
		"DB_PORT":            "5432",
		"ENTERPRISE_DB_NAME": "enterprise",
		"DB_SSL_MODE":        "",
		"DB_EXTRAS":          "",
		"DB_TLS":             "",
		"DB_PARAMS":          "",
	}
	maps.Copy(defaults, overrides)
	for k, v := range defaults {
		t.Setenv(k, v)
	}
}

func TestDataSourceFromEnv_Postgres(t *testing.T) {
	t.Run("defaults ssl mode to disable", func(t *testing.T) {
		setDBEnv(t, map[string]string{"DB_ENGINE": "postgres"})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)
		require.Equal(t, EnginePostgres, ds.GetDriver())

		source, err := ds.GetSource()
		require.NoError(t, err)

		parsed, err := url.Parse(source)
		require.NoError(t, err)
		require.Equal(t, "user", parsed.User.Username())
		require.Equal(t, "localhost:5432", parsed.Host)
		require.Equal(t, "/enterprise", parsed.Path)
		require.Equal(t, "disable", parsed.Query().Get("sslmode"))
	})

	t.Run("password with url-reserved characters round-trips", func(t *testing.T) {
		// These are the characters that silently corrupt shell-interpolated DSN URIs.
		pwd := "p@ss#w/o:rd?x"
		setDBEnv(t, map[string]string{
			"DB_ENGINE":          "postgres",
			"ENTERPRISE_DB_PASS": pwd,
		})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)

		source, err := ds.GetSource()
		require.NoError(t, err)
		parsed, err := url.Parse(source)
		require.NoError(t, err)
		gotPwd, ok := parsed.User.Password()
		require.True(t, ok)
		require.Equal(t, pwd, gotPwd)
	})

	t.Run("extras merged with timezone", func(t *testing.T) {
		setDBEnv(t, map[string]string{
			"DB_ENGINE": "postgres",
			"DB_EXTRAS": "application_name=otel",
		})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)

		source, err := ds.GetSource()
		require.NoError(t, err)
		parsed, err := url.Parse(source)
		require.NoError(t, err)
		query, err := url.ParseQuery(strings.ReplaceAll(parsed.RawQuery, "%20", "+"))
		require.NoError(t, err)
		require.Equal(t, "otel", query.Get("application_name"))
		require.Equal(t, "-c timezone=UTC", query.Get("options"))
	})
}

func TestDataSourceFromEnv_MySQL(t *testing.T) {
	t.Run("defaults when tls/params unset", func(t *testing.T) {
		setDBEnv(t, map[string]string{
			"DB_ENGINE": "mysql",
			"DB_PORT":   "3306",
		})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)
		require.Equal(t, EngineMySQL, ds.GetDriver())

		source, err := ds.GetSource()
		require.NoError(t, err)
		cfg, err := mysqldriver.ParseDSN(source)
		require.NoError(t, err)
		require.Equal(t, "user", cfg.User)
		require.Equal(t, "pass", cfg.Passwd)
		require.Equal(t, "localhost:3306", cfg.Addr)
		require.Equal(t, "enterprise", cfg.DBName)
		require.Empty(t, cfg.TLSConfig)
	})

	t.Run("tls enabled via env", func(t *testing.T) {
		setDBEnv(t, map[string]string{
			"DB_ENGINE": "mysql",
			"DB_PORT":   "3306",
			"DB_TLS":    "true",
		})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)

		source, err := ds.GetSource()
		require.NoError(t, err)
		cfg, err := mysqldriver.ParseDSN(source)
		require.NoError(t, err)
		require.Equal(t, "true", cfg.TLSConfig)
	})

	t.Run("params merged into DSN", func(t *testing.T) {
		setDBEnv(t, map[string]string{
			"DB_ENGINE": "mysql",
			"DB_PORT":   "3306",
			"DB_PARAMS": "charset=utf8mb4&loc=UTC",
		})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)

		source, err := ds.GetSource()
		require.NoError(t, err)
		cfg, err := mysqldriver.ParseDSN(source)
		require.NoError(t, err)
		require.Equal(t, "UTC", cfg.Loc.String())
		// go-sql-driver consumes "charset" internally rather than exposing it via
		// cfg.Params; verify it reached the DSN query string.
		require.Contains(t, source, "charset=utf8mb4")
	})

	t.Run("password with url-reserved characters round-trips", func(t *testing.T) {
		pwd := "p@ss#w/o:rd?x"
		setDBEnv(t, map[string]string{
			"DB_ENGINE":          "mysql",
			"DB_PORT":            "3306",
			"ENTERPRISE_DB_PASS": pwd,
		})
		ds, err := DataSourceFromEnv()
		require.NoError(t, err)

		source, err := ds.GetSource()
		require.NoError(t, err)
		cfg, err := mysqldriver.ParseDSN(source)
		require.NoError(t, err)
		require.Equal(t, pwd, cfg.Passwd)
	})
}

func TestDataSourceFromEnv_TiDB(t *testing.T) {
	setDBEnv(t, map[string]string{
		"DB_ENGINE": "tidb",
		"DB_PORT":   "4000",
	})
	ds, err := DataSourceFromEnv()
	require.NoError(t, err)
	// TiDB uses the MySQL wire protocol, so ConfigFromDbInstance returns a MySQL DataSource.
	require.Equal(t, EngineMySQL, ds.GetDriver())

	source, err := ds.GetSource()
	require.NoError(t, err)
	cfg, err := mysqldriver.ParseDSN(source)
	require.NoError(t, err)
	require.Equal(t, "localhost:4000", cfg.Addr)
}

func TestDataSourceFromEnv_Errors(t *testing.T) {
	tests := []struct {
		name        string
		override    map[string]string
		expectError string
	}{
		{
			name:        "missing engine",
			override:    map[string]string{"DB_ENGINE": ""},
			expectError: "DB_ENGINE is required",
		},
		{
			name:        "unsupported engine",
			override:    map[string]string{"DB_ENGINE": "cassandra"},
			expectError: "unsupported DB_ENGINE",
		},
		{
			name:        "missing user",
			override:    map[string]string{"ENTERPRISE_DB_USER": ""},
			expectError: "ENTERPRISE_DB_USER is required",
		},
		{
			name:        "missing password",
			override:    map[string]string{"ENTERPRISE_DB_PASS": ""},
			expectError: "ENTERPRISE_DB_PASS is required",
		},
		{
			name:        "missing host",
			override:    map[string]string{"DB_HOST": ""},
			expectError: "DB_HOST is required",
		},
		{
			name:        "missing port",
			override:    map[string]string{"DB_PORT": ""},
			expectError: "DB_PORT is required",
		},
		{
			name:        "non-numeric port",
			override:    map[string]string{"DB_PORT": "not-a-number"},
			expectError: "parse DB_PORT",
		},
		{
			name:        "missing db name",
			override:    map[string]string{"ENTERPRISE_DB_NAME": ""},
			expectError: "ENTERPRISE_DB_NAME is required",
		},
		{
			name:        "invalid tls",
			override:    map[string]string{"DB_ENGINE": "mysql", "DB_PORT": "3306", "DB_TLS": "maybe"},
			expectError: "parse DB_TLS",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setDBEnv(t, tt.override)
			_, err := DataSourceFromEnv()
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.expectError)
		})
	}
}

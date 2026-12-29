package common

import (
	"fmt"
	"os"
	"strconv"
)

// DataSourceFromEnv reads enterprise-database connection fields from the environment
// and returns a DataSource whose GetSource() percent-encodes credentials via
// ConfigFromDbInstance — the same dispatcher the main EE services use. Callers
// must never build the DSN string themselves; they get a safe one from this helper.
//
// Required env: DB_ENGINE, DB_HOST, DB_PORT, ENTERPRISE_DB_USER, ENTERPRISE_DB_PASS,
// ENTERPRISE_DB_NAME.
// Per-engine optional env:
//   - postgres:     DB_SSL_MODE (default "disable"), DB_EXTRAS
//   - mysql / tidb: DB_TLS, DB_PARAMS
func DataSourceFromEnv() (DataSource, error) {
	engine := os.Getenv("DB_ENGINE")
	if engine == "" {
		return nil, fmt.Errorf("DB_ENGINE is required")
	}

	user := os.Getenv("ENTERPRISE_DB_USER")
	if user == "" {
		return nil, fmt.Errorf("ENTERPRISE_DB_USER is required")
	}
	password := os.Getenv("ENTERPRISE_DB_PASS")
	if password == "" {
		return nil, fmt.Errorf("ENTERPRISE_DB_PASS is required")
	}
	host := os.Getenv("DB_HOST")
	if host == "" {
		return nil, fmt.Errorf("DB_HOST is required")
	}
	portStr := os.Getenv("DB_PORT")
	if portStr == "" {
		return nil, fmt.Errorf("DB_PORT is required")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("parse DB_PORT: %w", err)
	}
	dbName := os.Getenv("ENTERPRISE_DB_NAME")
	if dbName == "" {
		return nil, fmt.Errorf("ENTERPRISE_DB_NAME is required")
	}

	dialect, err := dialectOptionsFromEnv(engine)
	if err != nil {
		return nil, err
	}

	instance := &DbInstance{
		Engine:         engine,
		Host:           host,
		Port:           int32(port),
		DialectOptions: dialect,
	}
	ref := &DatabaseRef{
		Name:     dbName,
		User:     user,
		Password: password,
	}
	return ConfigFromDbInstance(instance, ref)
}

func dialectOptionsFromEnv(engine string) (*DialectOptions, error) {
	switch engine {
	case string(EnginePostgres):
		sslMode := os.Getenv("DB_SSL_MODE")
		if sslMode == "" {
			sslMode = "disable"
		}
		return &DialectOptions{
			Postgres: &PostgresOptions{
				SslMode: sslMode,
				Extras:  os.Getenv("DB_EXTRAS"),
			},
		}, nil
	case string(EngineMySQL), string(EngineTiDB):
		tls := false
		if tlsStr := os.Getenv("DB_TLS"); tlsStr != "" {
			parsed, err := strconv.ParseBool(tlsStr)
			if err != nil {
				return nil, fmt.Errorf("parse DB_TLS: %w", err)
			}
			tls = parsed
		}
		return &DialectOptions{
			Mysql: &MysqlOptions{
				Params: os.Getenv("DB_PARAMS"),
				Tls:    tls,
			},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported DB_ENGINE %q (supported: postgres, mysql, tidb)", engine)
	}
}

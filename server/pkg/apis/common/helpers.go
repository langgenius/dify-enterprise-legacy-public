package common

import (
	"fmt"
	"net/url"

	"github.com/go-sql-driver/mysql"
	"github.com/langgenius/dify-enterprise/pkg/util/dbextra"
)

type MetricsSource = string

const (
	MetricsSourceDisabled   MetricsSource = "disabled"
	MetricsSourcePrometheus MetricsSource = "prometheus"
	MetricsSourceCadvisor   MetricsSource = "cadvisor"
)

type DBDriver string

const (
	EnginePostgres DBDriver = "postgres"
	EngineMySQL    DBDriver = "mysql"
	EngineTiDB     DBDriver = "tidb"
)

const (
	// PostgreSQL DSN format: postgresql://user:password@host:port/dbname?sslmode=disable
	pgDbSource = "%s://%s:%s@%s:%d/%s?sslmode=%s"
)

type DataSource interface {
	GetSource() (string, error)
	GetDriver() DBDriver
}

type PostgresDataSource struct {
	User      string
	Password  string
	Host      string
	Port      int32
	DbName    string
	SslMode   string // disable, require, verify-ca, verify-full
	UriScheme string // postgresql
	Extras    string // additional connection parameters
}

func (c *PostgresDataSource) GetDriver() DBDriver {
	return EnginePostgres
}

// GetSource generates PostgreSQL DSN format
// Format: postgresql://user:password@host:port/dbname?sslmode=disable&options=-c%20timezone=UTC
func (c *PostgresDataSource) GetSource() (string, error) {
	user := url.QueryEscape(c.User)
	password := url.QueryEscape(c.Password)
	source := fmt.Sprintf(pgDbSource, c.UriScheme, user, password, c.Host, c.Port, c.DbName, c.SslMode)
	extras, err := dbextra.ParseDbExtras(c.Extras, string(EnginePostgres))
	if err != nil {
		return "", fmt.Errorf("parse postgres extras: %w", err)
	}
	if extras != "" {
		source = fmt.Sprintf("%s&%s", source, extras)
	}
	return source, nil
}

type MySQLDataSource struct {
	User        string
	Password    string
	Host        string
	Port        int32
	DbName      string
	Params      string // charset=utf8mb4&parseTime=true&loc=UTC
	Tls         bool   // TLS enabled
}

func (c *MySQLDataSource) GetDriver() DBDriver {
	return EngineMySQL
}

// GetSource generates MySQL/TiDB DSN format using mysql.Config for proper escaping
// Format: user:password@tcp(host:port)/dbname?charset=utf8mb4&parseTime=true&loc=UTC
func (c *MySQLDataSource) GetSource() (string, error) {
	cfg := mysql.Config{
		User:                 c.User,
		Passwd:               c.Password,
		Net:                  "tcp",
		Addr:                 fmt.Sprintf("%s:%d", c.Host, c.Port),
		DBName:               c.DbName,
		AllowNativePasswords: true,
		ParseTime:            true,
		Loc:                  nil, // UTC
	}

	params := parseParams(c.Params)
	if _, ok := params["charset"]; !ok {
		params["charset"] = "utf8mb4"
	}
	if _, ok := params["parseTime"]; !ok {
		params["parseTime"] = "true"
	}

	if tlsParam, ok := params["tls"]; ok {
		delete(params, "tls")
		switch tlsParam {
		case "", "false", "0":
			// explicit no-op
		default:
			cfg.TLSConfig = tlsParam
		}
	} else if c.Tls {
		cfg.TLSConfig = "true"
	}

	cfg.Params = params

	return cfg.FormatDSN(), nil
}

func parseParams(params string) map[string]string {
	result := make(map[string]string)
	values, err := url.ParseQuery(params)
	if err != nil {
		return result
	}
	for k, v := range values {
		if len(v) > 0 {
			result[k] = v[0]
		}
	}
	return result
}

type MarketplaceConfigs struct {
	Url     string
	Enabled bool
}

// ConfigFromDbInstance creates a DataSource from DbInstance and DatabaseRef
// Returns PostgresDataSource for PostgreSQL or MySQLDataSource for MySQL/TiDB
func ConfigFromDbInstance(dbInstance *DbInstance, dbRef *DatabaseRef) (DataSource, error) {
	if dbInstance == nil || dbRef == nil {
		return nil, fmt.Errorf("db config is missing")
	}

	engine := dbInstance.Engine
	if engine == "" {
		engine = string(EnginePostgres)
	}

	switch engine {
	case string(EnginePostgres):
		return newPostgresDataSource(dbInstance, dbRef), nil
	case string(EngineMySQL), string(EngineTiDB):
		return newMySQLDataSource(dbInstance, dbRef), nil
	default:
		return nil, fmt.Errorf("unsupported database engine '%s' (supported: postgres, mysql, tidb)", dbInstance.Engine)
	}
}

func newPostgresDataSource(dbInstance *DbInstance, dbRef *DatabaseRef) *PostgresDataSource {
	config := &PostgresDataSource{
		User:      dbRef.User,
		Password:  dbRef.Password,
		Host:      dbInstance.Host,
		Port:      dbInstance.Port,
		DbName:    dbRef.Name,
		UriScheme: "postgresql",
		SslMode:   "disable",
	}

	if dbInstance.DialectOptions != nil && dbInstance.DialectOptions.Postgres != nil {
		pg := dbInstance.DialectOptions.Postgres
		if pg.SslMode != "" {
			config.SslMode = pg.SslMode
		}
		if pg.UriScheme != "" {
			config.UriScheme = pg.UriScheme
		}
		config.Extras = pg.Extras
	}

	return config
}

func newMySQLDataSource(dbInstance *DbInstance, dbRef *DatabaseRef) *MySQLDataSource {
	config := &MySQLDataSource{
		User:     dbRef.User,
		Password: dbRef.Password,
		Host:     dbInstance.Host,
		Port:     dbInstance.Port,
		DbName:   dbRef.Name,
	}

	if dbInstance.DialectOptions != nil && dbInstance.DialectOptions.Mysql != nil {
		mysqlOptions := dbInstance.DialectOptions.Mysql
		config.Params = mysqlOptions.Params
		config.Tls = mysqlOptions.Tls
	}

	return config
}

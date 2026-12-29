//go:build integration

package data_test

import (
	"database/sql"
	"net"
	"net/url"
	"strconv"
	"testing"

	"github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"

	auditconf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	auditdata "github.com/langgenius/dify-enterprise/pkg/audit/data"
	"github.com/langgenius/dify-enterprise/pkg/data/migration"
	enterprisedata "github.com/langgenius/dify-enterprise/pkg/enterprise/data"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func TestEnterpriseStartupMigrationModes(t *testing.T) {
	ds := testdb.NewIntegrationDataSource(t)
	c := &conf.Data{DbInstance: &common.DbInstance{Engine: string(ds.Engine)}, EnterpriseDb: &common.DatabaseRef{}}
	var port string
	driver := string(ds.Engine)
	if driver == "postgres" {
		u, err := url.Parse(ds.DSN)
		require.NoError(t, err)
		c.DbInstance.Host, port = u.Hostname(), u.Port()
		c.EnterpriseDb.Name = u.Path[1:]
		c.EnterpriseDb.User = u.User.Username()
		c.EnterpriseDb.Password, _ = u.User.Password()
		c.DbInstance.DialectOptions = &common.DialectOptions{Postgres: &common.PostgresOptions{SslMode: "disable"}}
		c.DbInstance.Engine = "" // Configs may omit the engine; it means PostgreSQL.
	} else {
		driver = "mysql"
		cfg, err := mysql.ParseDSN(ds.DSN)
		require.NoError(t, err)
		c.DbInstance.Host, port, err = net.SplitHostPort(cfg.Addr)
		require.NoError(t, err)
		c.EnterpriseDb.Name, c.EnterpriseDb.User, c.EnterpriseDb.Password = cfg.DBName, cfg.User, cfg.Passwd
		c.DbInstance.DialectOptions = &common.DialectOptions{Mysql: &common.MysqlOptions{Params: "parseTime=true"}}
	}
	n, err := strconv.Atoi(port)
	require.NoError(t, err)
	c.DbInstance.Port = int32(n)
	off, on := false, true
	c.AutoMigrate = &off
	_, _, err = enterprisedata.NewEnterpriseEntClient(c)
	require.ErrorContains(t, err, "enterprise migrate up")
	r, err := migration.Open(string(ds.Engine), ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, r.Close()) })
	state, err := r.Status(t.Context())
	require.NoError(t, err)
	require.Equal(t, "empty", state.State, "check-only startup must not write DDL")

	c.AutoMigrate = nil
	_, cleanup, err := enterprisedata.NewEnterpriseEntClient(c)
	require.NoError(t, err, "omitted config must default to auto-migrate")
	cleanup()
	require.NoError(t, r.Check(t.Context()))

	c.AutoMigrate = &on
	_, cleanup, err = enterprisedata.NewEnterpriseEntClient(c)
	require.NoError(t, err)
	cleanup()
	c.AutoMigrate = &off
	_, cleanup, err = enterprisedata.NewEnterpriseEntClient(c)
	require.NoError(t, err)
	cleanup()

	db, err := sql.Open(driver, ds.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.ExecContext(t.Context(), `INSERT INTO enterprise_schema_revisions (version,data,file_sha256) VALUES ('20990101000000','{"Revision":{"Version":"20990101000000","Type":2,"Applied":0,"Total":0}}','unknown')`)
	require.NoError(t, err)
	c.AutoMigrate = &off
	_, _, err = enterprisedata.NewEnterpriseEntClient(c)
	require.ErrorContains(t, err, "unknown=", "unknown newer versions must reject startup")
	c.AutoMigrate = nil
	_, _, err = enterprisedata.NewEnterpriseEntClient(c)
	require.ErrorContains(t, err, "unknown to this binary", "default auto-migrate must not change a newer database")
	c.AutoMigrate = &on
	_, _, err = enterprisedata.NewEnterpriseEntClient(c)
	require.ErrorContains(t, err, "unknown to this binary", "old migrators must not change a newer database")

	// Audit owns a separate database on the same instance, as in deployments.
	auditDS := testdb.NewIntegrationDataSource(t)
	auditDB := &common.DatabaseRef{Name: databaseName(t, auditDS), User: c.EnterpriseDb.User, Password: c.EnterpriseDb.Password}
	audit := &auditconf.Data{DbInstance: c.DbInstance, AuditDb: auditDB, DifyDb: c.EnterpriseDb, EnterpriseDb: c.EnterpriseDb,
		Oss: &auditconf.Data_OSS{StorageType: "local", StorageLocalPath: t.TempDir()}}
	audit.AutoMigrate = &off
	_, _, err = auditdata.NewData(audit, nil)
	require.ErrorContains(t, err, "audit migrate up", "explicit false must remain check-only for audit")
	audit.AutoMigrate = nil
	_, cleanup, err = auditdata.NewData(audit, nil)
	require.NoError(t, err, "audit must default to auto-migrate when omitted")
	cleanup()
	audit.AutoMigrate = &on
	_, cleanup, err = auditdata.NewData(audit, nil)
	require.NoError(t, err)
	cleanup()
	audit.AutoMigrate = &off
	_, cleanup, err = auditdata.NewData(audit, nil)
	require.NoError(t, err)
	cleanup()
	auditSQL, err := sql.Open(driver, auditDS.DSN)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, auditSQL.Close()) })
	_, err = auditSQL.ExecContext(t.Context(), `INSERT INTO audit_schema_revisions (version,data,file_sha256) VALUES ('20990101000000','{"Revision":{"Version":"20990101000000","Type":2,"Applied":0,"Total":0}}','unknown')`)
	require.NoError(t, err)
	audit.AutoMigrate = &off
	_, _, err = auditdata.NewData(audit, nil)
	require.ErrorContains(t, err, "unknown=")
	audit.AutoMigrate = nil
	_, _, err = auditdata.NewData(audit, nil)
	require.ErrorContains(t, err, "unknown to this binary")
	audit.AutoMigrate = &on
	_, _, err = auditdata.NewData(audit, nil)
	require.ErrorContains(t, err, "unknown to this binary")
}

func databaseName(t *testing.T, ds testdb.IntegrationDataSource) string {
	t.Helper()
	if ds.Engine == "postgres" {
		u, err := url.Parse(ds.DSN)
		require.NoError(t, err)
		return u.Path[1:]
	}
	cfg, err := mysql.ParseDSN(ds.DSN)
	require.NoError(t, err)
	return cfg.DBName
}

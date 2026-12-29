package data_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/go-kratos/kratos/contrib/encoding/json/v3"
	"github.com/stretchr/testify/require"

	auditconf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	enterpriseconf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data/migration"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

func TestAutoMigrateEnabled(t *testing.T) {
	off, on := false, true
	require.True(t, migration.AutoMigrateEnabled(nil))
	require.True(t, migration.AutoMigrateEnabled(&on))
	require.False(t, migration.AutoMigrateEnabled(&off))
}

func TestConfigAutoMigrateEnvOverride(t *testing.T) {
	enterpriseConfigPath := filepath.Join("..", "..", "..", "hack", "configs", "enterprise", "config.yaml")
	auditConfigPath := filepath.Join("..", "..", "..", "hack", "configs", "audit", "config.yaml")

	cases := []struct {
		name     string
		setEnv   bool
		envValue string
		want     bool
	}{
		{name: "unset defaults to true", setEnv: false, want: true},
		{name: "false disables auto migrate", setEnv: true, envValue: "false", want: false},
		{name: "true enables auto migrate", setEnv: true, envValue: "true", want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig, hadOrig := os.LookupEnv("DB_AUTO_MIGRATE")
			t.Cleanup(func() {
				if hadOrig {
					_ = os.Setenv("DB_AUTO_MIGRATE", orig)
				} else {
					_ = os.Unsetenv("DB_AUTO_MIGRATE")
				}
			})
			if tc.setEnv {
				require.NoError(t, os.Setenv("DB_AUTO_MIGRATE", tc.envValue))
			} else {
				require.NoError(t, os.Unsetenv("DB_AUTO_MIGRATE"))
			}

			entCfg, entCleanup, err := bootstrap.LoadConfig[enterpriseconf.Bootstrap](enterpriseConfigPath, bootstrap.WithEnvSource())
			require.NoError(t, err)
			t.Cleanup(entCleanup)
			require.NotNil(t, entCfg.GetData().AutoMigrate)
			require.Equal(t, tc.want, migration.AutoMigrateEnabled(entCfg.GetData().AutoMigrate))

			auditCfg, auditCleanup, err := bootstrap.LoadConfig[auditconf.Bootstrap](auditConfigPath, bootstrap.WithEnvSource())
			require.NoError(t, err)
			t.Cleanup(auditCleanup)
			require.NotNil(t, auditCfg.GetData().AutoMigrate)
			require.Equal(t, tc.want, migration.AutoMigrateEnabled(auditCfg.GetData().AutoMigrate))
		})
	}
}

package testdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
)

func TestDriverDefaultSQLite(t *testing.T) {
	t.Setenv(EnvDriver, "")
	assert.Equal(t, common.DBDriver("sqlite3"), Driver())

	ds := NewUniqueTestDataSource()
	assert.Equal(t, common.DBDriver("sqlite3"), ds.GetDriver())

	src1, err := ds.GetSource()
	require.NoError(t, err)
	src2, err := ds.GetSource()
	require.NoError(t, err)
	assert.Equal(t, src1, src2)
	assert.Contains(t, src1, "mode=memory")
}

func TestWithPostgresSearchPath(t *testing.T) {
	got, err := withPostgresSearchPath("postgres://user:pass@127.0.0.1:5432/dify?sslmode=disable", "test_1234")
	require.NoError(t, err)
	assert.Contains(t, got, "search_path=test_1234")
	assert.Contains(t, got, "sslmode=disable")

	kv, err := withPostgresSearchPath("host=127.0.0.1 user=postgres dbname=postgres sslmode=disable", "test_1234")
	require.NoError(t, err)
	assert.Equal(t, "host=127.0.0.1 user=postgres dbname=postgres sslmode=disable search_path=test_1234", kv)
}

func TestMissingDSNReturnsError(t *testing.T) {
	for _, drv := range []string{"postgres", "mysql"} {
		t.Run(drv, func(t *testing.T) {
			t.Setenv(EnvDriver, drv)
			t.Setenv(EnvDSN, "")
			ds := NewUniqueTestDataSource()
			_, err := ds.GetSource()
			require.Error(t, err)
		})
	}
}

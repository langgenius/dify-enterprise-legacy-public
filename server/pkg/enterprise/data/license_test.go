package data

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	licenseapi "github.com/langgenius/dify-enterprise/pkg/apis/license"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/enterpriselicense"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/require"
)

type licenseRepoTestFixture struct {
	ctx  context.Context
	data *Data
	repo *licenseRepo
}

func newLicenseRepoTestFixture(t *testing.T) *licenseRepoTestFixture {
	t.Helper()

	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := NewData(enterpriseClient, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)

	return &licenseRepoTestFixture{
		ctx:  context.Background(),
		data: repoData,
		repo: NewLicenseRepo(repoData, logger).(*licenseRepo),
	}
}

func TestLicenseRepoUpdate_ExistingSameLicenseIsIdempotent(t *testing.T) {
	f := newLicenseRepoTestFixture(t)
	clusterID := "cluster-idempotent"
	raw := []byte("license-data")

	_, err := f.data.enterpriseClient.EnterpriseLicense.Create().
		SetID(1).
		SetClusterID(clusterID).
		SetLicense(string(raw)).
		Save(f.ctx)
	require.NoError(t, err)

	err = f.repo.Update(f.ctx, clusterID, raw)
	require.NoError(t, err)

	rows, err := f.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ClusterID(clusterID)).
		All(f.ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].License)
	require.Equal(t, string(raw), *rows[0].License)
}

func TestLicenseRepoUpdate_ExistingClusterUpdatesLicense(t *testing.T) {
	f := newLicenseRepoTestFixture(t)
	clusterID := "cluster-update"
	oldRaw := []byte("old-license-data")
	newRaw := []byte("new-license-data")

	_, err := f.data.enterpriseClient.EnterpriseLicense.Create().
		SetID(1).
		SetClusterID(clusterID).
		SetLicense(string(oldRaw)).
		Save(f.ctx)
	require.NoError(t, err)

	err = f.repo.Update(f.ctx, clusterID, newRaw)
	require.NoError(t, err)

	row, err := f.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ClusterID(clusterID)).
		Only(f.ctx)
	require.NoError(t, err)
	require.NotNil(t, row.License)
	require.Equal(t, string(newRaw), *row.License)
}

func TestLicenseRepoUpdateByID_MissingRowReturnsError(t *testing.T) {
	f := newLicenseRepoTestFixture(t)

	err := f.repo.updateByID(f.ctx, 404, []byte("license-data"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")
}

func TestLicenseRepoUpdate_CreatesMissingClusterLicense(t *testing.T) {
	f := newLicenseRepoTestFixture(t)
	clusterID := "cluster-create"
	raw := []byte("new-license-data")

	err := f.repo.Update(f.ctx, clusterID, raw)
	require.NoError(t, err)

	row, err := f.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ClusterID(clusterID)).
		Only(f.ctx)
	require.NoError(t, err)
	require.NotNil(t, row.License)
	require.Equal(t, string(raw), *row.License)
}

func TestLicenseRepoUpdate_ClaimsLegacyLicenseBeforeUpdating(t *testing.T) {
	f := newLicenseRepoTestFixture(t)
	clusterID := "cluster-legacy"
	legacyRaw := signedOfflineCode(t, clusterID, []byte("legacy-signature"))
	newRaw := signedOfflineCode(t, clusterID, []byte("new-signature"))

	_, err := f.data.enterpriseClient.EnterpriseLicense.Create().
		SetID(1).
		SetLicense(string(legacyRaw)).
		Save(f.ctx)
	require.NoError(t, err)

	err = f.repo.Update(f.ctx, clusterID, newRaw)
	require.NoError(t, err)

	row, err := f.data.enterpriseClient.EnterpriseLicense.Query().
		Where(enterpriselicense.ID(1)).
		Only(f.ctx)
	require.NoError(t, err)
	require.NotNil(t, row.ClusterID)
	require.Equal(t, clusterID, *row.ClusterID)
	require.NotNil(t, row.License)
	require.Equal(t, string(newRaw), *row.License)
}

func signedOfflineCode(t *testing.T, clusterID string, sign []byte) []byte {
	t.Helper()

	offlineCode := licenseapi.NewOfflineCode(licenseapi.License{
		UUID:      uuid.New(),
		ExpireAt:  time.Now().Add(time.Hour).UTC(),
		ClusterID: clusterID,
		Product:   licenseapi.LICENSE_PRODUCT_UNLIMITED,
		Limits: &licenseapi.LimitFields{
			WorkspaceMembers: 10,
			Workspaces:       10,
		},
	}, sign)
	raw, err := offlineCode.String()
	require.NoError(t, err)
	return []byte(raw)
}

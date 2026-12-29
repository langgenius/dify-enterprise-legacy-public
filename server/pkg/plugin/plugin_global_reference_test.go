package plugin

import (
	"context"
	"sync"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/daemonclient/types"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
)

func prepareEntClient(t *testing.T) data.EnterpriseClient {
	t.Helper()
	ret, err := data.NewEnterpriseClientWithMigrateForTest(testdb.NewTestDataSource())
	if err != nil {
		panic(err)
	}
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(ret).Close() })
	return ret
}

// mockPluginInstallUsecase records InstallPluginToTenant invocations for assertion.
type mockPluginInstallUsecase struct {
	mu                         sync.Mutex
	installPluginToTenantCalls []installPluginToTenantCall
}

type installPluginToTenantCall struct {
	tenantID               string
	pluginUniqueIdentifier string
	source                 types.PluginSource
}

func (m *mockPluginInstallUsecase) InstallPluginToTenant(
	ctx context.Context,
	tenantID string,
	pluginUniqueIdentifier string,
	source types.PluginSource,
) (string, error) {
	m.mu.Lock()
	m.installPluginToTenantCalls = append(m.installPluginToTenantCalls, installPluginToTenantCall{
		tenantID:               tenantID,
		pluginUniqueIdentifier: pluginUniqueIdentifier,
		source:                 source,
	})
	m.mu.Unlock()
	return "task-id", nil
}

func (m *mockPluginInstallUsecase) InstalledTenantsForPlugin(context.Context, string) (map[string]InstalledPluginRef, error) {
	return map[string]InstalledPluginRef{}, nil
}

func (m *mockPluginInstallUsecase) UpgradePluginForTenant(context.Context, string, string, string, types.PluginSource) (string, error) {
	return "", nil
}
func (m *mockPluginInstallUsecase) UninstallPluginFromTenant(context.Context, string, string) error {
	return nil
}
func (m *mockPluginInstallUsecase) UninstallAllPluginsForTenant(context.Context, string) error {
	return nil
}
func (m *mockPluginInstallUsecase) UploadPluginPackage(context.Context, string, []byte) (*types.PluginUploadResponse, error) {
	return nil, nil
}
func (m *mockPluginInstallUsecase) ReinstallPlugin(context.Context, string) error {
	return nil
}
func (m *mockPluginInstallUsecase) UninstallPlugin(context.Context, string) error {
	return nil
}

func (m *mockPluginInstallUsecase) getInstallPluginToTenantCalls() []installPluginToTenantCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]installPluginToTenantCall(nil), m.installPluginToTenantCalls...)
}

// mockPluginAggregationUsecase returns configurable PluginAggregation for testing.
type mockPluginAggregationUsecase struct {
	aggregation *PluginAggregation
}

func (m *mockPluginAggregationUsecase) GetPluginAggregation(ctx context.Context, pluginUniqueIdentifier string) (*PluginAggregation, error) {
	if m.aggregation != nil {
		return m.aggregation, nil
	}
	return &PluginAggregation{
		PluginUniqueIdentifier: pluginUniqueIdentifier,
		Source:                 "marketplace",
		Installations:          []*Installation{},
	}, nil
}

func (m *mockPluginAggregationUsecase) ListPluginAggregations(context.Context, *string, *string, int, int) ([]*PluginAggregation, int, error) {
	return nil, 0, nil
}
func (m *mockPluginAggregationUsecase) ListPluginTypes(context.Context, *string, *string, int, int) ([]*PluginType, int, error) {
	return nil, 0, nil
}
func (m *mockPluginAggregationUsecase) GetPluginType(context.Context, string) (*PluginType, error) {
	return nil, nil
}
func (m *mockPluginAggregationUsecase) Start(context.Context) error { return nil }
func (m *mockPluginAggregationUsecase) Stop(context.Context) error  { return nil }

func TestPluginGlobalReferenceUsecase_GetOrCreate(t *testing.T) {
	repo := NewPluginGlobalReferenceRepository(prepareEntClient(t))
	usecase := NewPluginGlobalReferenceUsecase(repo, nil, nil)

	// idempotent
	reference, err := usecase.GetOrCreate(context.Background(), "test")
	assert.NoError(t, err)
	reference2, err := usecase.GetOrCreate(context.Background(), "test")
	assert.NoError(t, err)
	assert.Equal(t, reference.PluginUniqueIdentifier, reference2.PluginUniqueIdentifier)
	assert.Equal(t, reference.GlobalTenantId, reference2.GlobalTenantId)

	_, err = usecase.Get(context.Background(), "test2")
	assert.True(t, data.IsNotFound(err))

	err = usecase.Delete(context.Background(), "test")
	assert.NoError(t, err)
	_, err = usecase.Get(context.Background(), "test")
	assert.True(t, data.IsNotFound(err))
}

func TestPluginGlobalReferenceUsecase_EnsureGlobalReferenced_installsWhenNotOnGlobalTenant(t *testing.T) {
	repo := NewPluginGlobalReferenceRepository(prepareEntClient(t))
	mockInstall := &mockPluginInstallUsecase{}
	mockAggregation := &mockPluginAggregationUsecase{
		aggregation: &PluginAggregation{
			PluginUniqueIdentifier: "langgenius/wikipedia:1.0",
			Source:                 "marketplace",
			Installations:          []*Installation{}, // not installed on global tenant
		},
	}
	usecase := NewPluginGlobalReferenceUsecase(repo, mockInstall, mockAggregation)

	err := usecase.EnsureGlobalReferenced(context.Background(), "langgenius/wikipedia:1.0")
	assert.NoError(t, err)

	calls := mockInstall.getInstallPluginToTenantCalls()
	assert.Len(t, calls, 1, "InstallPluginToTenant should be called once")
	assert.Equal(t, "langgenius/wikipedia:1.0", calls[0].pluginUniqueIdentifier)
	assert.Equal(t, types.PluginSource("marketplace"), calls[0].source)
	assert.NotEmpty(t, calls[0].tenantID, "should install to global tenant id from GetOrCreate")
}

func TestPluginGlobalReferenceUsecase_EnsureGlobalReferenced_skipsInstallWhenAlreadyOnGlobalTenant(t *testing.T) {
	repo := NewPluginGlobalReferenceRepository(prepareEntClient(t))
	// Create reference first to get the global tenant id
	ref, err := repo.GetOrCreate(context.Background(), "langgenius/wikipedia:1.0")
	assert.NoError(t, err)

	mockInstall := &mockPluginInstallUsecase{}
	mockAggregation := &mockPluginAggregationUsecase{
		aggregation: &PluginAggregation{
			PluginUniqueIdentifier: "langgenius/wikipedia:1.0",
			Source:                 "marketplace",
			Installations: []*Installation{
				{TenantId: ref.GlobalTenantId, PluginUniqueIdentifier: "langgenius/wikipedia:1.0"},
			},
		},
	}
	usecase := NewPluginGlobalReferenceUsecase(repo, mockInstall, mockAggregation)

	err = usecase.EnsureGlobalReferenced(context.Background(), "langgenius/wikipedia:1.0")
	assert.NoError(t, err)

	calls := mockInstall.getInstallPluginToTenantCalls()
	assert.Len(t, calls, 0, "InstallPluginToTenant should not be called when already installed on global tenant")
}

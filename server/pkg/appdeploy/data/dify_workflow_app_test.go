package data

import (
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func TestDifyWorkflowAppReaderReadsEmojiMetadata(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	tenantID := uuid.New()
	appID := createWorkflowApp(t, data, tenantID, "emoji", "G", "#E4FBCC")
	reader := newTestDifyWorkflowAppReader(t, data)

	metadata, err := reader.Get(t.Context(), tenantID, appID)

	require.NoError(t, err)
	require.Equal(t, "Finance APP", metadata.Name)
	require.Equal(t, "workflow", metadata.Mode)
	require.Equal(t, "emoji", metadata.IconType)
	require.Equal(t, "G", metadata.Icon)
	require.Equal(t, "#E4FBCC", metadata.IconBackground)
	require.Empty(t, metadata.IconURL)
}

func TestDifyWorkflowAppReaderSignsImageURL(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	tenantID := uuid.New()
	fileID := "11111111-1111-4111-8111-111111111111"
	appID := createWorkflowApp(t, data, tenantID, difyImageIconType, fileID, "")
	reader := newTestDifyWorkflowAppReader(t, data).(*difyWorkflowAppRepo)
	reader.fileURLSigner.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	reader.fileURLSigner.random = strings.NewReader("0123456789abcdef")

	metadata, err := reader.Get(t.Context(), tenantID, appID)

	require.NoError(t, err)
	iconURL, err := url.Parse(metadata.IconURL)
	require.NoError(t, err)
	require.Equal(t, "/files/"+fileID+"/file-preview", iconURL.Path)
	require.Equal(t, "1700000000", iconURL.Query().Get("timestamp"))
	require.Equal(t, "30313233343536373839616263646566", iconURL.Query().Get("nonce"))
	require.NotEmpty(t, iconURL.Query().Get("sign"))
}

func TestDifyWorkflowAppReaderReturnsImageSigningFailure(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	tenantID := uuid.New()
	appID := createWorkflowApp(t, data, tenantID, difyImageIconType, uuid.NewString(), "")
	reader := newTestDifyWorkflowAppReader(t, data).(*difyWorkflowAppRepo)
	reader.fileURLSigner.random = errorReader{}

	_, err := reader.Get(t.Context(), tenantID, appID)

	require.ErrorContains(t, err, "build dify workflow app icon URL")
}

func TestDifyWorkflowAppReaderReportsMissingApp(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	reader := newTestDifyWorkflowAppReader(t, data)

	_, err := reader.Get(t.Context(), uuid.New(), uuid.New())

	require.ErrorIs(t, err, biz.ErrAppNotFound)
}

func newTestDifyWorkflowAppReader(t *testing.T, data *testData) biz.WorkflowAppMetadataRepo {
	t.Helper()
	apps := app.NewDifyAppRepo(data.dify, slog.New(slog.NewTextHandler(io.Discard, nil)))
	reader, err := NewDifyWorkflowAppRepo(apps, DifyPublicFileURLSettings{
		BaseURL:    "https://api.example.com",
		SigningKey: "secret",
	})
	require.NoError(t, err)
	return reader
}

func createWorkflowApp(
	t *testing.T,
	data *testData,
	tenantID uuid.UUID,
	iconType, icon, iconBackground string,
) uuid.UUID {
	t.Helper()
	appID := uuid.New()
	_, err := (*difyent.Client)(data.dify).DifyApp.Create().
		SetID(appID).
		SetTenantID(tenantID).
		SetName("Finance APP").
		SetMode("workflow").
		SetIconType(iconType).
		SetIcon(icon).
		SetIconBackground(iconBackground).
		Save(t.Context())
	require.NoError(t, err)
	return appID
}

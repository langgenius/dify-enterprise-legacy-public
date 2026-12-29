package data

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	difyent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
)

func TestDifyAppSiteReaderReadsTenantScopedSite(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	client := (*difyent.Client)(data.dify)
	tenantID := uuid.New()
	appID := uuid.New()
	_, err := client.DifyApp.Create().
		SetID(appID).
		SetTenantID(tenantID).
		SetName("App").
		SetMode("workflow").
		Save(t.Context())
	require.NoError(t, err)
	_, err = client.DifySite.Create().
		SetAppID(appID).
		SetTitle("Site").
		SetIconType(difyImageIconType).
		SetIcon("11111111-1111-4111-8111-111111111111").
		SetIconBackground("#ffffff").
		SetDescription("Description").
		SetDefaultLanguage("en-US").
		SetCopyright("Copyright").
		SetPrivacyPolicy("Privacy").
		SetCustomDisclaimer("Disclaimer").
		SetCustomizeTokenStrategy("not_allow").
		SetShowWorkflowSteps(true).
		SetUseIconAsAnswerIcon(false).
		Save(t.Context())
	require.NoError(t, err)

	reader, err := NewDifyAppSiteRepo(data.dify, DifyPublicFileURLSettings{
		BaseURL:    "https://api.example.com/base/",
		SigningKey: "secret",
	})
	require.NoError(t, err)
	concrete := reader.(*difyAppSiteRepo)
	concrete.fileURLSigner.now = func() time.Time { return time.Unix(1_700_000_000, 0) }
	concrete.fileURLSigner.random = strings.NewReader("0123456789abcdef")

	site, err := reader.Get(t.Context(), tenantID, appID)

	require.NoError(t, err)
	require.Equal(t, "Site", site.Title)
	require.Equal(t, "Description", site.Description)
	require.Equal(t, "en-US", site.DefaultLanguage)
	require.True(t, site.ShowWorkflowSteps)

	iconURL, err := url.Parse(site.IconURL)
	require.NoError(t, err)
	require.Equal(t, "/base/files/11111111-1111-4111-8111-111111111111/file-preview", iconURL.Path)
	require.Equal(t, "1700000000", iconURL.Query().Get("timestamp"))
	require.Equal(t, "30313233343536373839616263646566", iconURL.Query().Get("nonce"))
	payload := "file-preview|11111111-1111-4111-8111-111111111111|1700000000|30313233343536373839616263646566"
	signer := hmac.New(sha256.New, []byte("secret"))
	_, _ = signer.Write([]byte(payload))
	require.Equal(t, base64.URLEncoding.EncodeToString(signer.Sum(nil)), iconURL.Query().Get("sign"))
}

func TestDifyAppSiteReaderRejectsAppOutsideTenant(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	client := (*difyent.Client)(data.dify)
	appID := uuid.New()
	_, err := client.DifyApp.Create().
		SetID(appID).
		SetTenantID(uuid.New()).
		SetName("App").
		SetMode("workflow").
		Save(t.Context())
	require.NoError(t, err)
	reader := newTestDifyAppSiteReader(t, data)

	_, err = reader.Get(t.Context(), uuid.New(), appID)

	require.ErrorIs(t, err, biz.ErrAppNotFound)
}

func TestDifyAppSiteReaderReportsMissingSite(t *testing.T) {
	data, _ := newTestData(t)
	createDifyAppSiteTables(t, data.sqlDB)
	client := (*difyent.Client)(data.dify)
	tenantID := uuid.New()
	appID := uuid.New()
	_, err := client.DifyApp.Create().
		SetID(appID).
		SetTenantID(tenantID).
		SetName("App").
		SetMode("workflow").
		Save(t.Context())
	require.NoError(t, err)
	reader := newTestDifyAppSiteReader(t, data)

	_, err = reader.Get(t.Context(), tenantID, appID)

	require.ErrorIs(t, err, biz.ErrAppSiteNotFound)
}

func TestNewDifyAppSiteRepoRejectsInvalidSettings(t *testing.T) {
	data, _ := newTestData(t)
	tests := []struct {
		name     string
		settings DifyPublicFileURLSettings
	}{
		{name: "empty URL", settings: DifyPublicFileURLSettings{SigningKey: "secret"}},
		{name: "relative URL", settings: DifyPublicFileURLSettings{BaseURL: "/api", SigningKey: "secret"}},
		{name: "unsupported scheme", settings: DifyPublicFileURLSettings{BaseURL: "ftp://example.com", SigningKey: "secret"}},
		{name: "empty signing key", settings: DifyPublicFileURLSettings{BaseURL: "https://api.example.com"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewDifyAppSiteRepo(data.dify, test.settings)
			require.Error(t, err)
		})
	}
	_, err := NewDifyAppSiteRepo(nil, DifyPublicFileURLSettings{
		BaseURL:    "https://api.example.com",
		SigningKey: "secret",
	})
	require.Error(t, err)
}

func TestDifyPublicFileURLSignerSkipsEmoji(t *testing.T) {
	signer := newTestDifyPublicFileURLSigner(t)
	signer.random = errorReader{}

	iconURL, err := signer.iconURL("emoji", "🤖")

	require.NoError(t, err)
	require.Empty(t, iconURL)
}

func TestDifyPublicFileURLSignerReturnsImageSigningFailure(t *testing.T) {
	signer := newTestDifyPublicFileURLSigner(t)
	signer.random = errorReader{}

	_, err := signer.iconURL(difyImageIconType, "file-id")

	require.ErrorContains(t, err, "generate nonce")
}

func newTestDifyAppSiteReader(t *testing.T, data *testData) biz.AppSiteRepo {
	t.Helper()
	reader, err := NewDifyAppSiteRepo(data.dify, DifyPublicFileURLSettings{
		BaseURL:    "https://api.example.com",
		SigningKey: "secret",
	})
	require.NoError(t, err)
	return reader
}

func newTestDifyPublicFileURLSigner(t *testing.T) *difyPublicFileURLSigner {
	t.Helper()
	signer, err := newDifyPublicFileURLSigner(DifyPublicFileURLSettings{
		BaseURL:    "https://api.example.com",
		SigningKey: "secret",
	})
	require.NoError(t, err)
	return signer
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) {
	return 0, errors.New("random source unavailable")
}

func createDifyAppSiteTables(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`CREATE TABLE apps (
		id text PRIMARY KEY,
		tenant_id text NOT NULL,
		name text NOT NULL,
		description text DEFAULT '',
		mode text NOT NULL,
		icon_type text,
		icon text,
		icon_background text,
		app_model_config_id text,
		workflow_id text,
		status text DEFAULT 'normal',
		enable_site bool DEFAULT false,
		enable_api bool DEFAULT false,
		api_rpm integer DEFAULT 0,
		api_rph integer DEFAULT 0,
		is_demo bool DEFAULT false,
		is_public bool DEFAULT false,
		is_universal bool DEFAULT false,
		tracing text,
		max_active_requests integer,
		created_by text,
		created_at datetime,
		updated_by text,
		updated_at datetime,
		use_icon_as_answer_icon bool DEFAULT false
	)`)
	require.NoError(t, err)
	_, err = db.Exec(`CREATE TABLE sites (
		id text PRIMARY KEY,
		app_id text NOT NULL,
		title text NOT NULL,
		icon_type text,
		icon text,
		icon_background text,
		description text,
		default_language text NOT NULL,
		chat_color_theme text,
		chat_color_theme_inverted bool DEFAULT false,
		copyright text,
		privacy_policy text,
		show_workflow_steps bool DEFAULT true,
		use_icon_as_answer_icon bool DEFAULT false,
		custom_disclaimer text DEFAULT '',
		customize_domain text,
		customize_token_strategy text NOT NULL,
		prompt_public bool DEFAULT false,
		status text DEFAULT 'normal',
		created_by text,
		created_at datetime,
		updated_by text,
		updated_at datetime,
		code text
	)`)
	require.NoError(t, err)
}

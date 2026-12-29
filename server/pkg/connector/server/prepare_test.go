package server

import (
	"archive/zip"
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/selector"
	"github.com/langgenius/dify-plugin-daemon/pkg/plugin_packager/decoder"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func TestBuildStageSkipped(t *testing.T) {
	assert.True(t, builderStrategies[plugincrdv1.BuilderNone].skipBuild)
	assert.False(t, builderStrategies[plugincrdv1.BuilderKaniko].skipBuild)
	assert.False(t, builderStrategies[plugincrdv1.BuilderGithub].skipBuild)
}

// ContextTar, gen and ossTool are all nil here: reaching the upload path
// would panic, so a passing test proves the none builder returns early.
func TestStageBuildContextSkipsUploadForNoneBuilder(t *testing.T) {
	req := &buildHandlerReq{Plg: testPlg(t)}
	meta := selector.RunnerMeta{Builder: plugincrdv1.BuilderNone, Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	plg, gotMeta, err := stageBuildContext(req, meta, testConf())
	require.NoError(t, err)
	assert.Same(t, req.Plg, plg)
	assert.Equal(t, meta, gotMeta)
}

func TestStageBuildContextUnknownBuilder(t *testing.T) {
	req := &buildHandlerReq{Plg: testPlg(t)}
	meta := selector.RunnerMeta{Builder: "kanikoo", Runnner: plugincrdv1.RunnerK8s, Replica: 1}
	_, _, err := stageBuildContext(req, meta, testConf())
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown builder "kanikoo"`)
}

func TestLaunchRouteRequiresAuth(t *testing.T) {
	engine := newConnectorEngine(&config.Bootstrap{
		Server: &config.Server{ApiKey: "secret"},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/launch", nil)
	resp := httptest.NewRecorder()

	engine.ServeHTTP(resp, req)

	assert.Equal(t, http.StatusUnauthorized, resp.Code)
}

func TestLaunchRateLimitAppliesAfterAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST(
		"/v1/launch",
		auth(&config.Server{ApiKey: "secret"}),
		launchRateLimitMiddleware(newLaunchRateLimiter(rate.Every(time.Hour), 1)),
		func(c *gin.Context) { c.Status(http.StatusOK) },
	)

	req := httptest.NewRequest(http.MethodPost, "/v1/launch", nil)
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusUnauthorized, resp.Code)

	req = httptest.NewRequest(http.MethodPost, "/v1/launch", nil)
	req.Header.Set("Authorization", "secret")
	resp = httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusOK, resp.Code)

	req = httptest.NewRequest(http.MethodPost, "/v1/launch", nil)
	req.Header.Set("Authorization", "secret")
	resp = httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	assert.Equal(t, http.StatusTooManyRequests, resp.Code)
}

func TestLaunchRateLimiterConfigDefaultsWhenUnset(t *testing.T) {
	limiter := newConfiguredLaunchRateLimiter(&config.Server{})

	require.NotNil(t, limiter)
	assert.Equal(t, launchRateLimitBurst, limiter.burst)
	assert.True(t, limiter.allow("192.0.2.1", time.Now()))
}

func TestLaunchRateLimiterConfigCanDisable(t *testing.T) {
	disabled := int32(0)

	limiter := newConfiguredLaunchRateLimiter(&config.Server{
		LaunchRateLimitPerMinute: &disabled,
	})

	require.Nil(t, limiter)
}

func TestLaunchRateLimiterConfigOverridesBurst(t *testing.T) {
	perMinute := int32(60)
	burst := int32(1)
	limiter := newConfiguredLaunchRateLimiter(&config.Server{
		LaunchRateLimitPerMinute: &perMinute,
		LaunchRateLimitBurst:     &burst,
	})

	require.NotNil(t, limiter)
	assert.Equal(t, 1, limiter.burst)
	now := time.Now()
	assert.True(t, limiter.allow("192.0.2.1", now))
	assert.False(t, limiter.allow("192.0.2.1", now))
}

func TestBuildRequestCheckValidatesChecksum(t *testing.T) {
	contentType, body := buildPluginMultipart(t, "requests==2.32.0", "badchecksum")
	c := multipartContext(t, contentType, body)

	_, err := buildRequestCheck(c, &config.Builder{MaxDockerContextSize: 1024 * 1024})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksum mismatch")
}

func TestBuildRequestCheckRejectsURLRequirement(t *testing.T) {
	contentType, body := buildPluginMultipart(t, "evilpkg @ https://example.com/evil.tar.gz", "")
	c := multipartContext(t, contentType, body)

	_, err := buildRequestCheck(c, &config.Builder{MaxDockerContextSize: 1024 * 1024})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported requirement")
}

func TestBuildRequestCheckRejectsLocalRequirement(t *testing.T) {
	contentType, body := buildPluginMultipart(t, "./dist/evil.whl", "")
	c := multipartContext(t, contentType, body)

	_, err := buildRequestCheck(c, &config.Builder{MaxDockerContextSize: 1024 * 1024})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported requirement")
}

func TestBuildRequestCheckRejectsPyprojectURLDependency(t *testing.T) {
	contentType, body := buildPluginMultipartWithFiles(t, map[string]string{
		"requirements.txt": "requests==2.32.0\n",
		"pyproject.toml": `[project]
name = "requests"
version = "0.0.1"
dependencies = ["evilpkg @ https://example.com/evil.tar.gz"]
`,
	}, "")
	c := multipartContext(t, contentType, body)

	_, err := buildRequestCheck(c, &config.Builder{MaxDockerContextSize: 1024 * 1024})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported pyproject dependency source")
}

func TestBuildRequestCheckAcceptsPytestPythonPath(t *testing.T) {
	contentType, body := buildPluginMultipartWithFiles(t, map[string]string{
		"pyproject.toml": `[project]
name = "gemini"
version = "0.1.0"
dependencies = [
    "dify-plugin>=0.10.0",
    "google-genai>=2.5.0",
]

[dependency-groups]
dev = [
    "pytest>=9.0.3",
]

[tool.pytest.ini_options]
testpaths = ["models/tests/"]
pythonpath = ["."]
`,
	}, "")
	c := multipartContext(t, contentType, body)

	req, err := buildRequestCheck(c, &config.Builder{MaxDockerContextSize: 1024 * 1024})

	require.Nil(t, err)
	assert.Equal(t, "langgenius/requests:0.0.1@"+req.Plg.Checksum, req.Plg.PluginUniqueIdentifier)
}

func TestBuildRequestCheckAcceptsPinnedRequirement(t *testing.T) {
	contentType, body := buildPluginMultipart(t, "requests==2.32.0", "")
	c := multipartContext(t, contentType, body)

	req, err := buildRequestCheck(c, &config.Builder{MaxDockerContextSize: 1024 * 1024})

	require.Nil(t, err)
	assert.Equal(t, "langgenius/requests:0.0.1@"+req.Plg.Checksum, req.Plg.PluginUniqueIdentifier)
}

func buildPluginMultipart(t *testing.T, requirements string, checksumOverride string) (string, *bytes.Buffer) {
	t.Helper()
	return buildPluginMultipartWithFiles(t, map[string]string{
		"requirements.txt": requirements + "\n",
	}, checksumOverride)
}

func buildPluginMultipartWithFiles(t *testing.T, files map[string]string, checksumOverride string) (string, *bytes.Buffer) {
	t.Helper()

	var pkg bytes.Buffer
	zw := zip.NewWriter(&pkg)
	mf, err := zw.Create("manifest.yaml")
	require.NoError(t, err)
	_, err = fmt.Fprintln(mf, "version: 0.0.1")
	require.NoError(t, err)
	for name, content := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	pluginDecoder, err := decoder.NewZipPluginDecoder(pkg.Bytes())
	require.NoError(t, err)
	checksum, err := pluginDecoder.Checksum()
	require.NoError(t, err)
	if checksumOverride != "" {
		checksum = checksumOverride
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	require.NoError(t, mw.WriteField("verified", "true"))
	require.NoError(t, mw.WriteField("metadata", fmt.Sprintf(`{"plugin_unique_identifier":"langgenius/requests:0.0.1@%s"}`, checksum)))
	fw, err := mw.CreateFormFile("context", fmt.Sprintf("langgenius@requests@0.0.1@%s.difypkg", checksum))
	require.NoError(t, err)
	_, err = fw.Write(pkg.Bytes())
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	return mw.FormDataContentType(), &body
}

func multipartContext(t *testing.T, contentType string, body *bytes.Buffer) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(http.MethodPost, "/v1/launch", bytes.NewReader(body.Bytes()))
	req.Header.Set("Content-Type", contentType)
	c.Request = req
	return c
}

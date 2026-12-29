package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	kratoserr "github.com/go-kratos/kratos/v3/errors"
	config "github.com/langgenius/dify-enterprise/pkg/apis/connector-conf/v1"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/connector/errors"
	"github.com/langgenius/dify-enterprise/pkg/connector/selector"
	"github.com/langgenius/dify-enterprise/pkg/plugin"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/util/random"
	"github.com/langgenius/dify-plugin-daemon/pkg/plugin_packager/decoder"
	"github.com/pelletier/go-toml/v2"
	kerr "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const buildFilePrefix = "connector_build_caches"

func StreamMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Content-Type", "text/event-stream")
		c.Writer.Header().Set("Cache-Control", "no-cache")
		c.Writer.Header().Set("Connection", "keep-alive")
		c.Writer.Header().Set("Transfer-Encoding", "chunked")
		c.Next()
	}
}

func launchHandler(conf *config.Bootstrap) gin.HandlerFunc {
	return func(c *gin.Context) {
		// since the watcher callbacks are blocking, we need a buffer to avoid blocking the entire watcher
		lch := make(chan LaunchResponse, 256)
		go func() {
			err := launch(c, conf, lch)
			if err != nil {
				slog.Error("failed to launch the plugin", "error", err)
			}
		}()

		c.Stream(func(w io.Writer) bool {
			resp, ok := <-lch
			if !ok {
				return false
			}
			slog.Info("launch response", "stage", resp.Stage, "obj", resp.Obj, "state", resp.State, "message", resp.Message)
			c.SSEvent("message", resp)
			return true
		})
	}
}

func launch(c *gin.Context, conf *config.Bootstrap, lch chan LaunchResponse) error {
	defer close(lch)

	plg, runnerMeta, err := prepare(c, conf)
	if err != nil {
		sendLaunchResponse(lch, LaunchStageStart, "", LaunchStateFailed, err.Error())
		return err
	}
	logLaunchAudit(c, "accepted", plg, runnerMeta, nil)

	drInstanceName, err := installDRInstance(c.Request.Context(), plg, conf, lch)
	if err != nil {
		logLaunchAudit(c, "failed", plg, runnerMeta, err)
		return err
	}

	dp, err := prepareLaunchCRD(c.Request.Context(), plg, runnerMeta, conf, drInstanceName, lch)
	if err != nil {
		logLaunchAudit(c, "failed", plg, runnerMeta, err)
		return err
	}

	sendLaunchResponse(lch, LaunchStageStart, "", LaunchStateSuccess, "")

	if err := createLaunchCR(c, conf, dp, lch); err != nil {
		logLaunchAudit(c, "failed", plg, runnerMeta, err)
		return err
	}

	if err := watchLaunch(c, conf, dp, drInstanceName, lch); err != nil {
		logLaunchAudit(c, "failed", plg, runnerMeta, err)
		return err
	}
	logLaunchAudit(c, "succeeded", plg, runnerMeta, nil)
	return nil
}

func logLaunchAudit(c *gin.Context, action string, plg *plugin.PluginPackageDescripter, runnerMeta selector.RunnerMeta, err error) {
	attrs := []any{
		"action", action,
		"client_ip", c.ClientIP(),
		"path", c.Request.URL.Path,
		"builder", runnerMeta.Builder,
		"runner", runnerMeta.Runnner,
	}
	if plg != nil {
		attrs = append(attrs,
			"plugin_id", plg.ID,
			"plugin_unique_identifier", plg.PluginUniqueIdentifier,
			"plugin_vendor", plg.Vendor,
			"plugin_name", plg.Name,
			"plugin_version", plg.Version,
			"checksum", plg.Checksum,
		)
	}
	if err != nil {
		attrs = append(attrs, "error", err)
		slog.Warn("plugin launch audit", attrs...)
		return
	}
	slog.Info("plugin launch audit", attrs...)
}

func prepareLaunchCRD(ctx context.Context, plg *plugin.PluginPackageDescripter, runnerMeta selector.RunnerMeta, conf *config.Bootstrap, drInstanceName string, lch chan LaunchResponse) (*plugincrdv1.DifyPlugin, error) {
	dp, err := generateCRD(ctx, plg, runnerMeta, conf, drInstanceName)
	if err != nil {
		sendLaunchResponse(lch, LaunchStageStart, plg.Name, LaunchStateFailed, err.Error())
		return nil, err
	}
	stz := conf.GetScaleToZero()
	plugincrd.ApplyScaleToZeroDefault(dp, stz.GetEnabled(), int(stz.GetIdleSeconds()))

	syncInitialDRConfig(ctx, drInstanceName, dp)
	return dp, nil
}

func createLaunchCR(c *gin.Context, conf *config.Bootstrap, dp *plugincrdv1.DifyPlugin, lch chan LaunchResponse) error {
	_, err := dpClient.EnterpriseV1().DifyPlugins(conf.Namespace).Create(c, dp, metav1.CreateOptions{})
	if err != nil && !kerr.IsAlreadyExists(err) {
		sendLaunchResponse(lch, LaunchStageRun, "", LaunchStateFailed, err.Error())
		return err
	}
	return nil
}

func sendLaunchResponse(lch chan LaunchResponse, stage LaunchStage, obj string, state LaunchState, message string) {
	TrySendAndLog(lch, LaunchResponse{
		Stage:   stage,
		Obj:     obj,
		State:   state,
		Message: message,
	})
}

func buildRequestCheck(c *gin.Context, conf *config.Builder) (*buildHandlerReq, *kratoserr.Error) {
	form, err := c.MultipartForm()
	if err != nil {
		return nil, errors.ErrInvalidContext.WithCause(err)
	}

	verified := false
	verifiedForm := form.Value["verified"]
	if len(verifiedForm) != 0 {
		if verifiedForm[0] == "true" {
			verified = true
		}
	}
	contextTar := form.File["context"]
	metadataDataJson := form.Value["metadata"]
	var metadata PluginMetadata

	if len(contextTar) == 0 {
		return nil, errors.ErrInvalidContext
	}

	if contextTar[0].Size > int64(conf.MaxDockerContextSize) {
		return nil, errors.ErrContextSizeExceedLimit
	}

	filename := contextTar[0].Filename

	plg, err := plugin.ParseName(filename)
	if err != nil {
		return nil, errors.ErrInvalidContext.WithCause(err)
	}
	if err := validatePluginPackage(contextTar[0], plg.Checksum); err != nil {
		return nil, errors.ErrInvalidContext.WithCause(err)
	}
	if len(metadataDataJson) != 0 {
		err := json.Unmarshal([]byte(metadataDataJson[0]), &metadata)
		if err != nil {
			return nil, errors.ErrInvalidContext.WithCause(err)
		}
		plg.PluginUniqueIdentifier = metadata.PluginUniqueIdentifier
	} else {
		plg.PluginUniqueIdentifier = "unknown"
	}

	return &buildHandlerReq{
		Plg:        plg,
		ContextTar: contextTar[0],
		Verified:   verified,
	}, nil
}

func validatePluginPackage(contextTar *multipart.FileHeader, expectedChecksum string) error {
	reader, err := contextTar.Open()
	if err != nil {
		return err
	}
	defer reader.Close()

	data, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	pluginDecoder, err := decoder.NewZipPluginDecoder(data)
	if err != nil {
		return err
	}
	actualChecksum, err := pluginDecoder.Checksum()
	if err != nil {
		return err
	}
	if !strings.EqualFold(expectedChecksum, actualChecksum) {
		slog.Warn(
			"rejected plugin package checksum mismatch",
			"filename", contextTar.Filename,
			"expected_checksum", expectedChecksum,
			"actual_checksum", actualChecksum,
		)
		return fmt.Errorf("plugin package checksum mismatch")
	}
	return validateRequirements(contextTar.Filename, data)
}

func validateRequirements(filename string, pkg []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if f.Name != "requirements.txt" && f.Name != "pyproject.toml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if f.Name == "requirements.txt" {
			if err := validateRequirementsContent(filename, f.Name, string(data)); err != nil {
				return err
			}
			continue
		}
		if err := validatePyprojectContent(filename, f.Name, string(data)); err != nil {
			return err
		}
	}
	return nil
}

func validateRequirementsContent(filename string, dependencyFile string, content string) error {
	for lineNo, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		withoutComment := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if withoutComment == "" {
			continue
		}
		if isUnsafeRequirement(withoutComment) {
			slog.Warn(
				"rejected plugin dependency source",
				"filename", filename,
				"dependency_file", dependencyFile,
				"line", lineNo+1,
				"reason", "unsupported requirement source",
			)
			return fmt.Errorf("unsupported requirement at line %d: URL, VCS, local path, and pip option dependencies are not allowed", lineNo+1)
		}
	}
	return nil
}

func validatePyprojectContent(filename string, dependencyFile string, content string) error {
	var parsed struct {
		Project struct {
			Dependencies         []string            `toml:"dependencies"`
			OptionalDependencies map[string][]string `toml:"optional-dependencies"`
		} `toml:"project"`
		DependencyGroups map[string][]string `toml:"dependency-groups"`
	}
	if err := toml.Unmarshal([]byte(content), &parsed); err != nil {
		return err
	}

	if err := validatePyprojectDependencyList(filename, dependencyFile, "project.dependencies", parsed.Project.Dependencies); err != nil {
		return err
	}
	for group, dependencies := range parsed.Project.OptionalDependencies {
		if err := validatePyprojectDependencyList(filename, dependencyFile, fmt.Sprintf("project.optional-dependencies.%s", group), dependencies); err != nil {
			return err
		}
	}
	for group, dependencies := range parsed.DependencyGroups {
		if err := validatePyprojectDependencyList(filename, dependencyFile, fmt.Sprintf("dependency-groups.%s", group), dependencies); err != nil {
			return err
		}
	}
	return nil
}

func validatePyprojectDependencyList(filename string, dependencyFile string, field string, dependencies []string) error {
	for i, dependency := range dependencies {
		if isUnsafeRequirement(strings.TrimSpace(dependency)) {
			slog.Warn(
				"rejected plugin dependency source",
				"filename", filename,
				"dependency_file", dependencyFile,
				"field", field,
				"index", i,
				"reason", "unsupported pyproject dependency source",
			)
			return fmt.Errorf("unsupported pyproject dependency source in %s[%d]: URL, VCS, local path, and custom index sources are not allowed", field, i)
		}
	}
	return nil
}

func isUnsafeRequirement(line string) bool {
	lower := strings.ToLower(line)
	if strings.Contains(lower, "://") || strings.Contains(lower, " @ ") || strings.HasPrefix(lower, "git+") ||
		strings.HasPrefix(lower, "hg+") || strings.HasPrefix(lower, "svn+") || strings.HasPrefix(lower, "bzr+") ||
		strings.HasPrefix(lower, "file:") {
		return true
	}
	if strings.HasPrefix(line, "-") || strings.HasPrefix(line, ".") || strings.HasPrefix(line, "/") || strings.HasPrefix(line, "~") ||
		strings.Contains(line, "/") || strings.Contains(line, `\`) {
		return true
	}
	return strings.HasSuffix(lower, ".whl") || strings.HasSuffix(lower, ".tar") || strings.HasSuffix(lower, ".tar.gz") ||
		strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar.bz2") || strings.HasSuffix(lower, ".tar.xz") ||
		strings.HasSuffix(lower, ".zip")
}

func prepare(c *gin.Context, conf *config.Bootstrap) (*plugin.PluginPackageDescripter, selector.RunnerMeta, error) {
	var runnerMeta selector.RunnerMeta
	req, kerr := buildRequestCheck(c, conf.Builder)
	if kerr != nil {
		return nil, runnerMeta, kerr
	}

	runnerMeta, err := selector.SelectBuilderAndRunner(c.Request.Context(), req.Plg, conf)
	if err != nil {
		return nil, runnerMeta, err
	}
	return stageBuildContext(req, runnerMeta, conf)
}

// stageBuildContext uploads the plugin's build context for builders that need it;
// skip-build strategies return immediately without touching storage.
func stageBuildContext(req *buildHandlerReq, runnerMeta selector.RunnerMeta, conf *config.Bootstrap) (*plugin.PluginPackageDescripter, selector.RunnerMeta, error) {
	strategy, ok := builderStrategies[runnerMeta.Builder]
	if !ok {
		return nil, runnerMeta, fmt.Errorf("unknown builder %q selected for plugin %q: must be one of %s", runnerMeta.Builder, req.Plg.DisplayName(), knownBuilders())
	}
	if strategy.skipBuild {
		return req.Plg, runnerMeta, nil
	}

	reader, err := req.ContextTar.Open()
	if err != nil {
		return nil, runnerMeta, err
	}
	defer reader.Close()

	tempName := fmt.Sprintf("%s-%s", req.ContextTar.Filename, random.RandomString(5))
	f, err := os.CreateTemp("/tmp", tempName)
	if err != nil {
		return nil, runnerMeta, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err := io.Copy(f, reader); err != nil {
		return nil, runnerMeta, err
	}
	if err := f.Sync(); err != nil {
		return nil, runnerMeta, err
	}

	_, archiveFile, err := gen.Run(f.Name(), "/tmp/archive/", true)
	if err != nil {
		return nil, runnerMeta, err
	}
	defer os.Remove(archiveFile)
	ctxPath := ctxPath("", conf.Storage.LocalS3.PathPrefix, req.Plg.ID)
	data, err := os.ReadFile(archiveFile)
	if err != nil {
		return nil, runnerMeta, err
	}
	if err := ossTool.Save(ctxPath, data); err != nil {
		return nil, runnerMeta, err
	}
	return req.Plg, runnerMeta, nil
}

package shader

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/bradleyfalzon/ghinstallation/v2"
	"github.com/google/go-github/v63/github"
	"github.com/google/uuid"
	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/factory"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

const (
	defaultCheckTime             = 5 * time.Second
	maxBuildTimeout              = 30 * time.Minute
	githubAppInstallationTimeout = 30 * time.Second
)

type WorkflowStatus string

var (
	runSuccess    WorkflowStatus = "success"
	runFailure    WorkflowStatus = "failure"
	runInProgress WorkflowStatus = "inProgress"
)
var (
	githubWorkflowRunStatusMap = map[string]WorkflowStatus{
		"completed":       runSuccess,
		"action_required": runFailure,
		"cancelled":       runFailure,
		"failure":         runFailure,
		"neutral":         runInProgress,
		"skipped":         runFailure,
		"stale":           runFailure,
		"success":         runSuccess,
		"timed_out":       runFailure,
		"in_progress":     runInProgress,
		"queued":          runInProgress,
		"requested":       runInProgress,
		"waiting":         runInProgress,
		"pending":         runInProgress,
	}
)

type GithubConfig struct {
	App               *plugincrdv1.GithubApp `json:"app,omitempty"`
	GithubAccessToken string                 `json:"githubAccessToken,omitempty"`
	AuthMethod        string                 `json:"authMethod,omitempty"`
	RepoName          string                 `json:"repoName"`
	ActionFilename    string                 `json:"actionFilename"`
	Branch            string                 `json:"branch"`
	OrgName           string                 `json:"orgName"`
	LocalS3           plugincrdv1.S3         `json:"localS3"`
	RemoteS3          plugincrdv1.S3         `json:"remoteS3"`
	CtxPath           string                 `json:"ctxPath"`
	Registry          plugincrdv1.Registry   `json:"registry"`
}

func newGithubClient(conf GithubConfig) (*github.Client, error) {
	method := strings.ToLower(strings.TrimSpace(conf.AuthMethod))
	logger.Info("initializing GitHub client", "method", method, "tokenEmpty", conf.GithubAccessToken == "", "appConfigured", conf.App != nil)
	switch method {
	case "", "auto":
		if conf.GithubAccessToken != "" {
			return newGithubClientWithAccessToken(conf)
		}
		if conf.App != nil && conf.App.AppID > 0 {
			return newGithubClientWithApp(conf)
		}
		return nil, errors.New("either githubAccessToken or app must be provided")
	case "pat", "token", "access-token":
		if conf.GithubAccessToken == "" {
			return nil, errors.New("githubAccessToken is required when authMethod is set to pat")
		}
		return newGithubClientWithAccessToken(conf)
	case "app", "github-app", "github_app":
		return newGithubClientWithApp(conf)
	default:
		return nil, fmt.Errorf("unsupported github auth method %q, valid values are pat, app, auto", conf.AuthMethod)
	}
}

func newGithubClientWithApp(conf GithubConfig) (*github.Client, error) {
	if conf.App == nil || conf.App.AppID <= 0 {
		return nil, errors.New("github app configuration is required")
	}

	appID, installationID := conf.App.AppID, conf.App.InstallationID
	privateKeyPath, err := validateGithubAppConfig(conf.App)
	if err != nil {
		return nil, err
	}

	if installationID == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), githubAppInstallationTimeout)
		defer cancel()

		installationID, err = resolveInstallationID(ctx, appID, privateKeyPath, conf)
		if err != nil {
			return nil, err
		}
	}

	base := http.DefaultTransport

	tr, err := ghinstallation.NewKeyFromFile(base, appID, installationID, privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize github app transport: %w", err)
	}

	return github.NewClient(&http.Client{Transport: tr}), nil
}

func newGithubClientWithAccessToken(conf GithubConfig) (*github.Client, error) {
	return github.NewClient(nil).WithAuthToken(conf.GithubAccessToken), nil
}

func validateGithubAppConfig(app *plugincrdv1.GithubApp) (string, error) {
	if app.AppID <= 0 {
		return "", fmt.Errorf("github app id must be a positive integer, got %d", app.AppID)
	}

	privateKeyPath := strings.TrimSpace(app.PrivateKeyFile)
	if privateKeyPath == "" {
		return "", errors.New("github app private key file path is required")
	}

	privateKeyPath = filepath.Clean(privateKeyPath)

	info, err := os.Stat(privateKeyPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("github app private key file %q does not exist", privateKeyPath)
		}
		return "", fmt.Errorf("unable to stat github app private key file %q: %w", privateKeyPath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("github app private key file %q is a directory", privateKeyPath)
	}

	if err := validatePrivateKeyFile(privateKeyPath); err != nil {
		return "", err
	}

	return privateKeyPath, nil
}

func validatePrivateKeyFile(privateKeyPath string) error {
	data, err := os.ReadFile(privateKeyPath)
	if err != nil {
		return fmt.Errorf("unable to read github app private key file %q: %w", privateKeyPath, err)
	}
	defer func() {
		for i := range data {
			data[i] = 0
		}
	}()

	block, _ := pem.Decode(data)
	if block == nil {
		return fmt.Errorf("github app private key file %q does not contain a PEM block", privateKeyPath)
	}
	if !strings.Contains(block.Type, "PRIVATE KEY") {
		return fmt.Errorf("github app private key file %q contains unsupported PEM block type %q", privateKeyPath, block.Type)
	}

	return nil
}

func resolveInstallationID(ctx context.Context, appID int64, privateKeyPath string, conf GithubConfig) (int64, error) {
	appsTransport, err := ghinstallation.NewAppsTransportKeyFromFile(http.DefaultTransport, appID, privateKeyPath)
	if err != nil {
		return 0, fmt.Errorf("failed to initialize github apps transport: %w", err)
	}

	client := github.NewClient(&http.Client{Transport: appsTransport})

	owner := strings.TrimSpace(conf.OrgName)
	if owner == "" {
		return 0, errors.New("orgName is required to resolve github app installation id")
	}

	if repo := strings.TrimSpace(conf.RepoName); repo != "" {
		installation, resp, err := client.Apps.FindRepositoryInstallation(ctx, owner, repo)
		if err == nil && installation != nil && installation.ID != nil {
			return installation.GetID(), nil
		}
		if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
			return 0, fmt.Errorf("failed to resolve repository installation id: %w", err)
		}
	}

	installation, _, err := client.Apps.FindOrganizationInstallation(ctx, owner)
	if err != nil {
		return 0, fmt.Errorf("failed to resolve organization installation id: %w", err)
	}
	if installation == nil || installation.ID == nil {
		return 0, errors.New("github app installation id not found for organization")
	}
	return installation.GetID(), nil
}

func runGithubAction(conf GithubConfig) error {
	var err error
	ctx, cancel := context.WithTimeout(context.Background(), maxBuildTimeout)
	defer cancel()

	// Create temporary file for tar
	tmpFile, err := os.CreateTemp("", "dify-plugin-*.tar")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpFilePath := tmpFile.Name()
	tmpFile.Close()

	// Ensure cleanup of temporary file
	defer func() {
		if removeErr := os.Remove(tmpFilePath); removeErr != nil && !os.IsNotExist(removeErr) {
			logger.Warn("failed to remove temp file", "path", tmpFilePath, "error", removeErr)
		}
	}()

	logger.Info("initializing GitHub Actions build", "org", conf.OrgName, "repo", conf.RepoName)

	githubClient, err := newGithubClient(conf)
	if err != nil {
		return err
	}

	var owner string
	method := strings.ToLower(strings.TrimSpace(conf.AuthMethod))
	if method == "" || method == "auto" {
		if conf.GithubAccessToken != "" {
			method = "pat"
		} else {
			method = "app"
		}
	}

	if conf.OrgName != "" {
		owner = conf.OrgName
	} else if method == "pat" || method == "token" || method == "access-token" {
		// Only try to get user info for personal access tokens
		user, _, err := githubClient.Users.Get(ctx, "")
		if err != nil {
			return fmt.Errorf("failed to get GitHub user: %w", err)
		}
		if user == nil || user.Login == nil {
			return errors.New("github user login not available")
		}
		owner = user.GetLogin()
	} else if method == "app" || method == "github-app" || method == "github_app" {
		// GitHub App authentication without org name - this is not supported
		return errors.New("orgName is required when using GitHub App authentication")
	} else {
		return fmt.Errorf("unsupported github auth method %q calculated during build", method)
	}

	logger.Info("setting up S3 connections")

	// Check if local and remote S3 configurations are the same
	sameS3Config := areS3ConfigsEqual(conf.LocalS3, conf.RemoteS3)
	if sameS3Config {
		logger.Info("local and remote S3 configurations are identical, will skip data transfer")
	}

	// Anonymous function to build S3 configuration based on endpoint
	buildS3Config := func(s3Conf plugincrdv1.S3) *oss.S3 {
		config := &oss.S3{
			AccessKey:    s3Conf.AccessKey,
			SecretKey:    s3Conf.SecretKey,
			Region:       s3Conf.Region,
			Bucket:       s3Conf.Bucket,
			UseIamRole:   s3Conf.UseIamRole,
			UseAws:       s3Conf.UseAws,
			UsePathStyle: true,
		}
		return config
	}

	// Initialize remote S3
	s3Tool, err := factory.Load("s3", oss.OSSArgs{
		S3: buildS3Config(conf.RemoteS3),
	})
	if err != nil {
		return fmt.Errorf("failed to initialize remote S3: %w", err)
	}

	// Initialize local S3
	localS3Tool, err := factory.Load("s3", oss.OSSArgs{
		S3: buildS3Config(conf.LocalS3),
	})
	if err != nil {
		return fmt.Errorf("failed to initialize local S3: %w", err)
	}

	var s3ContextPath string

	if sameS3Config {
		// Same S3 configuration, skip download/upload
		logger.Info("using existing S3 path directly", "path", conf.CtxPath)

		// Extract bucket and key from path for GitHub Actions
		bucketName, objectKey := parseBucketAndObj(conf.CtxPath)
		s3ContextPath = fmt.Sprintf("%s/%s", bucketName, objectKey)
	} else {
		// Different S3 configurations, need to transfer data
		logger.Info("downloading build context", "endpoint", conf.LocalS3.Endpoint, "path", conf.CtxPath)
		// Extract bucket and key from path
		_, objectKey := parseBucketAndObj(conf.CtxPath)
		//		fullKey := fmt.Sprintf("%s/%s", bucketName, objectKey)
		// Download from local S3

		data, err := localS3Tool.Load(objectKey)
		if err != nil {
			return fmt.Errorf("failed to download build context: %w", err)
		}

		// Write to temp file and calculate MD5
		err = os.WriteFile(tmpFilePath, data, 0644)
		if err != nil {
			return fmt.Errorf("failed to write temp file: %w", err)
		}

		// Calculate MD5 hash
		hash := md5.Sum(data)
		md5Sum := hex.EncodeToString(hash[:])

		bucket := conf.RemoteS3.Bucket
		filename := fmt.Sprintf("%s.tar", md5Sum)
		s3ContextPath = fmt.Sprintf("%s/%s", bucket, filename)

		logger.Info("uploading build context to remote S3", "path", s3ContextPath)
		// Read file for upload
		uploadData, err := os.ReadFile(tmpFilePath)
		if err != nil {
			return fmt.Errorf("failed to read temp file for upload: %w", err)
		}

		// Upload to remote S3
		err = s3Tool.Save(s3ContextPath, uploadData)
		if err != nil {
			return fmt.Errorf("failed to upload build context to remote S3: %w", err)
		}
	}

	// Track if we should cleanup S3 artifact
	var buildSuccessful bool
	defer func() {
		if !buildSuccessful && !sameS3Config {
			logger.Info("cleaning up S3 artifact", "path", s3ContextPath)
			// Note: Implement S3 delete if needed
		}
	}()

	runsName := uuid.New().String()

	fullImageName := path.Join(conf.Registry.ImagePrefix, conf.Registry.ImageName)
	imageNameWithTag := fmt.Sprintf("%s:%s", fullImageName, conf.Registry.ImageTag)

	logger.Info("triggering GitHub Actions workflow", "workflow", conf.ActionFilename, "runID", runsName)
	dispatchReq := github.CreateWorkflowDispatchEventRequest{
		Ref: conf.Branch,
		Inputs: map[string]any{
			"name":            runsName,
			"s3_context_path": s3ContextPath,
			"image_name":      conf.Registry.ImageName,
			"image_with_tag":  imageNameWithTag,
		},
	}
	logger.Info("dispatch payload", "owner", owner, "repo", conf.RepoName, "ref", conf.Branch, "inputs", dispatchReq.Inputs)
	dispatchedAt := time.Now()
	resp, err := githubClient.Actions.CreateWorkflowDispatchEventByFileName(ctx, owner, conf.RepoName, conf.ActionFilename, dispatchReq)
	if err != nil {
		logger.Error("failed to trigger workflow", "workflow", conf.ActionFilename, "owner", owner, "repo", conf.RepoName, "ref", conf.Branch, "error", err)
		return fmt.Errorf("failed to trigger GitHub Actions workflow: %w", err)
	}
	if resp != nil {
		logger.Info("workflow dispatch accepted", "statusCode", resp.StatusCode, "status", resp.Status)
	}

	expectedTitle := fmt.Sprintf("trigger-%s", runsName)
	runID, err := discoverWorkflowRun(ctx, githubClient.Actions.ListWorkflowRunsByFileName,
		owner, conf.RepoName, conf.ActionFilename, conf.Branch, expectedTitle, dispatchedAt,
		2*time.Minute, defaultCheckTime)
	if err != nil {
		return err
	}
	workflowRunID := &runID
	ticker := time.NewTicker(defaultCheckTime)
	defer ticker.Stop()

	logger.Info("monitoring workflow run", "id", *workflowRunID)
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("build timeout exceeded: %w", ctx.Err())
		case t := <-ticker.C:
			w, _, err := githubClient.Actions.GetWorkflowRunByID(ctx, owner, conf.RepoName, *workflowRunID)
			if err != nil {
				return fmt.Errorf("failed to get workflow run status: %w", err)
			}
			if w.Status == nil {
				return errors.New("workflow run status is nil")
			}

			// Log current status
			status := *w.Status
			var conclusion string
			if w.Conclusion != nil {
				conclusion = *w.Conclusion
			}

			if conclusion != "" {
				logger.Info("workflow status", "status", status, "conclusion", conclusion)
				if conclusion == "failure" || conclusion == "cancelled" || conclusion == "timed_out" {
					return fmt.Errorf("workflow failed with conclusion: %s", conclusion)
				}

				if status == "completed" {
					if conclusion != "success" {
						return fmt.Errorf("workflow failed with conclusion: %q", conclusion)
					}

					logger.Info("build completed successfully", "runID", runsName, "image", imageNameWithTag)
					buildSuccessful = true
					return nil
				}
			}

			sts, ok := githubWorkflowRunStatusMap[status]
			if !ok {
				logger.Warn("unknown workflow status, treating as in progress", "status", status)
				sts = runInProgress
			}

			if sts == runFailure {
				return fmt.Errorf("workflow failed with status: %s", status)
			}
			if sts == runSuccess {
				logger.Info("build completed successfully", "runID", runsName, "image", imageNameWithTag)
				buildSuccessful = true
				return nil
			}
			if sts == runInProgress {
				logger.Info("build in progress", "time", t.Format("15:04:05"), "status", status)
			}
		}
	}
}

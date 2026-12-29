package apprunner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/app-runner-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

func AbsolutizeConfigPaths(bc *conf.Bootstrap, configPath string) error {
	if bc == nil || bc.Server == nil || bc.Server.Advanced == nil || bc.Server.Advanced.Graphon == nil {
		return nil
	}

	graphon := bc.Server.Advanced.Graphon
	baseDir, err := configBaseDir(configPath)
	if err != nil {
		return err
	}
	graphon.PythonBin = resolveConfigPath(baseDir, graphon.PythonBin)
	graphon.ScriptPath = resolveConfigPath(baseDir, graphon.ScriptPath)
	graphon.SourceDir = resolveConfigPath(baseDir, graphon.SourceDir)
	graphon.SlimBinary = resolveConfigPath(baseDir, graphon.SlimBinary)
	graphon.SlimPluginDir = resolveConfigPath(baseDir, graphon.SlimPluginDir)
	return nil
}

func resolveConfigPath(baseDir, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Clean(filepath.Join(baseDir, path))
}

func configBaseDir(configPath string) (string, error) {
	absolutePath, err := filepath.Abs(filepath.Clean(configPath))
	if err != nil {
		return "", fmt.Errorf("resolve config path: %w", err)
	}
	info, err := os.Stat(absolutePath)
	if err == nil && info.IsDir() {
		return absolutePath, nil
	}
	return filepath.Dir(absolutePath), nil
}

func AppDeployClientConfig(cfg *conf.Server) (enterpriseclient.AppDeployConfig, error) {
	configToken := strings.TrimSpace(cfg.GetControlPlane().GetJoinToken())
	envToken, envTokenSet := os.LookupEnv(appRunnerControlJoinTokenEnv)
	tokenFile, tokenFileSet := os.LookupEnv(appRunnerControlJoinTokenFileEnv)
	if configuredTokenSources(configToken != "", envTokenSet, tokenFileSet) != 1 {
		return enterpriseclient.AppDeployConfig{}, errors.New("exactly one join token source is required")
	}

	clientConfig := enterpriseclient.AppDeployConfig{
		Endpoint: cfg.GetControlPlane().GetGrpcEndpoint(),
	}
	switch {
	case configToken != "":
		clientConfig.JoinToken = configToken
	case envTokenSet:
		clientConfig.JoinToken = strings.TrimSpace(envToken)
		if clientConfig.JoinToken == "" {
			return enterpriseclient.AppDeployConfig{}, errors.New("join token is empty")
		}
	case tokenFileSet:
		clientConfig.JoinTokenFile = strings.TrimSpace(tokenFile)
		if clientConfig.JoinTokenFile == "" {
			return enterpriseclient.AppDeployConfig{}, errors.New("join token file path is empty")
		}
	}
	return clientConfig, nil
}

func configuredTokenSources(values ...bool) int {
	var count int
	for _, value := range values {
		if value {
			count++
		}
	}
	return count
}

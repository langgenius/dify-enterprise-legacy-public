//go:build !action

/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"

	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	// +kubebuilder:scaffold:imports
)

// ControllerTestSuite provides a shared base for all controller tests
type ControllerTestSuite struct {
	suite.Suite
	ctx       context.Context
	testEnv   *envtest.Environment
	cfg       *rest.Config
	k8sClient client.Client
}

var (
	// Shared test environment to avoid multiple setups
	sharedTestEnv   *envtest.Environment
	sharedCfg       *rest.Config
	sharedK8sClient client.Client
	sharedCtx       context.Context
	setupOnce       sync.Once
	teardownOnce    sync.Once
)

// SetupSuite sets up the shared test environment
func (suite *ControllerTestSuite) SetupSuite() {
	setupOnce.Do(func() {
		logf.SetLogger(zap.New(zap.WriteTo(os.Stdout), zap.UseDevMode(true)))

		sharedCtx = context.Background()

		err := plugincrdv1.AddToScheme(scheme.Scheme)
		suite.Require().NoError(err)

		// +kubebuilder:scaffold:scheme

		suite.T().Log("bootstrapping test environment")
		sharedTestEnv = &envtest.Environment{
			CRDDirectoryPaths:     []string{filepath.Join("..", "..", "..", "hack", "deploys", "plugincrd")},
			ErrorIfCRDPathMissing: true,
		}

		// Retrieve the first found binary directory to allow running tests from IDEs
		if getFirstFoundEnvTestBinaryDir() != "" {
			sharedTestEnv.BinaryAssetsDirectory = getFirstFoundEnvTestBinaryDir()
		}

		sharedCfg, err = sharedTestEnv.Start()
		suite.Require().NoError(err)
		suite.Require().NotNil(sharedCfg)

		sharedK8sClient, err = client.New(sharedCfg, client.Options{Scheme: scheme.Scheme})
		suite.Require().NoError(err)
		suite.Require().NotNil(sharedK8sClient)
	})

	// Set the suite fields to use the shared resources
	suite.ctx = sharedCtx
	suite.testEnv = sharedTestEnv
	suite.cfg = sharedCfg
	suite.k8sClient = sharedK8sClient
}

// TearDownSuite tears down the shared test environment
func (suite *ControllerTestSuite) TearDownSuite() {
	// Note: We don't actually tear down here because other test suites might still be running
	// The actual teardown happens in TestMain or when all tests complete
}

// TestMain handles the overall test lifecycle
func TestMain(m *testing.M) {
	// Run all tests
	code := m.Run()

	// Cleanup shared resources
	teardownOnce.Do(func() {
		if sharedTestEnv != nil {
			err := sharedTestEnv.Stop()
			if err != nil {
				logf.Log.Error(err, "Failed to stop test environment")
			}
		}
	})

	os.Exit(code)
}

// getFirstFoundEnvTestBinaryDir locates the first binary in the specified path.
// ENVTEST-based tests depend on specific binaries, usually located in paths set by
// controller-runtime. When running tests directly (e.g., via an IDE) without using
// Makefile targets, the 'BinaryAssetsDirectory' must be explicitly configured.
//
// This function streamlines the process by finding the required binaries, similar to
// setting the 'KUBEBUILDER_ASSETS' environment variable. To ensure the binaries are
// properly set up, run 'make setup-envtest' beforehand.
func getFirstFoundEnvTestBinaryDir() string {
	basePath := filepath.Join("..", "..", "..", "bin", "k8s")
	entries, err := os.ReadDir(basePath)
	if err != nil {
		logf.Log.Error(err, "Failed to read directory", "path", basePath)
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() {
			return filepath.Join(basePath, entry.Name())
		}
	}
	return ""
}

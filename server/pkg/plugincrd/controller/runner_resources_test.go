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
	"testing"

	"github.com/stretchr/testify/suite"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"
)

const (
	testNamespace = "default"
)

// ResourceExpectation defines what we expect a resource to look like
type ResourceExpectation struct {
	Name        string
	Namespace   string
	Labels      map[string]string
	ShouldExist bool
}

// TestCase defines a test scenario with input plugin and expected resources
type TestCase struct {
	Name              string
	Plugin            *plugincrdv1.DifyPlugin
	ExpectedResources map[string]ResourceExpectation // key is resource type: "configmap", "secret", "deployment", "service", "ingress"
}

type RunnerResourcesTestSuite struct {
	ControllerTestSuite
	reconciler *DifyPluginReconciler
}

func (suite *RunnerResourcesTestSuite) SetupTest() {
	suite.reconciler = &DifyPluginReconciler{
		Client:            suite.k8sClient,
		Scheme:            suite.k8sClient.Scheme(),
		RunnerImages:      map[string]string{"k8s": "test-runner:latest"},
		BuilderImages:     map[string]string{"kaniko": "test-builder:latest"},
		ManifestGenerator: manifest.NewManifestGenerator(),
	}
}

// Helper function to create a base plugin
func (suite *RunnerResourcesTestSuite) createBasePlugin(name string, labels map[string]string) *plugincrdv1.DifyPlugin {
	return &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: testNamespace,
			Labels:    labels,
		},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild: true, // Skip build phase for tests
			Runner: plugincrdv1.Runner{
				Name: plugincrdv1.RunnerK8s,
				K8sPod: plugincrdv1.K8sPod{
					Image:   "test-image:latest",
					Replica: 1,
				},
			},
		},
	}
}

func (suite *RunnerResourcesTestSuite) cleanupPlugin(plugin *plugincrdv1.DifyPlugin) {
	err := suite.k8sClient.Delete(suite.ctx, plugin)
	if err != nil && !errors.IsNotFound(err) {
		suite.T().Logf("Failed to cleanup plugin: %v", err)
	}
}

// Resource validation functions
func (suite *RunnerResourcesTestSuite) validateConfigMap(expectation ResourceExpectation) {
	cm := &corev1.ConfigMap{}
	err := suite.k8sClient.Get(suite.ctx, types.NamespacedName{
		Name:      expectation.Name,
		Namespace: expectation.Namespace,
	}, cm)

	if expectation.ShouldExist {
		suite.Require().NoError(err, "ConfigMap %s should exist", expectation.Name)
		suite.validateLabels(cm.Labels, expectation.Labels, "ConfigMap", expectation.Name)
		// Extract plugin name from the expected plugin instance label
		pluginName := expectation.Labels[plugincrd.LabelKeyPluginInstanceName]
		suite.validateOwnerReferences(cm.OwnerReferences, pluginName)
	} else {
		suite.Require().True(errors.IsNotFound(err), "ConfigMap %s should not exist", expectation.Name)
	}
}

func (suite *RunnerResourcesTestSuite) validateSecret(expectation ResourceExpectation) {
	secret := &corev1.Secret{}
	err := suite.k8sClient.Get(suite.ctx, types.NamespacedName{
		Name:      expectation.Name,
		Namespace: expectation.Namespace,
	}, secret)

	if expectation.ShouldExist {
		suite.Require().NoError(err, "Secret %s should exist", expectation.Name)
		suite.validateLabels(secret.Labels, expectation.Labels, "Secret", expectation.Name)
		// Extract plugin name from the expected plugin instance label
		pluginName := expectation.Labels[plugincrd.LabelKeyPluginInstanceName]
		suite.validateOwnerReferences(secret.OwnerReferences, pluginName)
	} else {
		suite.Require().True(errors.IsNotFound(err), "Secret %s should not exist", expectation.Name)
	}
}

func (suite *RunnerResourcesTestSuite) validateDeployment(expectation ResourceExpectation) {
	deployment := &appsv1.Deployment{}
	err := suite.k8sClient.Get(suite.ctx, types.NamespacedName{
		Name:      expectation.Name,
		Namespace: expectation.Namespace,
	}, deployment)

	if expectation.ShouldExist {
		suite.Require().NoError(err, "Deployment %s should exist", expectation.Name)
		suite.validateLabels(deployment.Labels, expectation.Labels, "Deployment", expectation.Name)
		// Extract plugin name from the expected plugin instance label
		pluginName := expectation.Labels[plugincrd.LabelKeyPluginInstanceName]
		suite.validateOwnerReferences(deployment.OwnerReferences, pluginName)
	} else {
		suite.Require().True(errors.IsNotFound(err), "Deployment %s should not exist", expectation.Name)
	}
}

func (suite *RunnerResourcesTestSuite) validateService(expectation ResourceExpectation) {
	service := &corev1.Service{}
	err := suite.k8sClient.Get(suite.ctx, types.NamespacedName{
		Name:      expectation.Name,
		Namespace: expectation.Namespace,
	}, service)

	if expectation.ShouldExist {
		suite.Require().NoError(err, "Service %s should exist", expectation.Name)
		suite.validateLabels(service.Labels, expectation.Labels, "Service", expectation.Name)
		// Extract plugin name from the expected plugin instance label
		pluginName := expectation.Labels[plugincrd.LabelKeyPluginInstanceName]
		suite.validateOwnerReferences(service.OwnerReferences, pluginName)
	} else {
		suite.Require().True(errors.IsNotFound(err), "Service %s should not exist", expectation.Name)
	}
}

func (suite *RunnerResourcesTestSuite) validateIngress(expectation ResourceExpectation) {
	ingress := &netv1.Ingress{}
	err := suite.k8sClient.Get(suite.ctx, types.NamespacedName{
		Name:      expectation.Name,
		Namespace: expectation.Namespace,
	}, ingress)

	if expectation.ShouldExist {
		suite.Require().NoError(err, "Ingress %s should exist", expectation.Name)
		suite.validateLabels(ingress.Labels, expectation.Labels, "Ingress", expectation.Name)
		// Extract plugin name from the expected plugin instance label
		pluginName := expectation.Labels[plugincrd.LabelKeyPluginInstanceName]
		suite.validateOwnerReferences(ingress.OwnerReferences, pluginName)
	} else {
		suite.Require().True(errors.IsNotFound(err), "Ingress %s should not exist", expectation.Name)
	}
}

func (suite *RunnerResourcesTestSuite) validateLabels(actualLabels, expectedLabels map[string]string, resourceType, resourceName string) {
	for key, expectedValue := range expectedLabels {
		actualValue, exists := actualLabels[key]
		suite.True(exists, "%s %s should have label %s", resourceType, resourceName, key)
		suite.Equal(expectedValue, actualValue, "%s %s label %s should have correct value", resourceType, resourceName, key)
	}
}

func (suite *RunnerResourcesTestSuite) validateOwnerReferences(ownerRefs []metav1.OwnerReference, pluginName string) {
	suite.T().Helper()
	suite.Require().Len(ownerRefs, 1, "Resource should have exactly one owner reference")

	ownerRef := ownerRefs[0]
	suite.Equal("DifyPlugin", ownerRef.Kind)
	suite.Equal(pluginName, ownerRef.Name)
	suite.True(*ownerRef.Controller, "Owner reference should be marked as controller")
	suite.True(*ownerRef.BlockOwnerDeletion, "Owner reference should block owner deletion")
}

func (suite *RunnerResourcesTestSuite) TestResourceCreationAndLabeling() {
	testCases := []TestCase{
		{
			Name: "Plugin with full configuration including ingress",
			Plugin: func() *plugincrdv1.DifyPlugin {
				plugin := suite.createBasePlugin("full-config-plugin", map[string]string{
					"test-label":  "test-value",
					"app":         "full-config",
					"environment": "test",
				})
				plugin.Spec.Runner.K8sPod.Env = []corev1.EnvVar{
					{Name: "TEST_ENV_1", Value: "value1"},
					{Name: "TEST_ENV_2", Value: "value2"},
				}
				plugin.Spec.Runner.K8sPod.Ingress = &plugincrdv1.IngressConfig{
					IngressClassName: "nginx",
					Host:             "full-config.example.com",
				}
				return plugin
			}(),
			ExpectedResources: map[string]ResourceExpectation{
				"configmap": {
					Name:        manifest.RunnerCmName("full-config-plugin"),
					Namespace:   testNamespace,
					ShouldExist: true,
					Labels: map[string]string{
						plugincrd.LabelKeyPluginInstanceName: "full-config-plugin",
						"test-label":                         "test-value",
						"app":                                "full-config",
						"environment":                        "test",
					},
				},
				"deployment": {
					Name:        "full-config-plugin",
					Namespace:   testNamespace,
					ShouldExist: true,
					Labels: map[string]string{
						plugincrd.LabelKeyPluginInstanceName: "full-config-plugin",
						"test-label":                         "test-value",
						"app":                                "full-config",
						"environment":                        "test",
					},
				},
				"service": {
					Name:        manifest.SvcName("full-config-plugin"),
					Namespace:   testNamespace,
					ShouldExist: true,
					Labels: map[string]string{
						plugincrd.LabelKeyPluginInstanceName: "full-config-plugin",
						"test-label":                         "test-value",
						"app":                                "full-config",
						"environment":                        "test",
					},
				},
				"ingress": {
					Name:        manifest.IngressName("full-config-plugin"),
					Namespace:   testNamespace,
					ShouldExist: true,
					Labels: map[string]string{
						plugincrd.LabelKeyPluginInstanceName: "full-config-plugin",
						"test-label":                         "test-value",
						"app":                                "full-config",
						"environment":                        "test",
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.Name, func() {
			// Create the plugin in Kubernetes
			err := suite.k8sClient.Create(suite.ctx, tc.Plugin)
			suite.Require().NoError(err)
			defer suite.cleanupPlugin(tc.Plugin)

			// Execute configure and run functions
			err = suite.reconciler.configure(suite.ctx, tc.Plugin)
			suite.Require().NoError(err, "configure() should succeed")

			err = suite.reconciler.run(suite.ctx, tc.Plugin)
			suite.Require().NoError(err, "run() should succeed")

			// Validate all expected resources
			if expectation, exists := tc.ExpectedResources["configmap"]; exists {
				suite.validateConfigMap(expectation)
			}
			if expectation, exists := tc.ExpectedResources["secret"]; exists {
				suite.validateSecret(expectation)
			}
			if expectation, exists := tc.ExpectedResources["deployment"]; exists {
				suite.validateDeployment(expectation)
			}
			if expectation, exists := tc.ExpectedResources["service"]; exists {
				suite.validateService(expectation)
			}
			if expectation, exists := tc.ExpectedResources["ingress"]; exists {
				suite.validateIngress(expectation)
			}

			suite.T().Logf("Test case '%s' completed successfully", tc.Name)
		})
	}
}

func TestRunnerResourcesTestSuite(t *testing.T) {
	suite.Run(t, new(RunnerResourcesTestSuite))
}

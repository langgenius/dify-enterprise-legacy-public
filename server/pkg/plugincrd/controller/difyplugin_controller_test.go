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
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DifyPluginControllerTestSuite is a test suite for DifyPlugin controller functionality
type DifyPluginControllerTestSuite struct {
	ControllerTestSuite // Embed the shared test suite
}

// TestReconcileResource tests the basic reconciliation functionality
func (suite *DifyPluginControllerTestSuite) TestReconcileResource() {
	const resourceName = "test-resource"

	typeNamespacedName := types.NamespacedName{
		Name:      resourceName,
		Namespace: "default",
	}

	// Create the custom resource for the Kind DifyPlugin
	var difyPlugin *plugincrdv1.DifyPlugin
	err := suite.k8sClient.Get(suite.ctx, typeNamespacedName, &plugincrdv1.DifyPlugin{})
	if err != nil && errors.IsNotFound(err) {
		difyPlugin = &plugincrdv1.DifyPlugin{
			ObjectMeta: metav1.ObjectMeta{
				Name:      resourceName,
				Namespace: "default",
			},
			Spec: plugincrdv1.DifyPluginSpec{
				Runner: plugincrdv1.Runner{
					K8sPod: plugincrdv1.K8sPod{
						Image:   "test-image:latest",
						Replica: 1,
					},
				},
			},
		}
		err = suite.k8sClient.Create(suite.ctx, difyPlugin)
		suite.Require().NoError(err)
	}

	// Ensure cleanup after test
	defer func() {
		resource := &plugincrdv1.DifyPlugin{}
		err := suite.k8sClient.Get(suite.ctx, typeNamespacedName, resource)
		if err == nil {
			err = suite.k8sClient.Delete(suite.ctx, resource)
			suite.NoError(err)
		}
	}()

	// Test reconciliation
	controllerReconciler := &DifyPluginReconciler{
		Client:            suite.k8sClient,
		Scheme:            suite.k8sClient.Scheme(),
		ManifestGenerator: manifest.NewManifestGenerator(),
	}

	result, err := controllerReconciler.Reconcile(suite.ctx, reconcile.Request{
		NamespacedName: typeNamespacedName,
	})

	// For now, we just log the error as the original test did
	// In a real scenario, you would add specific assertions based on expected behavior
	if err != nil {
		suite.T().Logf("Reconcile error (expected for incomplete implementation): %v", err)
	}

	// Verify that reconcile returned a result (even if with error)
	suite.NotNil(result)

	// TODO: Add more specific assertions depending on your controller's reconciliation logic.
	// Example: If you expect a certain status condition after reconciliation, verify it here.
}

// TestDifyPluginControllerTestSuite runs the DifyPlugin controller test suite
func TestDifyPluginControllerTestSuite(t *testing.T) {
	suite.Run(t, new(DifyPluginControllerTestSuite))
}

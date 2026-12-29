//go:build !action

package controller

import (
	"testing"

	"github.com/stretchr/testify/suite"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"
)

type InjectionTestSuite struct {
	ControllerTestSuite
	reconciler *DifyPluginReconciler
}

func (s *InjectionTestSuite) SetupTest() {
	s.reconciler = &DifyPluginReconciler{
		Client:            s.k8sClient,
		Scheme:            s.k8sClient.Scheme(),
		ManifestGenerator: manifest.NewManifestGenerator(),
	}
}

func (s *InjectionTestSuite) TestReconcile_InvalidInjectionSetsErrorStatus() {
	plg := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "invalid-injection", Namespace: testNamespace},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild: true,
			Runner: plugincrdv1.Runner{
				Name: plugincrdv1.RunnerK8s,
				K8sPod: plugincrdv1.K8sPod{
					Image:   "test-image:latest",
					Replica: 1,
					Injections: []plugincrdv1.PodInjection{{
						Name: "clash",
						Volumes: []corev1.Volume{{
							Name:         "nginx-cache",
							VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
						}},
					}},
				},
			},
		},
	}
	s.Require().NoError(s.k8sClient.Create(s.ctx, plg))
	defer func() { _ = s.k8sClient.Delete(s.ctx, plg) }()

	key := types.NamespacedName{Namespace: testNamespace, Name: plg.Name}
	res, err := s.reconciler.Reconcile(s.ctx, ctrl.Request{NamespacedName: key})
	s.Require().NoError(err, "an invalid spec is recorded, not retried")
	s.Zero(res.RequeueAfter)

	got := &plugincrdv1.DifyPlugin{}
	s.Require().NoError(s.k8sClient.Get(s.ctx, key, got))
	s.Equal(plugincrdv1.PluginStateError, got.Status.State)
	s.Contains(got.Status.Message, `injection "clash": volume "nginx-cache" already exists`)

	err = s.k8sClient.Get(s.ctx, key, &appsv1.Deployment{})
	s.True(errors.IsNotFound(err), "no runner Deployment for an invalid spec, got %v", err)
}

func TestInjectionTestSuite(t *testing.T) {
	suite.Run(t, new(InjectionTestSuite))
}

//go:build !action

package controller

import (
	"testing"

	"github.com/stretchr/testify/suite"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugincrd/manifest"
)

type WaitingImageTestSuite struct {
	ControllerTestSuite
	reconciler *DifyPluginReconciler
}

func (s *WaitingImageTestSuite) SetupTest() {
	s.reconciler = &DifyPluginReconciler{
		Client: s.k8sClient,
		Scheme: s.k8sClient.Scheme(),
	}
}

func (s *WaitingImageTestSuite) deployWithPod(name, containerName, waitingReason string) *appsv1.Deployment {
	labels := map[string]string{"app": name}
	replicas := int32(1)
	dep := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: containerName, Image: "reg.example.com/p/x:1"}}},
			},
		},
	}
	s.Require().NoError(s.k8sClient.Create(s.ctx, dep))

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name + "-pod", Namespace: "default", Labels: labels},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: containerName, Image: "reg.example.com/p/x:1"}}},
	}
	s.Require().NoError(s.k8sClient.Create(s.ctx, pod))
	if waitingReason != "" {
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name:  containerName,
			Image: "reg.example.com/p/x:1",
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: waitingReason}},
		}}
		s.Require().NoError(s.k8sClient.Status().Update(s.ctx, pod))
	}
	return dep
}

func skipBuildPlg(name string) *plugincrdv1.DifyPlugin {
	return &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       plugincrdv1.DifyPluginSpec{SkipBuild: true},
	}
}

func (s *WaitingImageTestSuite) TestDetectsImagePullBackOff() {
	dep := s.deployWithPod("wi-backoff", manifest.DifyPluginContainerName, "ImagePullBackOff")
	waiting, err := s.reconciler.isImagePullWaiting(s.ctx, skipBuildPlg("wi-backoff"), dep)
	s.Require().NoError(err)
	s.True(waiting)
}

func (s *WaitingImageTestSuite) TestDetectsErrImagePull() {
	dep := s.deployWithPod("wi-errpull", manifest.DifyPluginContainerName, "ErrImagePull")
	waiting, err := s.reconciler.isImagePullWaiting(s.ctx, skipBuildPlg("wi-errpull"), dep)
	s.Require().NoError(err)
	s.True(waiting)
}

func (s *WaitingImageTestSuite) TestIgnoresOtherWaitingReasons() {
	dep := s.deployWithPod("wi-crash", manifest.DifyPluginContainerName, "CrashLoopBackOff")
	waiting, err := s.reconciler.isImagePullWaiting(s.ctx, skipBuildPlg("wi-crash"), dep)
	s.Require().NoError(err)
	s.False(waiting)
}

func (s *WaitingImageTestSuite) TestIgnoresBuiltPlugins() {
	dep := s.deployWithPod("wi-built", manifest.DifyPluginContainerName, "ImagePullBackOff")
	plg := &plugincrdv1.DifyPlugin{ObjectMeta: metav1.ObjectMeta{Name: "wi-built", Namespace: "default"}}
	waiting, err := s.reconciler.isImagePullWaiting(s.ctx, plg, dep)
	s.Require().NoError(err)
	s.False(waiting)
}

func (s *WaitingImageTestSuite) TestIgnoresSidecarPullFailure() {
	dep := s.deployWithPod("wi-sidecar", "dify-plugin-gateway", "ImagePullBackOff")
	waiting, err := s.reconciler.isImagePullWaiting(s.ctx, skipBuildPlg("wi-sidecar"), dep)
	s.Require().NoError(err)
	s.False(waiting)
}

func (s *WaitingImageTestSuite) TestFinalizeStatusMapsWaitingImage() {
	plg := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "wi-status", Namespace: "default"},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild: true,
			Runner: plugincrdv1.Runner{
				Name:   plugincrdv1.RunnerK8s,
				K8sPod: plugincrdv1.K8sPod{Image: "reg.example.com/p/aws-abc:0.0.1", Replica: 1},
			},
		},
	}
	s.Require().NoError(s.k8sClient.Create(s.ctx, plg))
	plg.Status.State = plugincrdv1.PluginStateUpgrading
	s.Require().NoError(s.k8sClient.Status().Update(s.ctx, plg))

	res := &runnerEndpoint{waiting: true, imagePullWaiting: true}
	_, err := s.reconciler.finalizeStatus(s.ctx, res, plg)
	s.Require().NoError(err)
	s.Equal(plugincrdv1.PluginStateWaitingImage, plg.Status.State)
	s.Equal("waiting for image reg.example.com/p/aws-abc:0.0.1", plg.Status.Message)

	res = &runnerEndpoint{ready: true, endpoint: "http://svc:8080"}
	_, err = s.reconciler.finalizeStatus(s.ctx, res, plg)
	s.Require().NoError(err)
	s.Equal(plugincrdv1.PluginStateRunning, plg.Status.State)
	s.Empty(plg.Status.Message)
}

func (s *WaitingImageTestSuite) TestWaitingImageFallsBackToUnhealthyOnCrash() {
	plg := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "wi-crashafterpull", Namespace: "default"},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild: true,
			Runner: plugincrdv1.Runner{
				Name:   plugincrdv1.RunnerK8s,
				K8sPod: plugincrdv1.K8sPod{Image: "reg.example.com/p/aws-abc:0.0.1", Replica: 1},
			},
		},
	}
	s.Require().NoError(s.k8sClient.Create(s.ctx, plg))
	plg.Status.State = plugincrdv1.PluginStateWaitingImage
	plg.Status.Message = "waiting for image reg.example.com/p/aws-abc:0.0.1"
	s.Require().NoError(s.k8sClient.Status().Update(s.ctx, plg))

	// image now pullable but pods crash-looping: still waiting, no pull-wait
	res := &runnerEndpoint{waiting: true}
	_, err := s.reconciler.finalizeStatus(s.ctx, res, plg)
	s.Require().NoError(err)
	s.Equal(plugincrdv1.PluginStateUnhealthy, plg.Status.State)
	s.Empty(plg.Status.Message)
}

func (s *WaitingImageTestSuite) TestPlainWaitingClearsStaleMessage() {
	plg := &plugincrdv1.DifyPlugin{
		ObjectMeta: metav1.ObjectMeta{Name: "wi-stale-message", Namespace: "default"},
		Spec: plugincrdv1.DifyPluginSpec{
			SkipBuild: true,
			Runner: plugincrdv1.Runner{
				Name:   plugincrdv1.RunnerK8s,
				K8sPod: plugincrdv1.K8sPod{Image: "reg.example.com/p/aws-abc:0.0.1", Replica: 1},
			},
		},
	}
	s.Require().NoError(s.k8sClient.Create(s.ctx, plg))

	// WaitingImage is set first, populating Message.
	res := &runnerEndpoint{waiting: true, imagePullWaiting: true}
	_, err := s.reconciler.finalizeStatus(s.ctx, res, plg)
	s.Require().NoError(err)
	s.Equal(plugincrdv1.PluginStateWaitingImage, plg.Status.State)
	s.NotEmpty(plg.Status.Message)

	// Some other actor changes the state externally without touching
	// Message, leaving it stale relative to the new state.
	plg.Status.State = plugincrdv1.PluginStateUpgrading
	s.Require().NoError(s.k8sClient.Status().Update(s.ctx, plg))

	// A plain (non-pull-wait) waiting pass must clear the stale Message
	// regardless of whether the current state is WaitingImage.
	res = &runnerEndpoint{waiting: true}
	_, err = s.reconciler.finalizeStatus(s.ctx, res, plg)
	s.Require().NoError(err)
	s.Equal(plugincrdv1.PluginStateUpgrading, plg.Status.State)
	s.Empty(plg.Status.Message)
}

func TestWaitingImage(t *testing.T) {
	suite.Run(t, new(WaitingImageTestSuite))
}

package k8s

import (
	"maps"
	"testing"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestNewAppRunnerK8sResourcesIsolatedUsesRunnerSelector(t *testing.T) {
	deploymentID := uuid.New()
	runnerID := uuid.NewString()
	spec := baseAppRunnerSpec()
	spec.Mode = appdeploy.EnvironmentModeIsolated
	spec.Name = "apprunner-deployment"
	spec.Labels[appRunnerLabelRunnerID] = runnerID
	spec.RunnerID = runnerID
	spec.Labels[appRunnerLabelOwnerType] = appRunnerOwnerTypeDeployment
	spec.Labels[appRunnerLabelOwnerID] = deploymentID.String()
	spec.Labels[appRunnerLabelDeploymentID] = deploymentID.String()

	res := mustNewAppRunnerK8sResources(t, spec)

	want := map[string]string{appRunnerLabelRunnerID: runnerID}
	if got := res.Deployment.Spec.Selector.MatchLabels; !maps.Equal(got, want) {
		t.Fatalf("deployment selector = %+v, want %+v", got, want)
	}
	if got := res.Service.Spec.Selector; !maps.Equal(got, want) {
		t.Fatalf("service selector = %+v, want %+v", got, want)
	}
	container := res.Deployment.Spec.Template.Spec.Containers[0]
	if got := container.Resources.Requests.Cpu().MilliValue(); got != 500 {
		t.Fatalf("cpu request = %dm, want 500m", got)
	}
	if got := container.Resources.Limits.Cpu().MilliValue(); got != 6000 {
		t.Fatalf("cpu limit = %dm, want 6000m", got)
	}
}

func TestNewAppRunnerK8sResourcesDifferentDeploymentsDoNotShareSelector(t *testing.T) {
	first := baseAppRunnerSpec()
	first.Mode = appdeploy.EnvironmentModeIsolated
	first.RunnerID = uuid.NewString()
	first.Labels[appRunnerLabelRunnerID] = first.RunnerID

	second := baseAppRunnerSpec()
	second.Mode = appdeploy.EnvironmentModeIsolated
	second.RunnerID = uuid.NewString()
	second.Labels[appRunnerLabelRunnerID] = second.RunnerID

	firstResources := mustNewAppRunnerK8sResources(t, first)
	secondResources := mustNewAppRunnerK8sResources(t, second)
	if maps.Equal(firstResources.Service.Spec.Selector, secondResources.Service.Spec.Selector) {
		t.Fatalf("deployment services share selector %+v", firstResources.Service.Spec.Selector)
	}
}

// A deployment may be allocated less than the reservation weight. Kubernetes
// rejects a pod whose request exceeds its limit, so the reservation has to give
// way to the share rather than the other way round.
func TestIsolatedRunnerCPUQuantitiesCapRequestAtShare(t *testing.T) {
	tests := []struct {
		name        string
		share       appdeploy.MilliCPU
		wantRequest string
		wantLimit   string
	}{
		{name: "share above weight", share: 4 * appdeploy.MilliCPUPerCore, wantRequest: "500m", wantLimit: "4"},
		{name: "share at weight", share: 500, wantRequest: "500m", wantLimit: "500m"},
		{name: "share below weight", share: 250, wantRequest: "250m", wantLimit: "250m"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request, limit := isolatedRunnerCPUQuantities(tt.share)
			if request.String() != tt.wantRequest {
				t.Fatalf("request = %s, want %s", request.String(), tt.wantRequest)
			}
			if limit.String() != tt.wantLimit {
				t.Fatalf("limit = %s, want %s", limit.String(), tt.wantLimit)
			}
			if request.Cmp(limit) > 0 {
				t.Fatalf("request %s exceeds limit %s; kubernetes would reject the pod",
					request.String(), limit.String())
			}
		})
	}
}

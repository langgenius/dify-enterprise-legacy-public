package v1

import "fmt"

// Redact prevents literal environment values and credential selections from
// being serialized by the request logging middleware.
func (x *DeployWorkflowRequest) Redact() string {
	if x == nil {
		return "DeployWorkflowRequest{}"
	}
	deployment := x.GetDeployment()
	environmentVariableCount := 0
	for _, group := range deployment.GetEnvironmentVariableGroups() {
		environmentVariableCount += len(group.GetEnvironmentVariables())
	}
	return fmt.Sprintf(
		"DeployWorkflowRequest{app_id:%q environment_id:%q workflow_id:%q environment_variable_groups:%d environment_variables:%d credentials:%d}",
		x.GetAppId(),
		x.GetEnvironmentId(),
		x.GetWorkflowId(),
		len(deployment.GetEnvironmentVariableGroups()),
		environmentVariableCount,
		len(deployment.GetCredentials()),
	)
}

package v1

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestDeployWorkflowRequestRedact(t *testing.T) {
	const secret = "secret-sentinel"
	req := &DeployWorkflowRequest{
		AppId:         "app-id",
		EnvironmentId: "environment-id",
		WorkflowId:    "workflow-id",
		Deployment: &WorkflowDeploymentInput{
			EnvironmentVariableGroups: []*WorkflowEnvironmentVariableInputGroup{
				{
					WorkflowId: "workflow-id",
					EnvironmentVariables: []*EnvironmentVariableInput{
						{
							Key:         "TOKEN",
							ValueSource: EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM,
							Value:       structpb.NewStringValue(secret),
						},
					},
				},
			},
			Credentials: []*CredentialSelectionInput{
				{ProviderId: "provider", CredentialId: "credential-secret-id"},
			},
		},
	}

	got := req.Redact()
	if strings.Contains(got, secret) || strings.Contains(got, "credential-secret-id") {
		t.Fatalf("Redact() leaked sensitive values: %s", got)
	}
	if !strings.Contains(got, "environment_variable_groups:1") ||
		!strings.Contains(got, "environment_variables:1") ||
		!strings.Contains(got, "credentials:1") {
		t.Fatalf("Redact() did not retain request shape: %s", got)
	}
}

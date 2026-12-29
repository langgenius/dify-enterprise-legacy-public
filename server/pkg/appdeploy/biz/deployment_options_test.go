package biz

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type deploymentOptionsCredentialCatalog struct {
	credentials []VisibleCredential
}

func (l deploymentOptionsCredentialCatalog) ListResolvable(context.Context, uuid.UUID, appdeploy.CredentialSlot) ([]VisibleCredential, error) {
	return l.credentials, nil
}

func (l deploymentOptionsCredentialCatalog) CustomCredentialAllowed(context.Context, appdeploy.CredentialSlot) (bool, error) {
	return true, nil
}

func TestDeploymentOptionsCredentialSlotsIncludePluginIcons(t *testing.T) {
	t.Parallel()

	required := appdeploy.CredentialSlot{
		ProviderID: "langgenius/openai/openai",
		Category:   appdeploy.PluginCategoryModel,
	}
	uc := &DeploymentOptionsUsecase{
		credentials: deploymentOptionsCredentialCatalog{
			credentials: []VisibleCredential{{
				ID:         uuid.New(),
				ProviderID: required.ProviderID,
				Category:   required.Category,
			}},
		},
	}

	slots, err := uc.credentialSlots(
		t.Context(),
		uuid.New(),
		[]appdeploy.CredentialSlot{required},
		map[appdeploy.CredentialSlot]CredentialSlotIcons{
			required: {Icon: "openai.svg", IconDark: "openai-dark.svg"},
		},
		map[appdeploy.CredentialSlot][]string{required: {rootTemplateID}},
		nil,
	)

	require.NoError(t, err)
	require.Len(t, slots, 1)
	require.Equal(t, "openai.svg", slots[0].Icon)
	require.Equal(t, "openai-dark.svg", slots[0].IconDark)
	require.Len(t, slots[0].Candidates, 1)
}

func TestWorkflowAsToolDependencyIsNilWhenTheAppUsesTheCredential(t *testing.T) {
	dependency, err := workflowAsToolDependency([]string{"child", rootTemplateID}, map[string][]WorkflowPath{
		"child": {{Workflows: []WorkflowScope{{Name: "app"}, {Name: "child"}}}},
	})

	require.NoError(t, err)
	require.Nil(t, dependency)
}

func TestWorkflowAsToolDependencyFlattensPathsInUsageOrderAndDeduplicatesIdentity(t *testing.T) {
	root := WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "app", Root: true}
	workflowB := WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "workflow-b"}
	workflowC := WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "workflow-c"}
	pathB := WorkflowPath{Workflows: []WorkflowScope{root, workflowB}}
	pathC := WorkflowPath{Workflows: []WorkflowScope{root, workflowB, workflowC}}

	dependency, err := workflowAsToolDependency([]string{"workflow-c", "workflow-b"}, map[string][]WorkflowPath{
		"workflow-c": {pathC},
		"workflow-b": {pathB, {Workflows: []WorkflowScope{
			{AppID: root.AppID, WorkflowID: root.WorkflowID, Name: "renamed-app"},
			{AppID: workflowB.AppID, WorkflowID: workflowB.WorkflowID, Name: "renamed-workflow-b"},
		}}},
	})

	require.NoError(t, err)
	require.Equal(t, []WorkflowPath{pathC, pathB}, dependency.Paths)
}

func TestWorkflowAsToolDependencyRejectsMissingUsageMetadata(t *testing.T) {
	_, err := workflowAsToolDependency(nil, nil)

	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestDeploymentOptionsEnvVarSlotsObfuscateSecretConfiguredValues(t *testing.T) {
	uc := &DeploymentOptionsUsecase{}
	groups, err := uc.environmentVariableGroups(&WorkflowBuild{
		Artifact: &appdeploy.Artifact{EnvVars: []appdeploy.EnvVarDeclaration{
			{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString, Description: "region"},
			{Key: "PORT", ValueType: appdeploy.EnvVarValueTypeNumber, Description: "port"},
			{Key: "TOKEN", ValueType: appdeploy.EnvVarValueTypeSecret, Description: "token"},
			{Key: "PIN", ValueType: appdeploy.EnvVarValueTypeSecret, Description: "pin"},
			{Key: "UNSET", ValueType: appdeploy.EnvVarValueTypeString, Description: "unset"},
		}},
		ConfiguredValues: map[string]string{
			"REGION": "us-east-1",
			"PORT":   "2",
			"TOKEN":  "sk-1234567890abc",
			"PIN":    "short",
		},
		WorkflowScopes: map[string]WorkflowScope{rootTemplateID: {Root: true}},
	})

	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, []EnvVarSlot{
		{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString, Description: "region", HasConfiguredValue: true, ConfiguredValue: "us-east-1"},
		{Key: "PORT", ValueType: appdeploy.EnvVarValueTypeNumber, Description: "port", HasConfiguredValue: true, ConfiguredValue: "2"},
		{Key: "TOKEN", ValueType: appdeploy.EnvVarValueTypeSecret, Description: "token", HasConfiguredValue: true, ConfiguredValue: "sk-123************bc"},
		{Key: "PIN", ValueType: appdeploy.EnvVarValueTypeSecret, Description: "pin", HasConfiguredValue: true, ConfiguredValue: "********************"},
		{Key: "UNSET", ValueType: appdeploy.EnvVarValueTypeString, Description: "unset"},
	}, groups[0].Slots)
}

func TestEnvironmentVariableGroupsIncludeWorkflowToolTemplateDeclarations(t *testing.T) {
	declarations := []appdeploy.EnvVarDeclaration{
		{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: "order-template", Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: "order-template", Key: "API_KEY", ValueType: appdeploy.EnvVarValueTypeSecret},
	}
	uc := &DeploymentOptionsUsecase{}
	root := WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "app", Root: true}
	childID := uuid.New()
	child := WorkflowScope{AppID: uuid.New(), WorkflowID: childID, Name: "order"}
	childPath := WorkflowPath{Workflows: []WorkflowScope{root, child}}
	groups, err := uc.environmentVariableGroups(&WorkflowBuild{
		Artifact:         &appdeploy.Artifact{EnvVars: declarations},
		ConfiguredValues: map[string]string{"REGION": "us"},
		TemplateEnvValues: []TemplateEnvValue{
			{TemplateID: "order-template", Key: "API_HOST", Value: "https://order", ValueType: appdeploy.EnvVarValueTypeString},
			{TemplateID: "order-template", Key: "API_KEY", Value: "sk-child-secret", ValueType: appdeploy.EnvVarValueTypeSecret},
		},
		WorkflowScopes: map[string]WorkflowScope{
			rootTemplateID:   root,
			"order-template": child,
		},
		WorkflowPaths: map[string][]WorkflowPath{"order-template": {childPath}},
	})

	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.True(t, groups[0].Owner.Root)
	require.Empty(t, groups[0].Paths)
	require.Len(t, groups[0].Slots, 1)
	require.Equal(t, childID, groups[1].Owner.WorkflowID)
	require.Equal(t, []WorkflowPath{childPath}, groups[1].Paths)
	require.Equal(t, "https://order", groups[1].Slots[0].ConfiguredValue)
	require.Equal(t, "sk-chi************et", groups[1].Slots[1].ConfiguredValue)
	require.Equal(t, []envSlot{
		{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: "order-template", Key: "API_HOST", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: "order-template", Key: "API_KEY", ValueType: appdeploy.EnvVarValueTypeSecret},
	}, envSlotsFromRequired(declarations))
}

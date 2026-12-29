package apprunner

import (
	"fmt"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

type WorkflowRunAttribution struct {
	userID        string
	userFrom      runtimeidentity.UserFrom
	invokeFrom    runtimeidentity.InvokeFrom
	userAuthType  runtimeidentity.UserAuthType
	createdByRole telemetry.CreatedByRole
}

func NewWorkflowRunAttribution(
	userID string,
	userFrom runtimeidentity.UserFrom,
	invokeFrom runtimeidentity.InvokeFrom,
	userAuthType runtimeidentity.UserAuthType,
) (WorkflowRunAttribution, error) {
	if strings.TrimSpace(userID) == "" || userID != strings.TrimSpace(userID) {
		return WorkflowRunAttribution{}, fmt.Errorf("workflow run user_id is required")
	}
	if !userFrom.Valid() || !invokeFrom.Valid() {
		return WorkflowRunAttribution{}, fmt.Errorf("workflow run identity is invalid")
	}
	if invokeFrom == runtimeidentity.InvokeFromDebugger {
		if userFrom != runtimeidentity.UserFromAccount {
			return WorkflowRunAttribution{}, fmt.Errorf("debugger workflow run must use an account")
		}
	} else if userFrom != runtimeidentity.UserFromEndUser {
		return WorkflowRunAttribution{}, fmt.Errorf("production workflow run must use an end-user")
	}
	if invokeFrom == runtimeidentity.InvokeFromWebApp {
		if !userAuthType.Valid() {
			return WorkflowRunAttribution{}, fmt.Errorf("web-app workflow run must carry an auth type")
		}
	} else if userAuthType != "" {
		return WorkflowRunAttribution{}, fmt.Errorf("workflow run auth type is web-app only")
	}

	createdByRole := telemetry.CreatedByRoleEndUser
	if userFrom == runtimeidentity.UserFromAccount {
		createdByRole = telemetry.CreatedByRoleAccount
	}
	return WorkflowRunAttribution{
		userID:        userID,
		userFrom:      userFrom,
		invokeFrom:    invokeFrom,
		userAuthType:  userAuthType,
		createdByRole: createdByRole,
	}, nil
}

func (a WorkflowRunAttribution) validate(userID string) error {
	if a.userID == "" || a.userID != userID {
		return fmt.Errorf("workflow run attribution does not match user_id")
	}
	return nil
}

func (a WorkflowRunAttribution) invokedBy() string {
	return "user:" + a.userID
}

func (a WorkflowRunAttribution) runPrincipal() (enterpriseclient.RunPrincipal, error) {
	switch a.invokeFrom {
	case runtimeidentity.InvokeFromWebApp:
		return enterpriseclient.RunPrincipal{
			Type:      enterpriseclient.RunPrincipalWebAppEndUser,
			EndUserID: a.userID,
			Anonymous: a.userAuthType == runtimeidentity.UserAuthTypePublic,
		}, nil
	case runtimeidentity.InvokeFromServiceAPI:
		return enterpriseclient.RunPrincipal{
			Type:           enterpriseclient.RunPrincipalServiceAPIUser,
			ServiceAPIUser: a.userID,
		}, nil
	default:
		return enterpriseclient.RunPrincipal{}, newRunError(RunFailureInvalidRequest, "workflow run identity is invalid", nil)
	}
}

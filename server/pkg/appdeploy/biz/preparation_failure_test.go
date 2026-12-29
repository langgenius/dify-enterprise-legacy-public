package biz

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestDeploymentOperationFailureCodeForPreparation(t *testing.T) {
	tests := map[string]struct {
		kind appdeploy.PreparationFailureKind
		want DeploymentOperationFailureCode
	}{
		"revision invalid": {
			kind: appdeploy.PreparationFailureRevisionInvalid,
			want: DeploymentOperationFailureCodeVersionNotDeployable,
		},
		"input invalid": {
			kind: appdeploy.PreparationFailureInputInvalid,
			want: DeploymentOperationFailureCodeDeploymentConfigurationInvalid,
		},
		"credential unavailable": {
			kind: appdeploy.PreparationFailureCredentialUnavailable,
			want: DeploymentOperationFailureCodeCredentialUnavailable,
		},
		"runtime unavailable": {
			kind: appdeploy.PreparationFailureRuntimeUnavailable,
			want: DeploymentOperationFailureCodeRuntimeUnavailable,
		},
		"internal": {
			kind: appdeploy.PreparationFailureInternal,
			want: DeploymentOperationFailureCodeInternalError,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := deploymentOperationFailureCodeForPreparation(tt.kind)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestDeploymentOperationFailureCodeForPreparationRejectsUnknownKind(t *testing.T) {
	_, err := deploymentOperationFailureCodeForPreparation("unknown")
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestDeploymentOperationFailureCodeForIsolatedProvision(t *testing.T) {
	tests := map[IsolatedProvisionFailureKind]DeploymentOperationFailureCode{
		IsolatedProvisionFailureTargetInvalid:      DeploymentOperationFailureCodeTargetEnvironmentInvalid,
		IsolatedProvisionFailureTargetAccessDenied: DeploymentOperationFailureCodeTargetEnvironmentAccessDenied,
		IsolatedProvisionFailureTargetUnavailable:  DeploymentOperationFailureCodeTargetEnvironmentUnavailable,
		IsolatedProvisionFailureRuntimeUnavailable: DeploymentOperationFailureCodeRuntimeUnavailable,
		IsolatedProvisionFailureInternal:           DeploymentOperationFailureCodeInternalError,
	}
	for kind, want := range tests {
		got, err := deploymentOperationFailureCodeForIsolatedProvision(kind)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestDeploymentOperationFailureCodeForIsolatedProvisionRejectsUnknownKind(t *testing.T) {
	_, err := deploymentOperationFailureCodeForIsolatedProvision("unknown")
	require.ErrorIs(t, err, ErrInvalidArgument)
}

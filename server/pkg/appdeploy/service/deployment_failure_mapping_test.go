package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

// A code reaches these mappings whenever an operation fails, so a missing case
// costs something on the path least likely to be exercised by hand: the console
// reads an unrecognised code as unspecified, and mapDeploymentFailure panics.
//
// The proto mappings are derived from the naming law asserted below rather than
// spelled out case by case, so these assertions are the only thing holding a
// code and its proto value together. Deleting one removes the whole guard.
func TestEveryFailureCodeMaps(t *testing.T) {
	require.Empty(t, deploymentOperationFailureCodeFromProto(
		v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_UNSPECIFIED,
	))
	for value, name := range v1.DeploymentOperationFailureCode_name {
		proto := v1.DeploymentOperationFailureCode(value)
		if proto == v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_UNSPECIFIED {
			continue
		}
		t.Run(name, func(t *testing.T) {
			code := deploymentOperationFailureCodeFromProto(proto)
			require.True(t, code.Valid(), "%s maps to no biz code", name)
			reason := deploymentFailureResponses[code].reason
			require.NotEqual(t, v1.ErrorReason_APPDEPLOY_ERROR_REASON_UNSPECIFIED, reason)
			require.Error(t, mapDeploymentFailure(code))
			mapped := deploymentOperationFailureCodeToProto(&code)
			require.Equal(t, proto, mapped)
			require.Equal(t, code, deploymentOperationFailureCodeFromProto(mapped),
				"the two proto mappings must round-trip")
			// Round-tripping alone survives two codes being swapped in both
			// directions, which would relabel every stored failure of either kind.
			require.Equal(t, "DEPLOYMENT_OPERATION_FAILURE_CODE_"+string(code), mapped.String(),
				"a code must map to the proto value that carries its name")
		})
	}
}

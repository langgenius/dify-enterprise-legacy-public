package biz

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	entoperation "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentoperation"
)

// The dashboard renders the message verbatim and has no wording of its own, so
// a code without a sentence here would reach an operator saying nothing.
func TestDefaultFailureMessage_CoversEveryCode(t *testing.T) {
	codes := deploymentOperationFailureCodes
	seen := make(map[string]DeploymentOperationFailureCode, len(codes))
	fallback := defaultFailureMessage(DeploymentOperationFailureCode("NOT_A_CODE"))
	for _, code := range codes {
		t.Run(string(code), func(t *testing.T) {
			message := defaultFailureMessage(code)
			require.NotEqual(t, fallback, message, "%s has no sentence of its own", code)
			require.Empty(t, seen[message], "%s and %s share a sentence", code, seen[message])
			seen[message] = code
		})
	}
}

func TestStorageAcceptsEveryFailureCode(t *testing.T) {
	for _, code := range deploymentOperationFailureCodes {
		require.NoError(t, entoperation.FailureCodeValidator(entoperation.FailureCode(code)),
			"failure code %q is missing from the ent enum", code)
	}
}

func TestStorageAcceptsEveryOperatorType(t *testing.T) {
	for _, operator := range deploymentOperatorTypes {
		require.NoError(t, entoperation.OperatorTypeValidator(entoperation.OperatorType(operator)),
			"operator type %q is missing from the ent enum", operator)
	}
}

func TestEveryFailureCodeHasProtoValue(t *testing.T) {
	for _, code := range deploymentOperationFailureCodes {
		name := "DEPLOYMENT_OPERATION_FAILURE_CODE_" + string(code)
		_, ok := v1.DeploymentOperationFailureCode_value[name]
		require.True(t, ok, "failure code %q is missing from the proto enum", code)
	}
}

func TestOperationFailure_KeepsWhatTheFailureSaid(t *testing.T) {
	code := DeploymentOperationFailureCodeRuntimeUnavailable
	tests := map[string]struct {
		message string
		want    string
	}{
		"a reported message is kept": {
			message: "  graphon_load: worker exited  ",
			want:    "graphon_load: worker exited",
		},
		// A guard and a reaper verdict have nothing to add to the code, and the
		// sentence they display is derived on the way out instead.
		"nothing reported stays empty": {message: "   ", want: ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			failure := operationFailure(code, tt.message)

			require.True(t, failure.Valid())
			require.Equal(t, code, failure.Code)
			require.Equal(t, tt.want, failure.Message)
		})
	}
}

func TestFailureText_FallsBackToTheCode(t *testing.T) {
	code := DeploymentOperationFailureCodeRuntimeUnavailable
	reported := "graphon_load: worker exited"
	tests := map[string]struct {
		operation DeploymentOperation
		want      string
	}{
		"reported message wins": {operation: DeploymentOperation{FailureCode: &code, FailureMessage: &reported}, want: reported},
		"no message":            {operation: DeploymentOperation{FailureCode: &code}, want: defaultFailureMessage(code)},
		"no failure at all":     {operation: DeploymentOperation{}, want: ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.operation.FailureText())
		})
	}
}

func TestOperationFailure_TruncatesByRune(t *testing.T) {
	long := strings.Repeat("疑", appdeploy.FailureMessageLimit+10)

	message := operationFailure(DeploymentOperationFailureCodeInternalError, long).Message

	require.Equal(t, strings.Repeat("疑", appdeploy.FailureMessageLimit-1)+"…", message)
}

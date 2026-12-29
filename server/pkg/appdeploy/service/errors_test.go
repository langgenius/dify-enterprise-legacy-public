package service

import (
	stderrors "errors"
	"fmt"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/dsl"
)

func TestMapErrorExplainsInvalidKubernetesNamespace(t *testing.T) {
	mapped := kratoserrors.FromError(mapError(biz.ErrInvalidEnvironmentNamespace))

	require.Equal(t, int32(400), mapped.Code)
	require.Equal(t, "invalid Kubernetes namespace", mapped.Message)
}

func TestMapWorkflowDeploymentErrorPreservesInvalidDSLCause(t *testing.T) {
	cause := fmt.Errorf("decode node data: %w", dsl.ErrInvalidDSL)

	mapped := mapWorkflowDeploymentError(cause)
	apiError := kratoserrors.FromError(mapped)

	require.Equal(t, int32(422), apiError.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), apiError.Reason)
	require.True(t, stderrors.Is(mapped, cause))
}

func TestMapRunnerControlErrorUsesStandardGRPCCodes(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "authentication", err: biz.ErrInvalidRunnerJoinToken, code: codes.Unauthenticated},
		{name: "scope", err: biz.ErrRunnerConflict, code: codes.PermissionDenied},
		{name: "precondition", err: biz.ErrAssignmentRevisionAhead, code: codes.FailedPrecondition},
		{name: "committed turn", err: biz.ErrChatMessageAlreadyCommitted, code: codes.Aborted},
		{name: "unavailable", err: kratoserrors.ServiceUnavailable("APPDEPLOY_UNAVAILABLE", "unavailable"), code: codes.Unavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.code, status.Code(mapRunnerControlError(test.err)))
		})
	}
}

package biz

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestFinalizeDeploymentOperationCmd_RequiresFailureWhenFailing(t *testing.T) {
	cmd := FinalizeDeploymentOperationCmd{
		ID:          uuid.New(),
		FinalizedAt: time.Now().UTC(),
	}

	require.ErrorIs(t, cmd.ValidateFailure(), ErrInvalidArgument)
	require.NoError(t, cmd.ValidateSuccess())

	failure := operationFailure(DeploymentOperationFailureCodeRuntimeUnavailable, "")
	cmd.Failure = &failure
	require.NoError(t, cmd.ValidateFailure())
	require.ErrorIs(t, cmd.ValidateSuccess(), ErrInvalidArgument)
}

func TestDeploymentOperationFailureCode_RejectsUnknownCode(t *testing.T) {
	require.True(t, DeploymentOperationFailureCodeDeploymentInterrupted.Valid())
	require.False(t, DeploymentOperationFailureCode("RUNNER_RAW_ERROR").Valid())
}

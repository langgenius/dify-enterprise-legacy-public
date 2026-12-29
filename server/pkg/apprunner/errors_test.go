package apprunner

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunFailureCodeClassifiesEveryWorkerCode(t *testing.T) {
	byWorkerCode := map[string]RunFailureCode{
		"request_canceled":        RunFailureRequestCanceled,
		"request_timeout":         RunFailureRequestTimeout,
		"request_too_large":       RunFailureInvalidRequest,
		"revision_not_loaded":     RunFailureServiceNotReady,
		"worker_not_running":      RunFailureServiceNotReady,
		"worker_manager_stopped":  RunFailureServiceNotReady,
		"worker_busy":             RunFailureServiceNotReady,
		"workflow_request_error":  RunFailureExecutionFailed,
		"workflow_execute_failed": RunFailureExecutionFailed,
		"result_too_large":        RunFailureInternalError,
	}
	for code, want := range byWorkerCode {
		require.Equal(t, want, runFailureCode(code), code)
	}
	require.Equal(t, RunFailureInternalError, runFailureCode("a_code_no_release_has_shipped"))
}

func TestRunErrorSeparatesPublicMessageFromCause(t *testing.T) {
	cause := fmt.Errorf("dial control plane with secret-token: %w", context.DeadlineExceeded)
	err := newRunError(RunFailureServiceNotReady, "workflow submission failed", cause)

	var runErr *RunError
	require.ErrorAs(t, err, &runErr)
	require.Equal(t, "workflow submission failed", runErr.Failure.Message)
	require.Equal(t, runErr.Failure.Message, err.Error())
	require.NotContains(t, err.Error(), "secret-token")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorIs(t, err, cause)
}

func TestControlPlaneErrorPreservesCauseIdentity(t *testing.T) {
	err := newControlPlaneError(context.DeadlineExceeded)

	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestIsTransientControlPlaneErrorRequiresControlPlaneOrigin(t *testing.T) {
	tests := map[string]struct {
		err  error
		want bool
	}{
		"deadline exceeded from control plane is transient": {
			err:  newControlPlaneError(context.DeadlineExceeded),
			want: true,
		},
		"wrapped control plane error is transient": {
			err:  fmt.Errorf("startup reconcile: %w", newControlPlaneError(context.DeadlineExceeded)),
			want: true,
		},
		"arbitrary control plane cause is not transient": {
			err: newControlPlaneError(errors.New("boom")),
		},
		"request error with transient cause is not transient": {
			err: newRunError(RunFailureServiceNotReady, "submit failed", context.DeadlineExceeded),
		},
		"plain transient cause is not transient": {
			err: context.DeadlineExceeded,
		},
		"nil error is not transient": {},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, isTransientControlPlaneError(test.err))
		})
	}
}

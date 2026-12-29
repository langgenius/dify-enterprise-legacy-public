package appdeploy_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func TestRuntimePolicyValidate(t *testing.T) {
	const steps = appdeploy.DefaultWorkflowMaxExecutionSteps
	tests := []struct {
		name     string
		duration time.Duration
		steps    int64
		wantErr  bool
	}{
		{name: "zero", duration: 0, steps: steps, wantErr: true},
		{name: "sub millisecond", duration: time.Millisecond - 1, steps: steps, wantErr: true},
		{name: "minimum", duration: time.Millisecond, steps: steps},
		{name: "maximum", duration: appdeploy.MaxWorkflowExecutionTime, steps: steps},
		{name: "above maximum", duration: appdeploy.MaxWorkflowExecutionTime + time.Millisecond, steps: steps, wantErr: true},
		{name: "zero steps", duration: time.Minute, steps: 0, wantErr: true},
		{name: "one step", duration: time.Minute, steps: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (appdeploy.RuntimePolicy{WorkflowMaxExecutionTime: tt.duration, WorkflowMaxExecutionSteps: tt.steps}).Validate()
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

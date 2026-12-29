package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

// The two requests carry opposite meanings for an absent ceiling, and the only
// machine-checked expression of that is their validation rules. Request
// validation runs ahead of every handler, so a rule that forbids the clearing
// sentinel makes the whole gesture unreachable without any handler being wrong.
func TestClearingSentinelSurvivesRequestValidation(t *testing.T) {
	const environmentID = "0f1e3e5a-1111-4111-8111-111111111111"
	const deploymentID = "0f1e3e5a-2222-4222-8222-222222222222"
	zero := int64(0)

	require.NoError(t, (&v1.UpdateEnvironmentRequest{
		EnvironmentId: environmentID,
		MaxMemoryMib:  &zero,
	}).Validate(), "a patch clears its ceiling with zero")

	require.Error(t, (&v1.UpdateEnvironmentDeployedAppResourcesRequest{
		EnvironmentId:         environmentID,
		DeploymentId:          deploymentID,
		IsolatedCpuMillicores: 1000,
		MaxMemoryMib:          &zero,
	}).Validate(), "a whole runner spec clears its ceiling by omission, so zero is meaningless")
}

func TestMemoryCeilingEdit(t *testing.T) {
	set, clear := memoryCeilingEdit(nil)
	require.Nil(t, set)
	require.False(t, clear, "an absent field leaves the stored ceiling alone")

	zero := int64(0)
	set, clear = memoryCeilingEdit(&zero)
	require.Nil(t, set)
	require.True(t, clear)

	chosen := int64(1024)
	set, clear = memoryCeilingEdit(&chosen)
	require.Equal(t, &chosen, set)
	require.False(t, clear)
}

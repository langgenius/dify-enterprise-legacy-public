package biz_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestResolveEnvironmentUpdate_MemoryUsesFinalCPU(t *testing.T) {
	environment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	lowCeiling := int64(600)
	withLowCeiling := environment
	withLowCeiling.MaxMemoryMiB = &lowCeiling
	highCPU := environment
	highCPU.CPUPool = mustMilliCPU(4)
	cpu := mustMilliCPU(4)

	tests := []struct {
		name    string
		current biz.Environment
		cmd     biz.UpdateEnvironmentCmd
	}{
		{
			name:    "cpu only rejects an inherited ceiling below the new floor",
			current: withLowCeiling,
			cmd:     biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &cpu},
		},
		{
			name:    "memory only is checked against the current cpu",
			current: highCPU,
			cmd:     biz.UpdateEnvironmentCmd{ID: environment.ID, MaxMemoryMiB: &lowCeiling},
		},
		{
			name:    "cpu and memory are checked as one final state",
			current: environment,
			cmd:     biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &cpu, MaxMemoryMiB: &lowCeiling},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := biz.ResolveEnvironmentUpdate(tt.current, tt.cmd)
			require.ErrorIs(t, err, biz.ErrInvalidArgument)
		})
	}

	validCeiling := biz.MinMemoryMiB(cpu)
	change, err := biz.ResolveEnvironmentUpdate(environment, biz.UpdateEnvironmentCmd{
		ID:           environment.ID,
		CPUPool:      &cpu,
		MaxMemoryMiB: &validCeiling,
	})
	require.NoError(t, err)
	require.Equal(t, cpu, change.To.CPUPool)
	require.Equal(t, validCeiling, *change.To.MaxMemoryMiB)
}

func TestResolveEnvironmentUpdate_RejectsLockedStateViolations(t *testing.T) {
	environment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	name := "renamed"
	deleting := environment
	deleting.Status = appdeploy.EnvironmentStatusDeleting
	unknownBackend := environment
	unknownBackend.Backend = appdeploy.EnvironmentBackend("unknown")

	tests := []struct {
		name    string
		current biz.Environment
		want    error
	}{
		{
			name:    "deleting environment",
			current: deleting,
			want:    biz.ErrEnvironmentConflict,
		},
		{
			name:    "unknown backend",
			current: unknownBackend,
			want:    biz.ErrEnvironmentBackendUnavailable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := biz.ResolveEnvironmentUpdate(tt.current, biz.UpdateEnvironmentCmd{
				ID:   environment.ID,
				Name: &name,
			})
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func TestResolveEnvironmentUpdate_DescribesActualChanges(t *testing.T) {
	environment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	name := "renamed"
	description := "updated description"
	cpu := mustMilliCPU(4)
	memory := biz.MinMemoryMiB(cpu)

	change, err := biz.ResolveEnvironmentUpdate(environment, biz.UpdateEnvironmentCmd{
		ID:           environment.ID,
		Name:         &name,
		Description:  &description,
		CPUPool:      &cpu,
		MaxMemoryMiB: &memory,
	})
	require.NoError(t, err)
	require.True(t, change.Changed())
	require.True(t, change.RunnerSpecChanged())
	require.True(t, change.CPUPoolGrew())
	require.False(t, change.DividedCPUPoolShrank())
	require.Equal(t, environment.Name, change.From.Name)
	require.Equal(t, name, change.To.Name)
	require.Equal(t, description, change.To.Description)
	require.Equal(t, cpu, change.To.CPUPool)
	require.Equal(t, memory, *change.To.MaxMemoryMiB)
}

func TestResolveEnvironmentUpdate_SameValuesAreNoOp(t *testing.T) {
	memory := int64(1024)
	environment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	environment.Description = "description"
	environment.MaxMemoryMiB = &memory
	name := environment.Name
	description := environment.Description
	cpu := environment.CPUPool
	sameMemory := memory

	change, err := biz.ResolveEnvironmentUpdate(environment, biz.UpdateEnvironmentCmd{
		ID:           environment.ID,
		Name:         &name,
		Description:  &description,
		CPUPool:      &cpu,
		MaxMemoryMiB: &sameMemory,
	})
	require.NoError(t, err)
	require.False(t, change.Changed())
	require.False(t, change.RunnerSpecChanged())
	require.False(t, change.CPUPoolGrew())
	require.False(t, change.DividedCPUPoolShrank())
}

func TestResolveEnvironmentUpdate_DescriptionDoesNotChangeRunnerSpec(t *testing.T) {
	environment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	description := "updated description"

	change, err := biz.ResolveEnvironmentUpdate(environment, biz.UpdateEnvironmentCmd{
		ID:          environment.ID,
		Description: &description,
	})
	require.NoError(t, err)
	require.True(t, change.Changed())
	require.False(t, change.RunnerSpecChanged())
}

func TestResolveEnvironmentUpdate_DetectsDividedCPUPoolShrink(t *testing.T) {
	cpu := mustMilliCPU(1)

	isolatedEnvironment := newUpdatableEnvironment(appdeploy.EnvironmentModeIsolated)
	isolated, err := biz.ResolveEnvironmentUpdate(isolatedEnvironment, biz.UpdateEnvironmentCmd{
		ID:      isolatedEnvironment.ID,
		CPUPool: &cpu,
	})
	require.NoError(t, err)
	require.True(t, isolated.DividedCPUPoolShrank())

	sharedEnvironment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	shared, err := biz.ResolveEnvironmentUpdate(sharedEnvironment, biz.UpdateEnvironmentCmd{
		ID:      sharedEnvironment.ID,
		CPUPool: &cpu,
	})
	require.NoError(t, err)
	require.False(t, shared.DividedCPUPoolShrank())
}

func TestResolveEnvironmentUpdate_CopiesMemoryValues(t *testing.T) {
	currentMemory := int64(1024)
	updatedMemory := int64(2048)
	environment := newUpdatableEnvironment(appdeploy.EnvironmentModeShared)
	environment.MaxMemoryMiB = &currentMemory

	change, err := biz.ResolveEnvironmentUpdate(environment, biz.UpdateEnvironmentCmd{
		ID:           environment.ID,
		MaxMemoryMiB: &updatedMemory,
	})
	require.NoError(t, err)

	currentMemory = 4096
	updatedMemory = 8192
	require.Equal(t, int64(1024), *change.From.MaxMemoryMiB)
	require.Equal(t, int64(2048), *change.To.MaxMemoryMiB)
	require.NotSame(t, change.From.MaxMemoryMiB, change.To.MaxMemoryMiB)
}

func newUpdatableEnvironment(mode appdeploy.EnvironmentMode) biz.Environment {
	return biz.Environment{
		ID:      uuid.New(),
		Name:    "prod",
		Mode:    mode,
		Backend: appdeploy.EnvironmentBackendKubernetes,
		CPUPool: mustMilliCPU(2),
	}
}

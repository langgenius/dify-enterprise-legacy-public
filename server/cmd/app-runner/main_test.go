package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRootCommandSeparatesManagedAndDebugStart(t *testing.T) {
	root := newRootCommand()

	server, _, err := root.Find([]string{"server", "start"})
	require.NoError(t, err)
	require.Equal(t, "start", server.Name())

	debug, _, err := root.Find([]string{"debug", "start"})
	require.NoError(t, err)
	require.Equal(t, "start", debug.Name())

	for _, command := range root.Commands() {
		require.NotEqual(t, "join", command.Name())
	}
}

func TestAppRunnerIDFromEnvRequiresUUID(t *testing.T) {
	t.Setenv("APP_RUNNER_ID", "")
	_, err := appRunnerIDFromEnv()
	require.ErrorContains(t, err, "APP_RUNNER_ID must be a UUID")

	t.Setenv("APP_RUNNER_ID", "11111111-1111-4111-8111-111111111111")
	id, err := appRunnerIDFromEnv()
	require.NoError(t, err)
	require.Equal(t, "11111111-1111-4111-8111-111111111111", id)
}

func TestAppRunnerProcessIdentity(t *testing.T) {
	root := newRootCommand()
	require.Equal(t, "apprunner", root.Name())

	info := appRunnerServiceInfo()
	require.Equal(t, "langgenius/apprunner", info.Name)
	require.Equal(t, Version, info.Version)
}

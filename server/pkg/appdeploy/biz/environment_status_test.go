package biz

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

// TestEnvironmentTransitions pins the status contract. A diff here means the
// state machine changed, which is a design decision, not an implementation
// detail — update the table and the docs together.
func TestEnvironmentTransitions(t *testing.T) {
	all := []appdeploy.EnvironmentStatus{
		appdeploy.EnvironmentStatusPending,
		appdeploy.EnvironmentStatusReady,
		appdeploy.EnvironmentStatusFailed,
		appdeploy.EnvironmentStatusDeleting,
	}
	allowed := map[appdeploy.EnvironmentStatus]map[appdeploy.EnvironmentStatus]bool{
		appdeploy.EnvironmentStatusPending: {
			appdeploy.EnvironmentStatusReady:    true,
			appdeploy.EnvironmentStatusFailed:   true,
			appdeploy.EnvironmentStatusDeleting: true,
		},
		appdeploy.EnvironmentStatusReady: {
			appdeploy.EnvironmentStatusDeleting: true,
		},
		appdeploy.EnvironmentStatusFailed: {
			appdeploy.EnvironmentStatusPending:  true,
			appdeploy.EnvironmentStatusDeleting: true,
		},
		appdeploy.EnvironmentStatusDeleting: {},
	}

	for _, from := range all {
		for _, to := range all {
			assert.Equalf(t, allowed[from][to], environmentCanTransition(from, to),
				"transition %s -> %s", from, to)
		}
	}
	assert.False(t, environmentCanTransition("", appdeploy.EnvironmentStatusReady))
	assert.False(t, environmentCanTransition(appdeploy.EnvironmentStatusPending, ""))
}

// The table only describes the state machine for as long as nothing writes
// status behind its back. Pin the writers: a new one fails here, which is the
// moment to decide whether it belongs in environmentTransitions.
func TestEnvironmentStatusWritersAreDocumented(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "resolve test path")
	appdeployRoot := filepath.Dir(filepath.Dir(thisFile))

	// Files allowed to name each way of writing Environment.Status.
	writers := map[string][]string{
		// The version-fenced writer: declared, called, implemented.
		"CASStatus(": {
			"biz/environment.go",
			"biz/environment_status.go",
			"data/environment.go",
		},
		"SetStatus(appdeploy.EnvironmentStatusDeleting": {
			"data/environment_deletion.go",
		},
	}

	for symbol, allowed := range writers {
		found := sourceFilesContaining(t, appdeployRoot, symbol)
		assert.ElementsMatchf(t, allowed, found,
			"%q writers changed; update environmentTransitions and its comment if the state machine grew", symbol)
	}
}

// sourceFilesContaining returns the non-test Go files under root that mention
// symbol, as paths relative to root.
func sourceFilesContaining(t *testing.T, root, symbol string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(content), symbol) {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			found = append(found, relative)
		}
		return nil
	})
	require.NoError(t, err)
	return found
}

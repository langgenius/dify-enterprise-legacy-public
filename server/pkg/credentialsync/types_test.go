package credentialsync

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Pins the literal key names. They are a wire contract with an external
// producer; renaming them unilaterally silently forks producer and consumer
// onto different Redis lists.
func TestWorkspaceSyncKeys_PinNames(t *testing.T) {
	assert.Equal(t, "enterprise:workspace:sync:queue", WorkspaceSyncQueue)
	assert.Equal(t, "enterprise:workspace:sync:processing", WorkspaceSyncProcessing)
	assert.Equal(t, "enterprise:workspace:sync:dlq", WorkspaceSyncDLQ)
}

func TestWorkspaceSyncKeys_AreDistinct(t *testing.T) {
	keys := []string{WorkspaceSyncQueue, WorkspaceSyncProcessing, WorkspaceSyncDLQ}
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		assert.Falsef(t, seen[k], "duplicate key %q", k)
		seen[k] = true
	}
}

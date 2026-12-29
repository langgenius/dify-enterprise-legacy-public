package membersync

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Pins the literal key names. They are a wire contract with an external
// producer; renaming them unilaterally silently forks producer and consumer
// onto different Redis lists.
func TestMemberSyncKeys_PinNames(t *testing.T) {
	assert.Equal(t, "enterprise:member:sync:queue", MemberSyncQueue)
	assert.Equal(t, "enterprise:member:sync:processing", MemberSyncProcessing)
	assert.Equal(t, "enterprise:member:sync:dlq", MemberSyncDLQ)
}

func TestMemberSyncKeys_AreDistinct(t *testing.T) {
	keys := []string{MemberSyncQueue, MemberSyncProcessing, MemberSyncDLQ}
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		assert.Falsef(t, seen[k], "duplicate key %q", k)
		seen[k] = true
	}
}

package pluginsync

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Hash-tag pins queue / processing / dlq onto a single Redis Cluster slot so
// RPOPLPUSH and other multi-key commands across them stay within one slot.
// See types.go for the rationale and producer/consumer call sites.
func TestPluginSyncKeys_UseExpectedHashTag(t *testing.T) {
	const prefix = "{enterprise:plugin:sync}:"
	for _, k := range []string{PluginSyncQueue, PluginSyncProcessing, PluginSyncDLQ} {
		assert.Truef(t, strings.HasPrefix(k, prefix),
			"%q must start with %q so the hash-tag routes the key", k, prefix)
	}
}

func TestPluginSyncKeys_AreDistinct(t *testing.T) {
	keys := []string{PluginSyncQueue, PluginSyncProcessing, PluginSyncDLQ}
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		assert.Falsef(t, seen[k], "duplicate key %q", k)
		seen[k] = true
	}
}

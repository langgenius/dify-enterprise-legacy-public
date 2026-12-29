package plugincrd

import (
	"github.com/stretchr/testify/assert"
	"testing"
	"time"
)

func TestTaskQueue(t *testing.T) {
	watcher := PluginWatcher{
		q: &priorityQueue{data: make([]*Observation, 0)},
	}
	watcher.push(&Observation{
		nextCheck: time.Now().Add(time.Second),
	})
	watcher.push(&Observation{
		nextCheck: time.Now(),
	})
	watcher.push(&Observation{
		nextCheck: time.Now().Add(4 * time.Second),
	})
	watcher.push(&Observation{
		nextCheck: time.Now().Add(2 * time.Second),
	})
	assert.True(t, watcher.pop().nextCheck.Before(watcher.pop().nextCheck))
	assert.True(t, watcher.pop().nextCheck.Before(watcher.pop().nextCheck))
}

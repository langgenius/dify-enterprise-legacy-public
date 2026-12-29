package plugincrd

import (
	"errors"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

// FindLatest instance by creation timestamp
// WARN: this is temporary solution for finding active plugin instance,
// which should be properly implemented in the future.
func FindLatest(dps []*plugincrdv1.DifyPlugin) (*plugincrdv1.DifyPlugin, error) {
	if len(dps) == 0 {
		return nil, errors.New("no plugin instances found")
	}
	latest := dps[0]
	for _, dp := range dps {
		if dp.ObjectMeta.CreationTimestamp.Time.After(latest.ObjectMeta.CreationTimestamp.Time) {
			latest = dp
		}
	}
	return latest, nil
}

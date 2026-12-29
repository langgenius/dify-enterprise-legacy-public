package enterpriseclient

import (
	"testing"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

func TestProtoGroupLimitsReadsLimitsField(t *testing.T) {
	group := &v1.InnerGroupConfig{
		Enabled: true,
		Limits: []*v1.LimitConfig{
			{Type: v1.LimitType_LIMIT_TYPE_RPM, Threshold: 10, Action: v1.LimitAction_LIMIT_ACTION_BLOCK, Reached: true},
			{Type: v1.LimitType_LIMIT_TYPE_CONCURRENCY, Threshold: 3, Action: v1.LimitAction_LIMIT_ACTION_TRACK, Reached: true},
			{Type: v1.LimitType_LIMIT_TYPE_TOKEN, Action: v1.LimitAction_LIMIT_ACTION_BLOCK, Reached: true},
		},
	}

	limits := protoGroupLimits(group)
	if len(limits) != 3 {
		t.Fatalf("protoGroupLimits() len = %d, want 3", len(limits))
	}
	if limits[0].Type != v1.LimitType_LIMIT_TYPE_RPM || limits[0].Threshold != 10 || !limits[0].Reached {
		t.Fatalf("limits[0] = %#v, want reached rpm limit with threshold 10", limits[0])
	}
	if limits[1].Type != v1.LimitType_LIMIT_TYPE_CONCURRENCY || limits[1].Action != v1.LimitAction_LIMIT_ACTION_TRACK {
		t.Fatalf("limits[1] = %#v, want tracked concurrency limit", limits[1])
	}
	if limits[2].Type != v1.LimitType_LIMIT_TYPE_TOKEN || limits[2].Action != v1.LimitAction_LIMIT_ACTION_BLOCK || !limits[2].Reached {
		t.Fatalf("limits[2] = %#v, want reached token limit", limits[2])
	}
}

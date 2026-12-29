package enforcement

import (
	"testing"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

func TestDeriveLimitStatus(t *testing.T) {
	tests := []struct {
		name    string
		limit   int32
		reached bool
		want    v1.LimitStatus
	}{
		{"no limit", 0, false, v1.LimitStatus_LIMIT_STATUS_NA},
		{"limit set not reached", 100, false, v1.LimitStatus_LIMIT_STATUS_NORMAL},
		{"limit set reached", 100, true, v1.LimitStatus_LIMIT_STATUS_THROTTLED},
		{"zero limit reached flag ignored", 0, true, v1.LimitStatus_LIMIT_STATUS_NA},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DeriveLimitStatus(tc.limit, tc.reached)
			if got != tc.want {
				t.Fatalf("DeriveLimitStatus(%d, %v) = %v, want %v", tc.limit, tc.reached, got, tc.want)
			}
		})
	}
}

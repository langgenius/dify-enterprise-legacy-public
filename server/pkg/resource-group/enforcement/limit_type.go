package enforcement

import v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"

type Limit struct {
	Type      v1.LimitType
	Threshold int64
	Action    v1.LimitAction
	Reached   bool
}

func DeriveLimitStatus(limit int32, reached bool) v1.LimitStatus {
	if limit <= 0 {
		return v1.LimitStatus_LIMIT_STATUS_NA
	}
	if reached {
		return v1.LimitStatus_LIMIT_STATUS_THROTTLED
	}
	return v1.LimitStatus_LIMIT_STATUS_NORMAL
}

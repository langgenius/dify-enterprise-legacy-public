package service

import (
	"math"

	"github.com/go-kratos/kratos/v3/errors"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

func cpuMillicoresToProto(cpu appdeploy.MilliCPU) (int32, error) {
	if cpu < 0 || cpu > math.MaxInt32 {
		return 0, errors.InternalServer(
			v1.ErrorReason_APPDEPLOY_INTERNAL.String(),
			"cpu value exceeds the API range",
		)
	}
	return int32(cpu), nil
}

package biz

import (
	"os"
	"strconv"
)

const envRBACEnabled = "RBAC_ENABLED"

func IsRBACEnabled() bool {
	enabled, err := strconv.ParseBool(os.Getenv(envRBACEnabled))
	if err != nil {
		return false
	}
	return enabled
}

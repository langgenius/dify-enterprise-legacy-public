package v1_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
)

func TestEnvironmentCPUQuotaUsesMillicores(t *testing.T) {
	file := (&v1.LimitFields{}).ProtoReflect().Descriptor().ParentFile()
	limits := file.Messages().ByName("LimitFields")
	quotaField := limits.Fields().ByName("environment_cpu_quota")
	require.NotNil(t, quotaField)
	require.Nil(t, limits.Fields().ByName("app_runner_env_cpus"))
	require.Equal(t, protoreflect.FieldNumber(3), quotaField.Number())
	require.Equal(t, protoreflect.MessageKind, quotaField.Kind())
	require.Equal(t, protoreflect.Name("CPUResourceQuota"), quotaField.Message().Name())

	quota := file.Messages().ByName("CPUResourceQuota")
	require.Equal(t, protoreflect.Int32Kind, quota.Fields().ByName("used_millicores").Kind())
	require.Equal(t, protoreflect.Int32Kind, quota.Fields().ByName("limit_millicores").Kind())
	require.Nil(t, quota.Fields().ByName("enabled"))
}

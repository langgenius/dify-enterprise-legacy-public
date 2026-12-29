package conf_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
)

func TestDataEnterpriseClientFieldIsReserved(t *testing.T) {
	data := (&conf.Data{}).ProtoReflect().Descriptor()
	require.Nil(t, data.Fields().ByName("enterprise_client"))
	for i := 0; i < data.Fields().Len(); i++ {
		require.NotEqual(t, protoreflect.FieldNumber(11), data.Fields().Get(i).Number())
	}
	require.True(t, data.ReservedRanges().Has(11))
	require.True(t, data.ReservedNames().Has("enterprise_client"))
}

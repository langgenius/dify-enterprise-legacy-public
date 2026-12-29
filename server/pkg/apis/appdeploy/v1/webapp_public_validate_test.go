package v1_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
)

func TestGetWebAppPassportRequestValidatesPublicUserID(t *testing.T) {
	t.Parallel()

	require.NoError(t, (&v1.GetWebAppPassportRequest{AppCode: "app-code"}).Validate())
	require.NoError(t, (&v1.GetWebAppPassportRequest{
		AppCode: "app-code",
		UserId:  "custom-user-123",
	}).Validate())
	require.Error(t, (&v1.GetWebAppPassportRequest{
		AppCode: "app-code",
		UserId:  strings.Repeat("x", 256),
	}).Validate())
}

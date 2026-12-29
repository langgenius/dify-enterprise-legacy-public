package dispenser

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

func TestWebAppAccessUpdateIsRecordedOnlyWhenSaved(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		want   int
	}{
		{name: "saved", status: http.StatusOK, want: 1},
		{name: "refused", status: http.StatusForbidden},
		{name: "never answered"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logs, _ := processForTest(&biz.LogEntry{
				Method:       httpUtils.HTTP_METHOD_PUT,
				Path:         "/console/api/apps/" + testResourceID.String() + "/webapp-access",
				Request:      []byte(`{"access_mode":"public"}`),
				ResponseCode: tt.status,
				UserID:       testCreatorID.String(),
				UserName:     testMemberName,
			})

			require.Len(t, logs, tt.want)
			for _, log := range logs {
				require.Equal(t, v1.AuditOperationType_OPERATION_TYPE_APP_MODIFY_WEB_APP_ACCESS_MODE_PERMISSIONS, log.OperationType)
				require.Equal(t, testResourceID, log.ResourceID)
				require.Equal(t, testCreatorID, log.OperatorID)
			}
		})
	}
}

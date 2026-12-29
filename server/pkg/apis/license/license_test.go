package license

import (
	b64 "encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAppRunnerEnvCPULimit(t *testing.T) {
	tests := []struct {
		name    string
		lic     License
		want    int
		cause   error
		wantErr string
	}{
		{
			name: "licensed value",
			lic:  License{Limits: &LimitFields{AppRunnerEnvCPUs: 8}},
			want: 8,
		},
		{
			name: "default value",
			lic:  License{Limits: &LimitFields{}},
			want: defaultAppRunnerEnvCPUCores,
		},
		{
			name:  "missing limits",
			lic:   License{},
			cause: ErrAppRunnerEnvCPULimitAbsent,
		},
		{
			name:    "negative value",
			lic:     License{Limits: &LimitFields{AppRunnerEnvCPUs: -1}},
			wantErr: "app-runner environment CPU limit must not be negative",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limit, err := AppRunnerEnvCPULimit(tt.lic)
			if tt.cause != nil {
				require.True(t, errors.Is(err, tt.cause))
				return
			}
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, limit)
		})
	}
}

func TestStringToOfflineCode(t *testing.T) {
	lic := License{
		UUID:      uuid.New(),
		ExpireAt:  time.Now(),
		ClusterID: "testclusterid",
		Product:   "testproductid",
		Limits: &LimitFields{
			WorkspaceMembers: 10,
			Workspaces:       10,
		},
	}

	offlineCode := OfflineCode{
		License: lic,
		Sign:    []byte("this is a test sign"),
	}
	ocStr, err := offlineCode.String()
	assert.Nil(t, err)

	parsedOC, _, err := StringToOfflineCode(ocStr)
	assert.Nil(t, err)

	assert.Equal(t, lic.UUID, parsedOC.License.UUID)
	assert.Equal(t, []byte("this is a test sign"), parsedOC.Sign)
}

func TestStringToOfflineCodePreservesUnknownLimitKeys(t *testing.T) {
	payload := `{"uuid":"6f1f2f3a-8a4b-4c5d-9e6f-7a8b9c0d1e2f","expireAt":"2030-01-01T00:00:00Z","clusterID":"testclusterid","product":"DIFY_ENTERPRISE_SEAT","limits":{"workspaces":1,"licensedSeats":10,"futureField":7}}`
	raw := append(append([]byte(payload), []byte(":::")...), []byte("sig")...)
	encoded := b64.StdEncoding.EncodeToString(raw)

	parsedOC, licStr, err := StringToOfflineCode(encoded)
	assert.Nil(t, err)

	// Signature verification runs against the original payload bytes; any
	// re-marshalling here would break licenses carrying fields this binary
	// does not know about yet.
	assert.Equal(t, payload, string(licStr))
	assert.Equal(t, LICENSE_PRODUCT_SEAT, parsedOC.License.Product)
	assert.Equal(t, 10, parsedOC.License.Limits.LicensedSeats)
}

func TestSeatLicenseOfflineCodeRoundTrip(t *testing.T) {
	lic := License{
		UUID:      uuid.New(),
		ExpireAt:  time.Now(),
		ClusterID: "testclusterid",
		Product:   LICENSE_PRODUCT_SEAT,
		Limits: &LimitFields{
			Workspaces:    1,
			LicensedSeats: 10,
		},
	}

	offlineCode := OfflineCode{
		License: lic,
		Sign:    []byte("this is a test sign"),
	}
	ocStr, err := offlineCode.String()
	assert.Nil(t, err)

	parsedOC, _, err := StringToOfflineCode(ocStr)
	assert.Nil(t, err)

	assert.Equal(t, lic.UUID, parsedOC.License.UUID)
	assert.Equal(t, LICENSE_PRODUCT_SEAT, parsedOC.License.Product)
	assert.Equal(t, 10, parsedOC.License.Limits.LicensedSeats)
	assert.Equal(t, []byte("this is a test sign"), parsedOC.Sign)
}

package biz

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
)

func TestNewSSOHTTPClient_UsesProxyFromEnvironment(t *testing.T) {
	tr := newSSOHTTPClient(false, time.Second).Transport.(*http.Transport)

	require.NotNil(t, tr.Proxy)
	require.Equal(t,
		reflect.ValueOf(http.ProxyFromEnvironment).Pointer(),
		reflect.ValueOf(tr.Proxy).Pointer(),
	)
}

func TestSSOHTTPTimeout(t *testing.T) {
	cases := []struct {
		name string
		in   *conf.Server_Enterprise
		want time.Duration
	}{
		{"unset", &conf.Server_Enterprise{}, defaultSSOHTTPTimeout},
		{"zero", &conf.Server_Enterprise{SsoHttpTimeout: durationpb.New(0)}, defaultSSOHTTPTimeout},
		{"configured", &conf.Server_Enterprise{SsoHttpTimeout: durationpb.New(45 * time.Second)}, 45 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ssoHTTPTimeout(tc.in))
		})
	}
}

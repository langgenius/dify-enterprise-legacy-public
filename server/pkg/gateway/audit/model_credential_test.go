package audit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/util/mq"
	"github.com/stretchr/testify/require"
)

type modelCredentialAuditQueue struct {
	mq.MQClient
	events chan []byte
}

func (q modelCredentialAuditQueue) Publish(_ string, data []byte) error {
	q.events <- data
	return nil
}

func TestCredentialAuditOmitsRequestAndErrorBodies(t *testing.T) {
	for _, path := range []string{"/admin-api/v1/model-credential-jobs", "/admin-api/v1/tool-credential-jobs"} {
		t.Run(path, func(t *testing.T) { testCredentialAuditOmitsBodies(t, path) })
	}
}

func testCredentialAuditOmitsBodies(t *testing.T, path string) {
	for _, status := range []int{http.StatusAccepted, http.StatusBadRequest} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			const secret = "example-model-secret"
			const payload = `{"credentials":{"api_key":"example-model-secret"}}`
			queue := modelCredentialAuditQueue{events: make(chan []byte, 1)}
			middleware := &Middleware{worker: &mq.Producer{MQ: queue, ShardCount: 1, Prefix: "audit-test"}}
			request := httptest.NewRequest(http.MethodPost, path+"?secret="+secret, strings.NewReader(payload))
			response := httptest.NewRecorder()

			err := middleware.ServeHTTP(response, request, caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					return err
				}
				require.Equal(t, payload, string(body))
				w.WriteHeader(status)
				if status == http.StatusAccepted {
					_, _ = w.Write([]byte(`{"job_id":"job-id"}`))
				} else {
					_, _ = w.Write([]byte(secret))
				}
				return nil
			}))
			require.NoError(t, err)
			require.Equal(t, status, response.Code)
			select {
			case raw := <-queue.events:
				var event events.AuditEntryV1
				require.NoError(t, json.Unmarshal(raw, &event))
				require.Empty(t, event.Request)
				require.Empty(t, event.Query)
				require.NotContains(t, string(event.Response), secret)
				if status == http.StatusAccepted {
					require.Contains(t, string(event.Response), "job-id")
				} else {
					require.Empty(t, event.Response)
				}
			case <-time.After(time.Second):
				t.Fatal("audit event was not recorded")
			}
		})
	}
}

func TestEnterpriseCredentialAuditOmitsSearchAndDirectory(t *testing.T) {
	const directory = `{"credentials":[{"credential_name":"sensitive-name"}]}`
	queue := modelCredentialAuditQueue{events: make(chan []byte, 1)}
	middleware := &Middleware{worker: &mq.Producer{MQ: queue, ShardCount: 1, Prefix: "audit-test"}}
	req := httptest.NewRequest(http.MethodGet, "/admin-api/v1/credentials?keyword=sensitive-search", nil)
	response := httptest.NewRecorder()
	err := middleware.ServeHTTP(response, req, caddyhttp.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		require.Equal(t, "sensitive-search", r.URL.Query().Get("keyword"))
		_, err := w.Write([]byte(directory))
		return err
	}))
	require.NoError(t, err)
	require.Equal(t, directory, response.Body.String())
	select {
	case raw := <-queue.events:
		var event events.AuditEntryV1
		require.NoError(t, json.Unmarshal(raw, &event))
		require.Equal(t, "/admin-api/v1/credentials", event.Path)
		require.EqualValues(t, http.StatusOK, event.StatusCode)
		require.Empty(t, event.Query)
		require.Empty(t, event.Request)
		require.Empty(t, event.Response)
	case <-time.After(time.Second):
		t.Fatal("audit event was not recorded")
	}
}

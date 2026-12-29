package dispenser

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRadixRouterMatch(t *testing.T) {
	cases := []struct {
		name          string
		pattern       string
		method        httpUtils.HTTPMethod
		requestMethod httpUtils.HTTPMethod
		path          string
		expectParams  map[string]string
		expectMatch   bool
		extraRegister func(r *RadixRouter)
	}{
		{
			name:          "static route",
			pattern:       "^/console/api/apps$",
			method:        httpUtils.HTTP_METHOD_GET,
			requestMethod: httpUtils.HTTP_METHOD_GET,
			path:          "/console/api/apps",
			expectMatch:   true,
		},
		{
			name:          "parameter route",
			pattern:       "^/console/api/apps/(?P<app_id>[0-9a-f\\-]+)/api-keys$",
			method:        httpUtils.HTTP_METHOD_GET,
			requestMethod: httpUtils.HTTP_METHOD_GET,
			path:          "/console/api/apps/abcd-1234/api-keys",
			expectMatch:   true,
			expectParams: map[string]string{
				"app_id": "abcd-1234",
			},
		},
		{
			name:          "double slash normalization",
			pattern:       "^//console//api//status$",
			method:        httpUtils.HTTP_METHOD_POST,
			requestMethod: httpUtils.HTTP_METHOD_POST,
			path:          "/console/api/status",
			expectMatch:   true,
		},
		{
			name:          "percent encoded parameter",
			pattern:       "^/scim/v2/Users/(?P<user_id>[^/]+)$",
			method:        httpUtils.HTTP_METHOD_GET,
			requestMethod: httpUtils.HTTP_METHOD_GET,
			path:          "/scim/v2/Users/%E3%81%82%20value%2Finner",
			expectMatch:   true,
			expectParams: map[string]string{
				"user_id": "あ value/inner",
			},
		},
		{
			name:          "optional query portion stripped",
			pattern:       "^/console/api/datasets/(?P<dataset_id>[a-zA-Z0-9-]+)/documents(?:\\?document_id=([a-zA-Z0-9-]+))?$",
			method:        httpUtils.HTTP_METHOD_DELETE,
			requestMethod: httpUtils.HTTP_METHOD_DELETE,
			path:          "/console/api/datasets/my-dataset/documents",
			expectMatch:   true,
			expectParams: map[string]string{
				"dataset_id": "my-dataset",
			},
		},
		{
			name:          "method mismatch",
			pattern:       "^/console/api/apps$",
			method:        httpUtils.HTTP_METHOD_POST,
			requestMethod: httpUtils.HTTP_METHOD_GET,
			path:          "/console/api/apps",
			expectMatch:   false,
		},
		{
			name:          "parameter rename for different method",
			pattern:       "^/console/api/apps/(?P<resource_id>[0-9a-f\\-]+)/api-keys/(?P<key_id>[0-9a-f\\-]+)$",
			method:        httpUtils.HTTP_METHOD_DELETE,
			requestMethod: httpUtils.HTTP_METHOD_DELETE,
			path:          "/console/api/apps/app-1/api-keys/key-1",
			expectMatch:   true,
			expectParams: map[string]string{
				"resource_id": "app-1",
				"key_id":      "key-1",
			},
			extraRegister: func(r *RadixRouter) {
				r.Register(
					httpUtils.HTTP_METHOD_GET,
					"^/console/api/apps/(?P<app_id>[0-9a-f\\-]+)/api-keys$",
					func(entry *biz.LogEntry, deps *biz.AuditHandlerToolBox, ctx context.Context) {},
				)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := NewRadixRouter()
			logger := newTestLogger()

			if tc.extraRegister != nil {
				tc.extraRegister(router)
			}

			var invoked bool
			router.Register(tc.method, tc.pattern, func(entry *biz.LogEntry, deps *biz.AuditHandlerToolBox, ctx context.Context) {
				invoked = true
			})

			entry := &biz.LogEntry{
				Method: tc.requestMethod,
				Path:   tc.path,
			}

			handler, err := router.Match(entry, logger)
			if !tc.expectMatch {
				if err == nil {
					t.Fatalf("expected no match for %s", tc.name)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if handler == nil {
				t.Fatalf("expected handler for %s", tc.name)
			}

			handler(entry, nil, context.Background())
			if !invoked {
				t.Fatalf("handler not invoked for %s", tc.name)
			}

			if len(tc.expectParams) > 0 {
				if len(entry.PathParams) != len(tc.expectParams) {
					t.Fatalf("expected params %v, got %v", tc.expectParams, entry.PathParams)
				}
				for k, v := range tc.expectParams {
					if entry.PathParams[k] != v {
						t.Fatalf("param %s expected %s, got %s", k, v, entry.PathParams[k])
					}
				}
			}
		})
	}
}

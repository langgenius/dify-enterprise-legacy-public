package audit_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/gateway/audit"
	"github.com/stretchr/testify/assert"
)

func TestMethodFilter_Filter(t *testing.T) {
	tests := []struct {
		name      string
		method    string
		whitelist []string
		want      bool
	}{
		{
			name:      "method in whitelist",
			method:    "GET",
			whitelist: []string{"GET", "POST"},
			want:      true,
		},
		{
			name:      "method not in whitelist",
			method:    "PUT",
			whitelist: []string{"GET", "POST"},
			want:      false,
		},
		{
			name:      "empty whitelist",
			method:    "GET",
			whitelist: []string{},
			want:      false,
		},
		{
			name:      "PATCH method in whitelist",
			method:    "PATCH",
			whitelist: []string{"GET", "POST", "PATCH"},
			want:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := audit.MethodFilter{WhiteList: tt.whitelist}
			req := &http.Request{Method: tt.method}
			got := f.Filter(req)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPrefixFilter_Filter(t *testing.T) {
	tests := []struct {
		name      string
		path      string
		whitelist []string
		want      bool
	}{
		{
			name:      "path has prefix in whitelist",
			path:      "/console/api/test",
			whitelist: []string{"/console/api/"},
			want:      true,
		},
		{
			name:      "path has no prefix in whitelist",
			path:      "/api/test",
			whitelist: []string{"/console/api/"},
			want:      false,
		},
		{
			name:      "empty whitelist",
			path:      "/test",
			whitelist: []string{},
			want:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := audit.PrefixFilter{WhiteList: tt.whitelist}
			req := &http.Request{URL: &url.URL{Path: tt.path}}
			got := f.Filter(req)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestApiFilter_Filter(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		rules  []audit.Apis
		want   bool
	}{
		{
			name:   "matches rule with wildcard method",
			method: "GET",
			path:   "/console/api/datasets/test",
			rules: []audit.Apis{
				{
					Name:    "datasetApi",
					Methods: []string{"*"},
					Prefix:  "/console/api/datasets",
				},
			},
			want: true,
		},
		{
			name:   "matches rule with specific method",
			method: "POST",
			path:   "/console/api/apps/test",
			rules: []audit.Apis{
				{
					Name:    "appsApi",
					Methods: []string{"POST"},
					Prefix:  "/console/api/apps",
				},
			},
			want: true,
		},
		{
			name:   "no matching rule",
			method: "PUT",
			path:   "/api/other",
			rules: []audit.Apis{
				{
					Name:    "datasetApi",
					Methods: []string{"GET"},
					Prefix:  "/console/api/datasets",
				},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := audit.ApiFilter{Rules: tt.rules}
			req := &http.Request{
				Method: tt.method,
				URL:    &url.URL{Path: tt.path},
			}
			got := f.Filter(req)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestChain_Exec(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		path    string
		filters []audit.Filter
		want    bool
	}{
		{
			name:   "all filters pass",
			method: "GET",
			path:   "/console/api/datasets/test",
			filters: []audit.Filter{
				audit.MethodFilter{WhiteList: []string{"GET"}},
				audit.PrefixFilter{WhiteList: []string{"/console/api/"}},
				audit.ApiFilter{Rules: []audit.Apis{
					{
						Name:    "datasetApi",
						Methods: []string{"*"},
						Prefix:  "/console/api/datasets",
					},
				}},
			},
			want: true,
		},
		{
			name:   "one filter fails",
			method: "PUT",
			path:   "/console/api/datasets/test",
			filters: []audit.Filter{
				audit.MethodFilter{WhiteList: []string{"GET"}},
				audit.PrefixFilter{WhiteList: []string{"/console/api/"}},
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chain := audit.Chain{Filters: tt.filters}
			req := &http.Request{
				Method: tt.method,
				URL:    &url.URL{Path: tt.path},
			}
			got := chain.Exec(req)
			assert.Equal(t, tt.want, got)
		})
	}
}

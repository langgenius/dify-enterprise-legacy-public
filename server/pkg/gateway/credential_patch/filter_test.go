package credentialpatch

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/credentialregistry"
)

func TestMatchPatternsWithMethods(t *testing.T) {
	tests := []struct {
		name          string
		path          string
		method        string
		expectedMatch bool
		expectedType  credentialregistry.PatternType
		expectedVars  map[string]string
	}{
		{
			name:          "ToolProvider GET request should match",
			path:          "/console/api/workspaces/current/tool-provider/builtin/openai/credential/info",
			method:        http.MethodGet,
			expectedMatch: true,
			expectedType:  credentialregistry.PatternTypeToolProvider,
			expectedVars:  map[string]string{"provider": "openai"},
		},
		{
			name:          "ToolProvider POST request should not match",
			path:          "/console/api/workspaces/current/tool-provider/builtin/openai/credential/info",
			method:        http.MethodPost,
			expectedMatch: false,
			expectedType:  credentialregistry.PatternTypeUnknown,
			expectedVars:  nil,
		},
		{
			name:          "ModelProvider GET request should match",
			path:          "/console/api/workspaces/current/model-providers",
			method:        http.MethodGet,
			expectedMatch: true,
			expectedType:  credentialregistry.PatternTypeModelProvider,
			expectedVars:  map[string]string{},
		},
		{
			name:          "ModelProvider PUT request should not match",
			path:          "/console/api/workspaces/current/model-providers",
			method:        http.MethodPut,
			expectedMatch: false,
			expectedType:  credentialregistry.PatternTypeUnknown,
			expectedVars:  nil,
		},
		{
			name:          "LoadBalancing GET request should match",
			path:          "/console/api/workspaces/current/model-providers/anthropic/models/credentials",
			method:        http.MethodGet,
			expectedMatch: true,
			expectedType:  credentialregistry.PatternTypeLoadBalancing,
			expectedVars:  map[string]string{"provider": "anthropic"},
		},
		{
			name:          "LoadBalancing DELETE request should not match",
			path:          "/console/api/workspaces/current/model-providers/anthropic/models/credentials",
			method:        http.MethodDelete,
			expectedMatch: false,
			expectedType:  credentialregistry.PatternTypeUnknown,
			expectedVars:  nil,
		},
		{
			name:          "Non-matching path should not match",
			path:          "/console/api/workspaces/current/some-other-endpoint",
			method:        http.MethodGet,
			expectedMatch: false,
			expectedType:  credentialregistry.PatternTypeUnknown,
			expectedVars:  nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &http.Request{
				Method: tt.method,
				URL:    &url.URL{Path: tt.path},
			}

			matched, patternType, ok := MatchPatterns(req)

			if ok != tt.expectedMatch {
				t.Errorf("MatchPatterns() match = %v, want %v", ok, tt.expectedMatch)
			}

			if patternType != tt.expectedType {
				t.Errorf("MatchPatterns() patternType = %v, want %v", patternType, tt.expectedType)
			}

			if tt.expectedVars != nil {
				if len(matched.Vars) != len(tt.expectedVars) {
					t.Errorf("MatchPatterns() vars length = %d, want %d", len(matched.Vars), len(tt.expectedVars))
				}
				for key, expectedValue := range tt.expectedVars {
					if actualValue, exists := matched.Vars[key]; !exists || actualValue != expectedValue {
						t.Errorf("MatchPatterns() vars[%s] = %v, want %v", key, actualValue, expectedValue)
					}
				}
			}
		})
	}
}

func TestIsMethodAllowed(t *testing.T) {
	tests := []struct {
		name            string
		requestMethod   string
		allowedMethods  []string
		expectedAllowed bool
	}{
		{
			name:            "Matching method should be allowed",
			requestMethod:   http.MethodGet,
			allowedMethods:  []string{http.MethodGet, http.MethodPost},
			expectedAllowed: true,
		},
		{
			name:            "Non-matching method should not be allowed",
			requestMethod:   http.MethodDelete,
			allowedMethods:  []string{http.MethodGet, http.MethodPost},
			expectedAllowed: false,
		},
		{
			name:            "Single allowed method should work",
			requestMethod:   http.MethodPut,
			allowedMethods:  []string{http.MethodPut},
			expectedAllowed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isMethodAllowed(tt.requestMethod, tt.allowedMethods)
			if result != tt.expectedAllowed {
				t.Errorf("isMethodAllowed() = %v, want %v", result, tt.expectedAllowed)
			}
		})
	}
}

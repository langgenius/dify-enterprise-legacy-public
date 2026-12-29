package dbextra

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseDbExtras(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectParts map[string]string
	}{
		{
			name:  "options only with one -c",
			input: "options=-c statement_timeout=5000",
			expectParts: map[string]string{
				"options": "-c statement_timeout=5000 -c timezone=UTC",
			},
		},
		{
			name:  "options with multiple -c and extra param",
			input: "options=-c statement_timeout=5000 -c idle_in_transaction_session_timeout=3000&sslmode=disable",
			expectParts: map[string]string{
				"options": "-c statement_timeout=5000 -c idle_in_transaction_session_timeout=3000 -c timezone=UTC",
				"sslmode": "disable",
			},
		},
		{
			name:  "no options but other key present",
			input: "application_name=myapp",
			expectParts: map[string]string{
				"application_name": "myapp",
				"options":          "-c timezone=UTC",
			},
		},
		{
			name:  "empty input",
			input: "",
			expectParts: map[string]string{
				"options": "-c timezone=UTC",
			},
		},
		{
			name:  "already has timezone=Asia/Shanghai",
			input: "options=-c timezone=Asia/Shanghai",
			expectParts: map[string]string{
				"options": "-c timezone=Asia/Shanghai -c timezone=UTC",
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			encoded, err := ParseDbExtras(test.input, "postgres")
			assert.Nil(t, err)
			decoded, err := url.ParseQuery(strings.ReplaceAll(encoded, "%20", "+"))
			if err != nil {
				t.Fatalf("invalid output from parseDbExtras: %s", encoded)
			}

			for k, want := range test.expectParts {
				got := decoded.Get(k)
				if got != want {
					t.Errorf("key %q mismatch: expected %q, got %q", k, want, got)
				}
			}
		})
	}
}

func TestParseDbExtrasMySQL(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		expectParts map[string]string
	}{
		{
			name:  "params only",
			input: "charset=utf8mb4&parseTime=true&loc=UTC",
			expectParts: map[string]string{
				"charset":   "utf8mb4",
				"parseTime": "true",
				"loc":       "UTC",
			},
		},
		{
			name:        "empty input",
			input:       "",
			expectParts: map[string]string{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			encoded, err := ParseDbExtras(test.input, "mysql")
			assert.Nil(t, err)
			decoded, err := url.ParseQuery(strings.ReplaceAll(encoded, "%20", "+"))
			if err != nil {
				t.Fatalf("invalid output from parseDbExtras: %s", encoded)
			}

			if len(test.expectParts) == 0 && len(decoded) != 0 {
				t.Errorf("expected empty params, got %v", decoded)
			}
			for k, want := range test.expectParts {
				got := decoded.Get(k)
				if got != want {
					t.Errorf("key %q mismatch: expected %q, got %q", k, want, got)
				}
			}
		})
	}
}

func TestParseQSL(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		keepBlank bool
		strict    bool
		maxFields int
		sep       string
		expected  map[string]string
		expectErr bool
	}{
		{
			name:     "normal query",
			query:    "a=1&b=2",
			expected: map[string]string{"a": "1", "b": "2"},
			sep:      "&",
		},
		{
			name:      "blank value skipped",
			query:     "a=1&b=",
			keepBlank: false,
			expected:  map[string]string{"a": "1"},
			sep:       "&",
		},
		{
			name:      "blank value kept",
			query:     "a=1&b=",
			keepBlank: true,
			expected:  map[string]string{"a": "1", "b": ""},
			sep:       "&",
		},
		{
			name:      "strict parsing error",
			query:     "a=1&b",
			strict:    true,
			expectErr: true,
			sep:       "&",
		},
		{
			name:      "max field exceeded",
			query:     "a=1&b=2&c=3",
			maxFields: 2,
			expectErr: true,
			sep:       "&",
		},
		{
			name:     "custom separator",
			query:    "x=1;y=2",
			expected: map[string]string{"x": "1", "y": "2"},
			sep:      ";",
		},
		{
			name:     "key decoding required",
			query:    "na%6De=John+Doe", // name=John Doe
			expected: map[string]string{"name": "John Doe"},
			sep:      "&",
		},
		{
			name:      "invalid percent encoding",
			query:     "a=%ZZ",
			expectErr: true,
			sep:       "&",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := parseQSL(test.query, test.keepBlank, test.strict, "utf-8", "replace", test.maxFields, test.sep)
			if test.expectErr {
				if err == nil {
					t.Errorf("expected error but got none")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(result, test.expected) {
				t.Errorf("expected: %v, got: %v", test.expected, result)
			}
		})
	}
}

func TestUnquotePlus(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		hasError bool
	}{
		{"hello+world", "hello world", false},
		{"a%20b", "a b", false},
		{"%E4%BD%A0%E5%A5%BD", "你好", false},
		{"100%25+sure", "100% sure", false},
		{"invalid%", "", true},
		{"normal", "normal", false},
	}

	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			output, err := unquotePlus(test.input)
			if test.hasError {
				if err == nil {
					t.Errorf("expected error, got none")
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				if output != test.expected {
					t.Errorf("expected: %q, got: %q", test.expected, output)
				}
			}
		})
	}
}

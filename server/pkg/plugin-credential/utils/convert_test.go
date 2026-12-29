package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMapToMapStringString(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]any
		expected map[string]string
	}{
		{
			name:     "nil map",
			input:    nil,
			expected: map[string]string{},
		},
		{
			name:     "empty map",
			input:    map[string]any{},
			expected: map[string]string{},
		},
		{
			name: "string values preserved correctly",
			input: map[string]any{
				"api_key": "SFlCUklEOjH85DL87hMslu3X",
				"secret":  "test-secret",
			},
			expected: map[string]string{
				"api_key": "SFlCUklEOjH85DL87hMslu3X",
				"secret":  "test-secret",
			},
		},
		{
			name: "nested map becomes empty string - safe for decrypt",
			input: map[string]any{
				"api_key": "valid-string",
				"nested":  map[string]any{"key": "value"},
			},
			expected: map[string]string{
				"api_key": "valid-string",
				"nested":  "", // empty string is safe - won't be decrypted
			},
		},
		{
			name: "base64 string not corrupted",
			input: map[string]any{
				"api_key": "SFlCUklEOjH85DL87hMslu3XAXslbQk7F8+Y3GbuJFPjw9sXFROqHJKKxKvQ/3dlj6lxhQjJHnN9",
			},
			expected: map[string]string{
				"api_key": "SFlCUklEOjH85DL87hMslu3XAXslbQk7F8+Y3GbuJFPjw9sXFROqHJKKxKvQ/3dlj6lxhQjJHnN9",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := MapToMapStringString(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestMapToMapStringString_DoesNotCorruptBase64(t *testing.T) {
	// This is the critical test - ensure base64 strings are not corrupted
	// Previously, fmt.Sprintf("%v", map) would produce "map[key:value]" which breaks base64
	input := map[string]any{
		"api_key": "SFlCUklEOjH85DL87hMslu3XAXslbQk7F8+Y3Gbu",
	}

	result := MapToMapStringString(input)

	// The value should be exactly the same, not "map[...]" or corrupted
	assert.Equal(t, "SFlCUklEOjH85DL87hMslu3XAXslbQk7F8+Y3Gbu", result["api_key"])
	assert.NotContains(t, result["api_key"], "map[", "Value should not be corrupted to map[...] format")
}

func TestMapStringStringToMap(t *testing.T) {
	tests := []struct {
		name     string
		input    map[string]string
		expected map[string]any
	}{
		{
			name:     "nil map",
			input:    nil,
			expected: map[string]any{},
		},
		{
			name:     "empty map",
			input:    map[string]string{},
			expected: map[string]any{},
		},
		{
			name: "string values",
			input: map[string]string{
				"api_key": "test-key",
				"secret":  "test-secret",
			},
			expected: map[string]any{
				"api_key": "test-key",
				"secret":  "test-secret",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := MapStringStringToMap(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

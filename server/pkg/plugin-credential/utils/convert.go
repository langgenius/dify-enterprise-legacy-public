package utils

import (
	"encoding/json"
	"log/slog"
)

// MapToMapStringString converts map[string]interface{} to map[string]string
func MapToMapStringString(m map[string]any) map[string]string {
	result := make(map[string]string)
	if m == nil {
		return result
	}

	// Log input for debugging
	for k, v := range m {
		slog.Debug("MapToMapStringString input",
			"key", k,
			"value_type", getTypeName(v),
			"value_preview", truncate(v, 50))
	}

	// JSON marshal then unmarshal to properly convert types
	data, err := json.Marshal(m)
	if err != nil {
		slog.Error("MapToMapStringString marshal failed", "error", err)
		return result
	}

	if err := json.Unmarshal(data, &result); err != nil {
		slog.Error("MapToMapStringString unmarshal failed", "error", err, "data", string(data))
	}

	// Log output for debugging
	for k, v := range result {
		slog.Debug("MapToMapStringString output",
			"key", k,
			"value_preview", truncate(v, 50))
	}

	return result
}

// MapStringStringToMap converts map[string]string to map[string]interface{}
func MapStringStringToMap(m map[string]string) map[string]any {
	result := make(map[string]any)
	if m == nil {
		return result
	}
	data, err := json.Marshal(m)
	if err != nil {
		return result
	}
	json.Unmarshal(data, &result)
	return result
}

func getTypeName(v any) string {
	if v == nil {
		return "nil"
	}
	switch v.(type) {
	case string:
		return "string"
	case map[string]any:
		return "map[string]interface{}"
	case []any:
		return "[]interface{}"
	case float64:
		return "float64"
	case bool:
		return "bool"
	default:
		return "unknown"
	}
}

func truncate(v any, maxLen int) string {
	s, ok := v.(string)
	if !ok {
		data, _ := json.Marshal(v)
		s = string(data)
	}
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

package biz

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidConversationVariableValueMatchesDifyTypes(t *testing.T) {
	tests := map[string]struct {
		valueType string
		value     any
		valid     bool
	}{
		"string":                    {valueType: "string", value: "value", valid: true},
		"string mismatch":           {valueType: "string", value: 1},
		"number":                    {valueType: "number", value: json.Number("1.5"), valid: true},
		"integer accepts float":     {valueType: "integer", value: 1.5, valid: true},
		"number rejects bool":       {valueType: "number", value: true},
		"boolean":                   {valueType: "boolean", value: false, valid: true},
		"object":                    {valueType: "object", value: map[string]any{"key": "value"}, valid: true},
		"file":                      {valueType: "file", value: map[string]any{"id": "file"}, valid: true},
		"file mismatch":             {valueType: "file", value: "file"},
		"array string":              {valueType: "array[string]", value: []any{"a", "b"}, valid: true},
		"array string mismatch":     {valueType: "array[string]", value: []any{"a", 2}},
		"array number":              {valueType: "array[number]", value: []any{1.0, json.Number("2")}, valid: true},
		"array number rejects bool": {valueType: "array[number]", value: []any{1.0, true}},
		"array object":              {valueType: "array[object]", value: []any{map[string]any{"a": 1}}, valid: true},
		"array file":                {valueType: "array[file]", value: []any{map[string]any{"id": "file"}}, valid: true},
		"array file mismatch":       {valueType: "array[file]", value: []any{map[string]any{"id": "file"}, "file"}},
		"array boolean":             {valueType: "array[boolean]", value: []any{true, false}, valid: true},
		"array any":                 {valueType: "array[any]", value: []any{"a", 1.0}, valid: true},
		"none":                      {valueType: "none", value: nil, valid: true},
		"unknown":                   {valueType: "unknown", value: "value"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.valid, validConversationVariableValue(test.valueType, test.value))
		})
	}
}

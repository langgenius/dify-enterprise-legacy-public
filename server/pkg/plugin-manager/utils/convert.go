package utils

import (
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

func MapToProtobufStruct(m map[string]any) (*structpb.Struct, error) {
	if m == nil {
		return nil, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	s := &structpb.Struct{}
	err = protojson.Unmarshal(b, s)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func ProtobufStructToMap(s *structpb.Struct) (map[string]any, error) {
	b, err := protojson.Marshal(s)
	if err != nil {
		return nil, err
	}
	m := make(map[string]any)
	err = json.Unmarshal(b, &m)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// map[string]interface{} to map[string]string
func MapToMapStringString(m map[string]any) map[string]string {
	result := make(map[string]string)
	for k, v := range m {
		result[k] = fmt.Sprintf("%v", v)
	}
	return result
}

// map[string]string to map[string]interface{}
func MapStringStringToMap(m map[string]string) map[string]any {
	result := make(map[string]any)
	for k, v := range m {
		result[k] = v
	}
	return result
}

/*
Normalize provider name to 2-part format. If the name is already 2-part, return it as-is.
If it's 3-part, convert it to 2-part by removing the last segment.
Example:

	"langgenius/github/github" -> "langgenius/github"
	"langgenius/github" -> "langgenius/github"
*/
func NormalizeProviderName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty name")
	}

	parts := strings.Split(name, "/")
	if len(parts) == 2 {
		return name, nil
	}
	if len(parts) != 3 {
		return "", fmt.Errorf("invalid provider name format: %s (expected 2 or 3 parts)", name)
	}

	return strings.Join(parts[:2], "/"), nil
}

// MapToJSON converts a map to JSON string
func MapToJSON(m map[string]any) string {
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Ptr returns a pointer to the given value
//
//go:fix inline
func Ptr[T any](v T) *T {
	return &v
}

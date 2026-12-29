package auth

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type mapHeader map[string]string

func (m mapHeader) Get(key string) string {
	return m[key]
}

func (m mapHeader) Set(key string, value string) {
	m[key] = value
}

func (m mapHeader) Add(key string, value string) {
	m[key] = value
}

func (m mapHeader) Keys() []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func (m mapHeader) Values(key string) []string {
	return []string{m[key]}
}

func TestFromCookie(t *testing.T) {
	testCases := []struct {
		headers mapHeader
		token   string
	}{
		{
			headers: mapHeader(map[string]string{
				"Cookie": "a=b;\naccess_token=test",
			}),
			token: "test",
		},
		{
			headers: mapHeader(map[string]string{
				"Cookie": "access_toke_3=test",
			}),
			token: "",
		},
		{
			headers: mapHeader(map[string]string{}),
			token:   "",
		},
	}

	for _, tt := range testCases {
		t.Run("", func(t *testing.T) {
			token := FromCookie().tokenExtractor(tt.headers)
			assert.Equal(t, tt.token, token)
		})
	}
}

func TestFromHeader(t *testing.T) {
	testCases := []struct {
		headers mapHeader
		token   string
	}{
		{
			headers: mapHeader(map[string]string{
				"Authorization": "Bearer test",
			}),
			token: "test",
		},
		{
			headers: mapHeader(map[string]string{
				"Authorization": "bearer test_2",
			}),
			token: "test_2",
		},
		{
			headers: mapHeader(map[string]string{
				"Authorization": "Beare3r test_3",
			}),
			token: "",
		},
	}
	for _, tt := range testCases {
		t.Run("", func(t *testing.T) {
			token := FromHeader().tokenExtractor(tt.headers)
			assert.Equal(t, tt.token, token)
		})
	}
}

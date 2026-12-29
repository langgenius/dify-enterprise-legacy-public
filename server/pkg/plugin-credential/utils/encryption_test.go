package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMemoryProviderConfigCache_GetReturnsNilForEmptyCache(t *testing.T) {
	cache := NewMemoryProviderConfigCache()

	// Empty cache should return nil, not empty map
	result := cache.Get()
	assert.Nil(t, result, "Get() should return nil for empty cache")
}

func TestMemoryProviderConfigCache_GetReturnsNilAfterEmptySet(t *testing.T) {
	cache := NewMemoryProviderConfigCache()

	// Setting empty data should still result in nil from Get
	cache.Set(map[string]any{})
	result := cache.Get()
	assert.Nil(t, result, "Get() should return nil after setting empty map")
}

func TestMemoryProviderConfigCache_GetReturnsDataAfterSet(t *testing.T) {
	cache := NewMemoryProviderConfigCache()

	// Set some data
	data := map[string]any{
		"api_key": "decrypted-value",
	}
	cache.Set(data)

	// Get should return the data
	result := cache.Get()
	assert.NotNil(t, result)
	assert.Equal(t, "decrypted-value", result["api_key"])
}

func TestMemoryProviderConfigCache_GetReturnsCopy(t *testing.T) {
	cache := NewMemoryProviderConfigCache()

	data := map[string]any{
		"key": "value",
	}
	cache.Set(data)

	// Get a copy and modify it
	result := cache.Get()
	result["key"] = "modified"

	// Original cache should not be affected
	result2 := cache.Get()
	assert.Equal(t, "value", result2["key"], "Cache should return copies to prevent mutation")
}

func TestMemoryProviderConfigCache_SetMergesData(t *testing.T) {
	cache := NewMemoryProviderConfigCache()

	// Set first batch
	cache.Set(map[string]any{
		"key1": "value1",
	})

	// Set second batch
	cache.Set(map[string]any{
		"key2": "value2",
	})

	// Both should be present
	result := cache.Get()
	assert.Equal(t, "value1", result["key1"])
	assert.Equal(t, "value2", result["key2"])
}

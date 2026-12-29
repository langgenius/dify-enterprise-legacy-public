package daemonclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	daemonclientErrors "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
	"github.com/langgenius/dify-enterprise/pkg/daemonclient/utils"
	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testTenantID = "0fde92b3-0e93-42e6-a456-dff9dc7471f2"
	testEndpoint = "http://enterprise.dify.local:5002"
	testUserID   = "unknown"
)

func mustEnvOrSkip(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Skipf("Skippping: env %s not set", name)
	}
	return v
}

func skipIfCI(t *testing.T) {
	t.Helper()
	if os.Getenv("CI") == "true" || os.Getenv("GITHUB_ACTIONS") == "true" {
		t.Skip("Skipping integration test in CI environment")
	}
}

// setupTestClient creates a real client for actual testing against a live daemon.
func setupTestClient(t *testing.T) *DaemonClientset {
	client, err := NewDaemonClientset(&Config{
		Endpoint:   testEndpoint,
		ServerKey:  "lYkiYYT6owG+71oLerGzA7GXCgOT++6ovaezWAjpCjf+Sjc3ZtU+qUEi",
		Timeout:    20 * time.Second,
		RetryCount: 0,
	})
	require.NoError(t, err, "Failed to create daemon client. Ensure the daemon is running at %s", testEndpoint)

	// Perform a ping to ensure the server is available before running tests
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = client.Ping(ctx)
	if err != nil {
		t.Skipf("Skipping test: daemon server not available at %s: %v", testEndpoint, err)
	}

	return client
}

// TestRequestBuilder constructs and validates requests using the new builder pattern.
func TestRequestBuilder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/test/get":
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Equal(t, "bar", r.URL.Query().Get("foo"))
			assert.Equal(t, "my-api-key", r.Header.Get("X-Api-Key"))
			assert.Equal(t, "custom-value", r.Header.Get("X-Custom-Header"))
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/test/post":
			assert.Equal(t, http.MethodPost, r.Method)
			var body map[string]string
			err := json.NewDecoder(r.Body).Decode(&body)
			assert.NoError(t, err)
			assert.Equal(t, "value", body["key"])
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `{"id":"123"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	config := &utils.HTTPClientConfig{
		BaseURL:    server.URL,
		ServerKey:  "my-api-key",
		RetryCount: 0,
		Timeout:    5 * time.Second,
	}
	httpClient, err := utils.NewHTTPClient(config)
	require.NoError(t, err)

	t.Run("successful GET request", func(t *testing.T) {
		var result struct {
			Status string `json:"status"`
		}
		err := httpClient.GET().
			Path("/test/get").
			Params(map[string]string{"foo": "bar"}).
			Header("X-Custom-Header", "custom-value").
			Do(context.Background()).
			Into(&result)

		require.NoError(t, err)
		assert.Equal(t, "ok", result.Status)
	})

	t.Run("successful POST request", func(t *testing.T) {
		body := map[string]string{"key": "value"}
		var result struct {
			ID string `json:"id"`
		}
		err := httpClient.POST().
			Path("/test/post").
			Body(body).
			Do(context.Background()).
			Into(&result)

		require.NoError(t, err)
		assert.Equal(t, "123", result.ID)
	})
}

// TestPluginIntegration tests plugin-related endpoints.
func TestPluginIntegration(t *testing.T) {
	skipIfCI(t)
	client := setupTestClient(t)
	defer client.Close()
	ctx := context.Background()

	t.Run("list plugins", func(t *testing.T) {
		plugins, err := client.Plugins().ListPlugins(ctx, testTenantID, 1, 10)
		require.NoError(t, err)
		require.NotNil(t, plugins)
		assert.NotNil(t, plugins.Data.List)
		// t.Logf("First pluign: %+v", plugins.Data.List[0].Name)
	})

	// Table-driven test for plugin manifest operations
	pluginTestCases := []struct {
		name        string
		pluginUID   string
		expectError bool
		errorMsg    string
	}{
		{
			name:        "get plugin manifest - opentouter",
			pluginUID:   "langgenius/openrouter:0.0.15@d7b2c9df5f84f251e00f574b824321413bbf0b676d7049c10ab9f4e64733d178",
			expectError: false,
		},
		{
			name:        "get plugin manifest - invalid plugin",
			pluginUID:   "nonexistent/plugin:1.0.0@invalidhash",
			expectError: true,
			errorMsg:    "not found",
		},
		{
			name:        "get plugin manifest - google",
			pluginUID:   "langgenius/google:0.0.9@d360bbc433f39be1b11909cb9c32e6be4a17ea06af083f9e1c7613bb802bf517",
			expectError: false,
		},
	}

	for _, tc := range pluginTestCases {
		t.Run(tc.name, func(t *testing.T) {
			manifest, err := client.Plugins().GetPluginManifest(ctx, testTenantID, tc.pluginUID)
			if tc.expectError {
				assert.Error(t, err)
				if tc.errorMsg != "" {
					assert.Contains(t, err.Error(), tc.errorMsg)
				}
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, manifest)
			}
		})
	}

	// Table-driven test for plugin icon operations
	iconTestCases := []struct {
		name         string
		iconFileName string
		expectError  bool
	}{
		{
			name:         "get plugin icon - valid icon file - png",
			iconFileName: "aee5498220eb9cbf03ee0752c978cc8ceaca6134265ae0080d7fc9e517a5e493.png",
			expectError:  false,
		},
		{
			name:         "get plugin icon - valid icon file - svg",
			iconFileName: "3b5a092c426374177dc6d1baf4868794f92a9c42f22073025b366468653a50a3.svg",
			expectError:  false,
		},
		{
			name:         "get plugin icon - invalid icon file",
			iconFileName: "nonexistent.png",
			expectError:  true,
		},
	}

	for _, tc := range iconTestCases {
		t.Run(tc.name, func(t *testing.T) {
			iconData, mimetype, err := client.Plugins().GetPluginIcon(ctx, tc.iconFileName)
			if tc.expectError {
				require.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.NotEmpty(t, iconData)
				assert.NotEmpty(t, mimetype)
			}
		})
	}
}

// TestToolIntegration tests tool-related endpoints.
func TestToolIntegration(t *testing.T) {
	skipIfCI(t)
	client := setupTestClient(t)
	defer client.Close()
	ctx := context.Background()

	t.Run("fetch tool providers", func(t *testing.T) {
		providers, err := client.Tools().FetchToolProviders(ctx, testTenantID)
		require.NoError(t, err)
		require.NotNil(t, providers)
		require.NotNil(t, providers.Data, "Should have data field")
		t.Logf("Found %d tool providers", len(providers.Data))
		t.Logf("First tool providers: %+v", providers.Data[0])
	})

	t.Run("get tool provider and schema", func(t *testing.T) {
		providers, err := client.Tools().FetchToolProviders(ctx, testTenantID)
		require.NoError(t, err)
		require.NotEmpty(t, providers.Data, "No tool providers found to test against")

		// Test with the first provider found
		firstProvider := providers.Data[0]
		providerName := firstProvider.Provider
		pluginID := firstProvider.PluginID

		t.Logf("Found plugin %s for provider %s", pluginID, providerName)

		// Get the full provider details
		providerDetails, err := client.Tools().GetToolProvider(ctx, testTenantID, providerName, pluginID)
		t.Logf("provider details: %+v", providerDetails.Declaration.CredentialsSchema)
		require.NoError(t, err, "Failed to get tool provider: %s", providerName)
		require.NotNil(t, providerDetails)
		assert.Equal(t, providerName, providerDetails.Provider)

		// Test getting API key type credentials schema
		apiKeySchema, err := client.Tools().GetApiKeyCredentialsSchema(ctx, testTenantID, providerName)
		require.NoError(t, err, "Failed to get api_key credentials schema for: %s", providerName)
		require.NotNil(t, apiKeySchema)
		assert.NotNil(t, apiKeySchema.CredentialsSchema)
		t.Logf("API Key schema: %+v", apiKeySchema.CredentialsSchema[0])

		// Test getting OAuth2 credentials schema
		oauth2CredentialsSchema, err := client.Tools().GetOAuth2CredentialsSchema(ctx, testTenantID, providerName)
		require.NoError(t, err, "Failed to get oauth2 credentials schema for: %s", providerName)
		require.NotNil(t, oauth2CredentialsSchema)
		assert.NotNil(t, oauth2CredentialsSchema.CredentialsSchema)
		t.Logf("OAuth2 Credentials schema: %+v", oauth2CredentialsSchema.CredentialsSchema)

		// Test getting OAuth2 client schema
		oauth2ClientSchema, err := client.Tools().GetOAuth2ClientSchema(ctx, testTenantID, providerName)
		require.NoError(t, err, "Failed to get oauth2 client schema for: %s", providerName)
		require.NotNil(t, oauth2ClientSchema)
		assert.NotNil(t, oauth2ClientSchema.CredentialsSchema)
		t.Logf("OAuth2 Client schema: %+v", oauth2ClientSchema.CredentialsSchema)

	})

	// Table-driven test for tool provider credentials validation
	credentialsTestCases := []struct {
		name         string
		providerName string
		credentials  map[string]any
		expectError  bool
		expectValid  bool
		errorTypes   []func(error) bool // Multiple possible error types
		description  string
	}{
		{
			name:         "validate with dummy API key",
			providerName: "github", // Will be set dynamically from first available provider
			credentials: map[string]any{
				"api_key": "test-api-key-123",
			},
			expectError: true, // Dummy credentials should fail
			expectValid: false,
			errorTypes: []func(error) bool{
				daemonclientErrors.IsInvalid,
				daemonclientErrors.IsNotFound,
				daemonclientErrors.IsInternalError,
			},
			description: "Should handle invalid dummy credentials properly",
		},
		{
			name:         "validate with empty credentials",
			providerName: "", // Will be set dynamically from first available provider
			credentials:  map[string]any{},
			expectError:  true,
			expectValid:  false,
			errorTypes: []func(error) bool{
				daemonclientErrors.IsInvalid,
				daemonclientErrors.IsNotFound,
			},
			description: "Should handle empty credentials",
		},
		{
			name:         "validate with malformed credentials",
			providerName: "", // Will be set dynamically from first available provider
			credentials: map[string]any{
				"invalid_field": "some-value",
			},
			expectError: true,
			expectValid: false,
			errorTypes: []func(error) bool{
				daemonclientErrors.IsInvalid,
			},
			description: "Should handle malformed credentials",
		},
	}

	t.Run("validate tool provider credentials", func(t *testing.T) {
		// First, get existing tool providers to test with a real provider
		providers, err := client.Tools().FetchToolProviders(ctx, testTenantID)
		require.NoError(t, err)
		require.NotEmpty(t, providers.Data, "No tool providers found to test against")

		// Use the first available provider for all test cases
		firstProvider := providers.Data[0]
		providerName := firstProvider.Provider

		for _, tc := range credentialsTestCases {
			// Set the provider name dynamically
			if tc.providerName == "" {
				tc.providerName = providerName
			}

			t.Run(tc.name, func(t *testing.T) {
				isValid, err := client.Tools().ValidateToolProviderCredentials(ctx, "0fde92b3-0e93-42e6-a456-dff9dc7471f2", testUserID, tc.providerName, "langgenius/openrouter", tc.credentials)

				if tc.expectError {
					require.Error(t, err, tc.description)
					// Check if error matches any of the expected types
					if len(tc.errorTypes) > 0 {
						matchedErrorType := false
						for _, errorTypeCheck := range tc.errorTypes {
							if errorTypeCheck(err) {
								matchedErrorType = true
								break
							}
						}
						assert.True(t, matchedErrorType, "Error should match one of expected types, got: %v", err)
					}
					t.Logf("ValidateToolProviderCredentials error (expected): %v", err)
				} else {
					assert.NoError(t, err, tc.description)
					assert.Equal(t, tc.expectValid, isValid, "Validation result should match expected")
					t.Logf("ValidateToolProviderCredentials result: %v", isValid)
				}
			})
		}
	})
}

// TestModelIntegration tests model-related endpoints.
func TestModelIntegration(t *testing.T) {
	skipIfCI(t)
	client := setupTestClient(t)
	defer client.Close()
	ctx := context.Background()

	t.Run("fetch model providers", func(t *testing.T) {
		providers, err := client.Models().FetchModelProviders(ctx, testTenantID)
		require.NoError(t, err)
		require.NotNil(t, providers)
		require.NotEmpty(t, providers, "Should return at least one model provider")

		// Verify structure of first provider
		firstProvider := providers[0]
		assert.NotEmpty(t, firstProvider.Provider, "Provider name should not be empty")
		assert.NotEmpty(t, firstProvider.PluginID, "Plugin ID should not be empty")
		t.Logf("First provider: %+v", firstProvider.Declaration.ModelCredentialSchema)
	})

	modelTestCases := []struct {
		name         string
		operation    string
		pluginID     string
		providerName string
		modelType    string
		modelName    string
		useRealKey   bool
		expectValid  bool
		expectError  bool
		description  string
	}{
		{
			name:         "validate model credentials - openrouter with real key",
			operation:    "validate_model_credentials",
			pluginID:     "langgenius/openrouter",
			providerName: "openrouter",
			modelType:    string(plugin_entities.MODEL_TYPE_LLM),
			modelName:    "openai/gpt-4o",
			useRealKey:   true,
			expectValid:  true,
			expectError:  false,
			description:  "Should validate model credentials successfully with real API key",
		},
		{
			name:         "validate model credentials - openrouter with dummy key",
			operation:    "validate_model_credentials",
			pluginID:     "langgenius/openrouter",
			providerName: "openrouter",
			modelType:    string(plugin_entities.MODEL_TYPE_LLM),
			modelName:    "openai/gpt-4o",
			useRealKey:   false,
			expectValid:  false,
			expectError:  true,
			description:  "Should fail validation with dummy API key",
		},
		{
			name:         "validate model provider credentials - openrouter with real key",
			operation:    "validate_model_provider_credentials",
			pluginID:     "langgenius/openrouter",
			providerName: "openrouter",
			useRealKey:   true,
			expectValid:  true,
			expectError:  false,
			description:  "Should validate provider credentials successfully with real API key",
		},
		{
			name:         "validate model provider credentials - openrouter with dummy key",
			operation:    "validate_model_provider_credentials",
			pluginID:     "langgenius/openrouter",
			providerName: "openrouter",
			useRealKey:   false,
			expectValid:  false,
			expectError:  true,
			description:  "Should fail provider validation with dummy API key",
		},
		{
			name:         "get model schema - openrouter with real key",
			operation:    "get_model_schema",
			pluginID:     "langgenius/openrouter",
			providerName: "openrouter",
			modelType:    string(plugin_entities.MODEL_TYPE_LLM),
			modelName:    "openai/gpt-4o",
			useRealKey:   true,
			expectValid:  true,
			expectError:  false,
			description:  "Should get model schema successfully with real API key",
		},
		{
			name:         "get model schema - openrouter with dummy key",
			operation:    "get_model_schema",
			pluginID:     "langgenius/openrouter",
			providerName: "openrouter",
			modelType:    string(plugin_entities.MODEL_TYPE_LLM),
			modelName:    "openai/gpt-4o",
			useRealKey:   false,
			expectValid:  false,
			expectError:  true,
			description:  "Should fail to get model schema with dummy API key",
		},
	}

	for _, tc := range modelTestCases {
		t.Run(tc.name, func(t *testing.T) {
			var creds map[string]any

			if tc.useRealKey {
				apiKey := mustEnvOrSkip(t, "API_KEY")
				creds = map[string]any{"api_key": apiKey}
			} else {
				creds = map[string]any{"api_key": "dummy-api-key-123"}
			}

			switch tc.operation {
			case "validate_model_credentials":
				result, err := client.Models().ValidateModelCredentials(ctx, testTenantID, testUserID, tc.pluginID, tc.providerName, tc.modelType, tc.modelName, creds)

				if tc.expectError {
					if tc.useRealKey {
						// With real key, we might still get errors due to quota/permission issues
						if err != nil {
							t.Logf("ValidateModelCredentials error (with real key): %v", err)
						} else {
							assert.Equal(t, tc.expectValid, result.Result, tc.description)
						}
					} else {
						require.Error(t, err, tc.description)
					}
				} else {
					require.NoError(t, err, tc.description)
					assert.Equal(t, tc.expectValid, result.Result, tc.description)
				}
				t.Logf("ValidateModelCredentials result: valid=%v, error=%v", result != nil && result.Result, err)

			case "validate_model_provider_credentials":
				result, err := client.Models().ValidateModelProviderCredentials(ctx, testTenantID, testUserID, tc.pluginID, tc.providerName, creds)

				if tc.expectError {
					if tc.useRealKey {
						// With real key, should succeed
						require.NoError(t, err, tc.description)
						assert.Equal(t, tc.expectValid, result.Result, tc.description)
					} else {
						require.Error(t, err, tc.description)
					}
				} else {
					require.NoError(t, err, tc.description)
					assert.Equal(t, tc.expectValid, result.Result, tc.description)
				}
				t.Logf("ValidateModelProviderCredentials result: valid=%v, error=%v", result != nil && result.Result, err)

			case "get_model_schema":
				schema, err := client.Models().GetModelSchema(ctx, testTenantID, testUserID, tc.pluginID, tc.providerName, tc.modelType, tc.modelName, creds)

				if tc.expectError {
					if tc.useRealKey {
						// With real key, should succeed
						require.NoError(t, err, tc.description)
						require.NotNil(t, schema, tc.description)
					} else {
						require.Error(t, err, tc.description)
					}
				} else {
					require.NoError(t, err, tc.description)
					require.NotNil(t, schema, tc.description)
				}
				t.Logf("GetModelSchema result: schema=%+v, error=%v", schema, err)
			}
		})
	}

}

// TestProviderIDParsing tests the Provider ID parsing logic
func TestProviderIDParsing(t *testing.T) {
	t.Run("parse full format provider ID", func(t *testing.T) {
		providerID, err := utils.NewGenericProviderID("langgenius/openrouter/openrouter", false)
		require.NoError(t, err)
		assert.Equal(t, "langgenius", providerID.Organization)
		assert.Equal(t, "openrouter", providerID.PluginName)
		assert.Equal(t, "openrouter", providerID.ProviderName)
		assert.Equal(t, "langgenius/openrouter", providerID.PluginID())
		assert.True(t, providerID.IsLanggenius())
	})

	t.Run("parse shorthand provider ID", func(t *testing.T) {
		providerID, err := utils.NewGenericProviderID("tavily", false)
		require.NoError(t, err)
		assert.Equal(t, "langgenius", providerID.Organization)
		assert.Equal(t, "tavily", providerID.PluginName)
		assert.Equal(t, "tavily", providerID.ProviderName)
		assert.Equal(t, "langgenius/tavily", providerID.PluginID())
		assert.True(t, providerID.IsLanggenius())
	})

	t.Run("model provider special mapping", func(t *testing.T) {
		modelProviderID, err := utils.NewModelProviderID("google", false)
		require.NoError(t, err)
		assert.Equal(t, "langgenius", modelProviderID.Organization)
		assert.Equal(t, "gemini", modelProviderID.PluginName) // Special mapping
		assert.Equal(t, "google", modelProviderID.ProviderName)
		assert.Equal(t, "langgenius/gemini", modelProviderID.PluginID())
	})

	t.Run("tool provider special mapping", func(t *testing.T) {
		toolProviderID, err := utils.NewToolProviderID("jina", false)
		require.NoError(t, err)
		assert.Equal(t, "langgenius", toolProviderID.Organization)
		assert.Equal(t, "jina_tool", toolProviderID.PluginName) // Special mapping
		assert.Equal(t, "jina", toolProviderID.ProviderName)
		assert.Equal(t, "langgenius/jina_tool", toolProviderID.PluginID())
	})

	t.Run("backward compatibility", func(t *testing.T) {
		legacyProviderID := utils.NewPluginProviderID("openrouter")
		assert.Equal(t, "langgenius/openrouter", legacyProviderID.PluginID)
		assert.Equal(t, "openrouter", legacyProviderID.ProviderName)
	})

	t.Run("invalid provider ID", func(t *testing.T) {
		_, err := utils.NewGenericProviderID("invalid-format!", false)
		require.Error(t, err)
		assert.True(t, daemonclientErrors.IsInvalid(err), "should be an invalid error")
	})

	t.Run("empty provider ID", func(t *testing.T) {
		_, err := utils.NewGenericProviderID("", false)
		require.Error(t, err)
		assert.True(t, daemonclientErrors.IsNotFound(err), "should be a not found error")
	})
}

// TestValidateModelProviderCredentials specifically tests the ValidateModelProviderCredentials method
func TestValidateModelProviderCredentials(t *testing.T) {
	skipIfCI(t)
	client := setupTestClient(t)
	defer client.Close()
	ctx := context.Background()

	testCases := []struct {
		name        string
		tenantID    string
		userID      string
		pluginID    string
		provider    string
		credentials map[string]any
		expectValid bool
		expectError bool
		errorType   func(error) bool
		description string
	}{
		{
			name:        "valid openrouter provider with dummy credentials",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "langgenius/openrouter",
			provider:    "openrouter",
			credentials: map[string]any{"api_key": "dummy-key-12345"},
			expectValid: false,
			expectError: true,
			errorType:   daemonclientErrors.IsNotFound,
			description: "Should fail validation with dummy API key",
		},
		{
			name:        "empty credentials",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "langgenius/openrouter",
			provider:    "openrouter",
			credentials: map[string]any{},
			expectValid: false,
			expectError: true,
			errorType:   daemonclientErrors.IsInvalid,
			description: "Should fail with empty credentials",
		},
		{
			name:        "nil credentials",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "langgenius/openrouter",
			provider:    "openrouter",
			credentials: nil,
			expectValid: false,
			expectError: true,
			errorType:   daemonclientErrors.IsInvalid,
			description: "Should fail with nil credentials",
		},
		{
			name:        "invalid plugin ID",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "invalid/plugin",
			provider:    "openrouter",
			credentials: map[string]any{"api_key": "test-key"},
			expectValid: false,
			expectError: true,
			errorType:   daemonclientErrors.IsNotFound,
			description: "Should fail with invalid plugin ID",
		},
		{
			name:        "invalid provider name",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "langgenius/openrouter",
			provider:    "invalid-provider",
			credentials: map[string]any{"api_key": "test-key"},
			expectValid: false,
			expectError: true,
			errorType:   daemonclientErrors.IsInvalid,
			description: "Should fail with invalid provider name",
		},
		{
			name:        "wrong credential field names",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "langgenius/openrouter",
			provider:    "openrouter",
			credentials: map[string]any{"wrong_field": "value", "another_wrong": "value2"},
			expectValid: false,
			expectError: true,
			errorType:   daemonclientErrors.IsInvalid,
			description: "Should fail with incorrect credential field names",
		},
	}

	// Add test case with real API key if available
	if apiKey := os.Getenv("API_KEY"); apiKey != "" {
		testCases = append(testCases, struct {
			name        string
			tenantID    string
			userID      string
			pluginID    string
			provider    string
			credentials map[string]any
			expectValid bool
			expectError bool
			errorType   func(error) bool
			description string
		}{
			name:        "valid openrouter provider with real credentials",
			tenantID:    testTenantID,
			userID:      testUserID,
			pluginID:    "langgenius/openrouter",
			provider:    "openrouter",
			credentials: map[string]any{"api_key": apiKey},
			expectValid: true,
			expectError: false,
			errorType:   nil,
			description: "Should validate successfully with real API key",
		})
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := client.Models().ValidateModelProviderCredentials(
				ctx,
				tc.tenantID,
				tc.userID,
				tc.pluginID,
				tc.provider,
				tc.credentials,
			)

			if tc.expectError {
				require.Error(t, err, tc.description)
				if tc.errorType != nil {
					assert.True(t, tc.errorType(err), "Error should be of expected type, got: %v", err)
				}
				assert.Nil(t, result, "Validation should return no result on error")
			} else {
				require.NoError(t, err, tc.description)
				assert.Equal(t, tc.expectValid, result.Result, tc.description)
			}

			t.Logf("Test: %s - Result: valid=%v, error=%v", tc.name, result != nil && result.Result, err)
		})
	}
}

// TestValidateModelProviderCredentialsEdgeCases tests edge cases for ValidateModelProviderCredentials
func TestValidateModelProviderCredentialsEdgeCases(t *testing.T) {
	skipIfCI(t)
	client := setupTestClient(t)
	defer client.Close()
	ctx := context.Background()

	t.Run("credentials with special characters", func(t *testing.T) {
		credentials := map[string]any{
			"api_key": "test-key-with-special-chars-!@#$%^&*()",
		}
		result, err := client.Models().ValidateModelProviderCredentials(
			ctx,
			testTenantID,
			testUserID,
			"langgenius/openrouter",
			"openrouter",
			credentials,
		)
		// Should handle special characters gracefully
		require.Error(t, err, "Should fail with invalid key containing special chars")
		assert.Nil(t, result)
	})

	t.Run("very long API key", func(t *testing.T) {
		var longKey strings.Builder
		for range 1000 {
			longKey.WriteString("a")
		}
		credentials := map[string]any{
			"api_key": longKey.String(),
		}
		result, err := client.Models().ValidateModelProviderCredentials(
			ctx,
			testTenantID,
			testUserID,
			"langgenius/openrouter",
			"openrouter",
			credentials,
		)
		// Should handle long keys gracefully
		require.Error(t, err, "Should fail with extremely long key")
		assert.Nil(t, result)
	})

	t.Run("credentials with nested objects", func(t *testing.T) {
		credentials := map[string]any{
			"api_key": map[string]string{
				"nested": "value",
			},
		}
		result, err := client.Models().ValidateModelProviderCredentials(
			ctx,
			testTenantID,
			testUserID,
			"langgenius/openrouter",
			"openrouter",
			credentials,
		)
		// Should handle type mismatch gracefully
		require.Error(t, err, "Should fail with nested object instead of string")
		assert.Nil(t, result)
	})

	t.Run("context cancellation", func(t *testing.T) {
		cancelCtx, cancel := context.WithCancel(context.Background())
		cancel() // Cancel immediately

		credentials := map[string]any{
			"api_key": "test-key",
		}
		result, err := client.Models().ValidateModelProviderCredentials(
			cancelCtx,
			testTenantID,
			testUserID,
			"langgenius/openrouter",
			"openrouter",
			credentials,
		)
		// Should handle context cancellation
		require.Error(t, err, "Should fail with cancelled context")
		assert.Nil(t, result)
		assert.Contains(t, err.Error(), "context canceled")
	})

	t.Run("timeout context", func(t *testing.T) {
		timeoutCtx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
		defer cancel()
		time.Sleep(2 * time.Millisecond) // Ensure timeout

		credentials := map[string]any{
			"api_key": "test-key",
		}
		result, err := client.Models().ValidateModelProviderCredentials(
			timeoutCtx,
			testTenantID,
			testUserID,
			"langgenius/openrouter",
			"openrouter",
			credentials,
		)
		// Should handle timeout
		require.Error(t, err, "Should fail with timeout")
		assert.Nil(t, result)
	})
}

// TestErrorHandling tests various error scenarios
func TestErrorHandling(t *testing.T) {
	t.Run("not found error", func(t *testing.T) {
		err := daemonclientErrors.NewNotFound("plugin \"test\" not found")
		assert.True(t, daemonclientErrors.IsNotFound(err))
	})
	t.Run("unauthorized error", func(t *testing.T) {
		err := daemonclientErrors.NewUnauthorized("unauthorized reason")
		assert.True(t, daemonclientErrors.IsUnauthorized(err))
		assert.Contains(t, err.Error(), "unauthorized reason")
	})
	t.Run("internal server error", func(t *testing.T) {
		err := daemonclientErrors.NewInternalError(fmt.Errorf("test"))
		assert.True(t, daemonclientErrors.IsInternalError(err))
	})
}

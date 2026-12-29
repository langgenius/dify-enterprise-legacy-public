package oss

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/langgenius/dify-cloud-kit/oss"
	"github.com/langgenius/dify-cloud-kit/oss/factory"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testSecretKey = "test-secret-key"
)

// setupMockServer creates a mock HTTP server with OSS handler
func setupMockServer(t *testing.T) (*httptest.Server, func()) {
	return setupMockServerWithLimits(t, 10, 2)
}

func setupMockServerWithLimits(t *testing.T, maxObjectSizeMB, maxConcurrentRequests int) (*httptest.Server, func()) {
	// Setup logger with debug level for testing (so breakpoints can be triggered)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))

	// Create test database
	dataSource := testdb.NewTestDataSource()
	client, err := data.NewEnterpriseClientWithMigrateForTest(dataSource)
	require.NoError(t, err, "Failed to create database client")

	entClient := (*ent.Client)(client)

	// Create OSS components
	repo := NewObjectRepo(client)
	testAPIKey := testSecretKey
	handler := NewHandler(repo, testAPIKey, maxObjectSizeMB, maxConcurrentRequests, logger)

	// Create kratos HTTP server
	srv := kratoshttp.NewServer(kratoshttp.ErrorEncoder(S3ErrorEncoder(kratoshttp.DefaultErrorEncoder)))
	handler.RegisterRoutes(srv)

	// Create test server using the kratos server as handler
	// kratoshttp.Server implements http.Handler
	server := httptest.NewServer(srv)

	cleanup := func() {
		server.Close()
		entClient.Close()
	}

	return server, cleanup
}

// TestOSSInterface tests the OSS interface using a mock server
func TestOSSInterface(t *testing.T) {
	// Setup mock server
	server, cleanup := setupMockServer(t)
	defer cleanup()

	// Configuration for connecting to mock server
	endpoint := server.URL + "/oss"
	accessKey := defaultAccessKey // Should match mock server API key
	secretKey := testSecretKey    // Should match mock server API key
	region := "us-east-1"
	bucket := "test-bucket-" + generateTestID()

	// Initialize OSS client using S3-compatible interface
	ossClient, err := factory.Load("s3", oss.OSSArgs{
		S3: &oss.S3{
			Endpoint:     endpoint,
			AccessKey:    accessKey,
			SecretKey:    secretKey,
			Region:       region,
			Bucket:       bucket,
			UsePathStyle: true,  // Required for path-style URLs
			UseAws:       false, // Not using AWS
		},
	})
	require.NoError(t, err, "Failed to initialize OSS client")
	require.NotNil(t, ossClient, "OSS client should not be nil")

	// Test 1: Create bucket (should succeed even though it's a no-op)
	t.Run("CreateBucket", func(t *testing.T) {
		// Note: The OSS interface might not have explicit CreateBucket method
		// Buckets are created implicitly when objects are stored
		// This test verifies that bucket operations don't fail
		t.Logf("Bucket creation is implicit in our implementation")
	})

	// Test 2: Save object
	t.Run("SaveObject", func(t *testing.T) {
		key := "test-object-1.txt"
		content := []byte("Hello, OSS World!")

		err := ossClient.Save(key, content)
		assert.NoError(t, err, "Failed to save object")

		// Verify object exists
		exists, err := ossClient.Exists(key)
		assert.NoError(t, err, "Failed to check object existence")
		assert.True(t, exists, "Object should exist after saving")

		actualContent, err := ossClient.Load(key)
		assert.NoError(t, err, "Failed to load object")
		assert.NotNil(t, actualContent, "Loaded content should not be nil")
		assert.Equal(t, content, actualContent, "Loaded content should match saved content")
	})

	// Test 3: Load object
	t.Run("LoadObject", func(t *testing.T) {
		key := "test-object-2.txt"
		expectedContent := []byte("Test content for loading")

		// Save first
		err := ossClient.Save(key, expectedContent)
		require.NoError(t, err, "Failed to save object for load test")

		// Load
		content, err := ossClient.Load(key)
		assert.NoError(t, err, "Failed to load object")
		assert.NotNil(t, content, "Loaded content should not be nil")
		assert.Equal(t, expectedContent, content, "Loaded content should match saved content")
	})

	// Test 4: Save multiple objects
	t.Run("SaveMultipleObjects", func(t *testing.T) {
		testCases := []struct {
			key     string
			content []byte
		}{
			{"folder1/file1.txt", []byte("File 1 content")},
			{"folder1/file2.txt", []byte("File 2 content")},
			{"folder2/nested/file3.txt", []byte("Nested file content")},
		}

		for _, tc := range testCases {
			err := ossClient.Save(tc.key, tc.content)
			assert.NoError(t, err, "Failed to save object: %s", tc.key)

			// Verify each object
			loaded, err := ossClient.Load(tc.key)
			assert.NoError(t, err, "Failed to load object: %s", tc.key)
			assert.Equal(t, tc.content, loaded, "Content mismatch for: %s", tc.key)
		}
	})

	// Test 5: Overwrite existing object
	t.Run("OverwriteObject", func(t *testing.T) {
		key := "overwrite-test.txt"
		originalContent := []byte("Original content")
		updatedContent := []byte("Updated content")

		// Save original
		err := ossClient.Save(key, originalContent)
		require.NoError(t, err, "Failed to save original object")

		// Overwrite
		err = ossClient.Save(key, updatedContent)
		assert.NoError(t, err, "Failed to overwrite object")

		// Verify update
		loaded, err := ossClient.Load(key)
		assert.NoError(t, err, "Failed to load overwritten object")
		assert.Equal(t, updatedContent, loaded, "Content should be updated")
		assert.NotEqual(t, originalContent, loaded, "Content should not be original")
	})

	// Test 6: Delete object
	t.Run("DeleteObject", func(t *testing.T) {
		key := "delete-test.txt"
		content := []byte("Content to be deleted")

		// Save first
		err := ossClient.Save(key, content)
		require.NoError(t, err, "Failed to save object for delete test")

		// Verify exists
		exists, err := ossClient.Exists(key)
		require.NoError(t, err)
		require.True(t, exists, "Object should exist before deletion")

		// Delete
		err = ossClient.Delete(key)
		assert.NoError(t, err, "Failed to delete object")

		// Verify deleted
		exists, err = ossClient.Exists(key)
		assert.NoError(t, err, "Failed to check existence after deletion")
		assert.False(t, exists, "Object should not exist after deletion")
	})

	// Test 7: Load non-existent object
	t.Run("LoadNonExistentObject", func(t *testing.T) {
		key := "non-existent-object.txt"

		content, err := ossClient.Load(key)
		// Depending on OSS implementation, this might return nil or error
		if err != nil {
			t.Logf("Load returned error (expected): %v", err)
		} else {
			assert.Nil(t, content, "Non-existent object should return nil content")
		}
	})

	// Test 8: Large object
	t.Run("LargeObject", func(t *testing.T) {
		key := "large-object.bin"
		// Create 1MB content
		largeContent := make([]byte, 1024*1024)
		for i := range largeContent {
			largeContent[i] = byte(i % 256)
		}

		err := ossClient.Save(key, largeContent)
		assert.NoError(t, err, "Failed to save large object")

		loaded, err := ossClient.Load(key)
		assert.NoError(t, err, "Failed to load large object")
		assert.Equal(t, len(largeContent), len(loaded), "Size should match")
		assert.Equal(t, largeContent, loaded, "Large content should match")
	})

	// Cleanup: Delete test objects
	t.Run("Cleanup", func(t *testing.T) {
		testKeys := []string{
			"test-object-1.txt",
			"test-object-2.txt",
			"folder1/file1.txt",
			"folder1/file2.txt",
			"folder2/nested/file3.txt",
			"overwrite-test.txt",
			"large-object.bin",
		}

		for _, key := range testKeys {
			exists, _ := ossClient.Exists(key)
			if exists {
				err := ossClient.Delete(key)
				if err != nil {
					t.Logf("Warning: Failed to delete %s: %v", key, err)
				}
			}
		}
	})

	t.Run("InvalidBucketName", func(t *testing.T) {
		validBucketNames := []string{
			"test-bucket",
			"test-bucket-1",
			"test--2",
		}
		invalidBucketNames := []string{
			"3test-bucket-",
			"test-bucket-.",
			"321",
			".&asd123",
			"asd123.",
		}
		for _, bucketName := range validBucketNames {
			exists, _ := ossClient.Exists(bucketName)
			assert.False(t, exists, "Bucket should not exist")
		}
		for _, bucketName := range invalidBucketNames {
			exists, _ := ossClient.Exists(bucketName)
			assert.False(t, exists, "Bucket should not exist")
		}
	})

	t.Run("CleanUpBucket", func(t *testing.T) {

		err = ossClient.Save("test-object.txt", []byte("Test content"))
		assert.NoError(t, err)

		if testdb.Driver() == common.EngineMySQL {
			// MySQL TIMESTAMP has 1s resolution and rounds sub-second writes.
			time.Sleep(1100 * time.Millisecond)
		} else {
			time.Sleep(20 * time.Millisecond)
		}

		cleanUpApi := server.URL + "/oss-admin/" + bucket + "/cleanup"

		req, err := http.NewRequest("POST", cleanUpApi, bytes.NewBuffer([]byte(`{"since": "1ms"}`)))

		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+testSecretKey)
		client := &http.Client{}
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		content, err := ossClient.Load("test-object.txt")
		assert.Error(t, err)
		assert.Nil(t, content)
	})

}
func TestAuthentication(t *testing.T) {
	server, cleanup := setupMockServer(t)
	defer cleanup()

	t.Run("InvalidAccessKey", func(t *testing.T) {
		ossClient, err := factory.Load("s3", oss.OSSArgs{
			S3: &oss.S3{
				Endpoint:  server.URL + "/oss",
				AccessKey: "invalid-access-key",
				SecretKey: testSecretKey,
				Region:    "us-east-1",
				Bucket:    "test-bucket-" + generateTestID(),
			},
		})
		require.NoError(t, err)
		require.NotNil(t, ossClient)

		err = ossClient.Save("test-object.txt", []byte("Test content"))
		assert.Error(t, err, "Save should return error")
	})

	t.Run("InvalidSecretKey", func(t *testing.T) {
		ossClient, err := factory.Load("s3", oss.OSSArgs{
			S3: &oss.S3{
				Endpoint:  server.URL + "/oss",
				AccessKey: defaultAccessKey,
				SecretKey: "invalid-secret-key",
				Region:    "us-east-1",
				Bucket:    "test-bucket-" + generateTestID(),
			},
		})
		require.NoError(t, err)
		require.NotNil(t, ossClient)

		err = ossClient.Save("test-object.txt", []byte("Test content"))
		assert.Error(t, err, "Save should return error")
	})

}

// generateTestID generates a simple test ID
func generateTestID() string {
	return "test"
}

func TestParseAWS4Credential(t *testing.T) {
	testCases := []struct {
		cred        string
		accessKey   string
		dateStamp   string
		region      string
		service     string
		aws4Request string
	}{
		{
			cred:        "QaHbTe77CtuXmsfyhR7+vRjI/+XbV1AaFy691iy+kGDv2Jvy0/eAh8Y1/20260108/WNAM/s3/aws4_request",
			accessKey:   "QaHbTe77CtuXmsfyhR7+vRjI/+XbV1AaFy691iy+kGDv2Jvy0/eAh8Y1",
			dateStamp:   "20260108",
			region:      "WNAM",
			service:     "s3",
			aws4Request: "aws4_request",
		},
		{
			cred:        "/aaaa/20260108/WNAM/s3/aws4_request",
			accessKey:   "/aaaa",
			dateStamp:   "20260108",
			region:      "WNAM",
			service:     "s3",
			aws4Request: "aws4_request",
		},
	}
	for _, tc := range testCases {
		accessKey, dateStamp, region, service, aws4Request := parseAWS4Credential(tc.cred)
		assert.Equal(t, tc.accessKey, accessKey)
		assert.Equal(t, tc.dateStamp, dateStamp)
		assert.Equal(t, tc.region, region)
		assert.Equal(t, tc.service, service)
		assert.Equal(t, tc.aws4Request, aws4Request)
	}
}

func TestS3ErrorEncoder(t *testing.T) {
	server, cleanup := setupMockServer(t)
	defer cleanup()

	req, err := http.NewRequest("GET", server.URL+"/oss/test-bucket-"+generateTestID()+"/test-object.txt", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+testSecretKey)
	client := &http.Client{}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.Equal(t, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<Error><Code>NoSuchKey</Code><Message>Object not found</Message></Error>", string(body))
}

func TestPutObjectEnsuresBucket(t *testing.T) {
	server, cleanup := setupMockServer(t)
	defer cleanup()

	do := func(t *testing.T, method, url string, body []byte) (*http.Response, []byte) {
		req, err := http.NewRequest(method, url, bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+testSecretKey)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		respBody, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return resp, respBody
	}

	t.Run("CreatesMissingBucket", func(t *testing.T) {
		bucketURL := server.URL + "/oss/never-created-bucket"
		resp, _ := do(t, http.MethodHead, bucketURL, nil)
		require.Equal(t, http.StatusNotFound, resp.StatusCode)

		content := []byte("build context")
		resp, _ = do(t, http.MethodPut, bucketURL+"/plugin_build/x.tar", content)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		resp, _ = do(t, http.MethodHead, bucketURL, nil)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		resp, body := do(t, http.MethodGet, bucketURL+"/plugin_build/x.tar", nil)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, content, body)
	})

	t.Run("RejectsInvalidBucketName", func(t *testing.T) {
		resp, _ := do(t, http.MethodPut, server.URL+"/oss/Invalid_Bucket/x.tar", []byte("x"))
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	})
}

func TestVersioningRejectFilter(t *testing.T) {
	server, cleanup := setupMockServer(t)
	defer cleanup()

	t.Run("GetObjectWithVersioning", func(t *testing.T) {
		bucket := "test-bucket-" + generateTestID()
		url := server.URL + "/oss/" + bucket + "/test-object.txt?versionId=123"
		req, err := http.NewRequest("GET", url, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+testSecretKey)
		client := &http.Client{}
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusNotImplemented, resp.StatusCode)
		require.NoError(t, err)
	})
}

func TestGetObjectRange(t *testing.T) {
	server, cleanup := setupMockServer(t)
	defer cleanup()

	bucket := "test-bucket-" + generateTestID()
	ossClient, err := factory.Load("s3", oss.OSSArgs{
		S3: &oss.S3{
			Endpoint:     server.URL + "/oss",
			AccessKey:    defaultAccessKey,
			SecretKey:    testSecretKey,
			Region:       "us-east-1",
			Bucket:       bucket,
			UsePathStyle: true,
		},
	})
	require.NoError(t, err)

	payload := make([]byte, 256)
	for i := range payload {
		payload[i] = byte(i)
	}
	require.NoError(t, ossClient.Save("range-object.bin", payload))

	objectURL := server.URL + "/oss/" + bucket + "/range-object.bin"
	doGet := func(t *testing.T, url, rangeHeader string) *http.Response {
		req, err := http.NewRequest("GET", url, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+testSecretKey)
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}

	t.Run("bounded range", func(t *testing.T) {
		resp := doGet(t, objectURL, "bytes=10-19")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "bytes 10-19/256", resp.Header.Get("Content-Range"))
		assert.Equal(t, "bytes", resp.Header.Get("Accept-Ranges"))
		assert.Equal(t, "10", resp.Header.Get("Content-Length"))
		assert.Empty(t, resp.Header.Get("x-amz-checksum-sha256"))
		assert.Empty(t, resp.Header.Get("x-amz-checksum-crc32"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, payload[10:20], body)
	})

	t.Run("open ended range", func(t *testing.T) {
		resp := doGet(t, objectURL, "bytes=200-")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "bytes 200-255/256", resp.Header.Get("Content-Range"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, payload[200:], body)
	})

	t.Run("kaniko shaped oversize range clamps", func(t *testing.T) {
		resp := doGet(t, objectURL, "bytes=0-5242879")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusPartialContent, resp.StatusCode)
		assert.Equal(t, "bytes 0-255/256", resp.Header.Get("Content-Range"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, payload, body)
	})

	t.Run("unsatisfiable range returns 416 InvalidRange", func(t *testing.T) {
		resp := doGet(t, objectURL, "bytes=999-1000")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusRequestedRangeNotSatisfiable, resp.StatusCode)
		assert.Equal(t, "bytes */256", resp.Header.Get("Content-Range"))
		assert.Empty(t, resp.Header.Get("ETag"))
		assert.Empty(t, resp.Header.Get("Last-Modified"))
		assert.Empty(t, resp.Header.Get("Accept-Ranges"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "<Code>InvalidRange</Code>")
	})

	t.Run("multi range ignored serves full object", func(t *testing.T) {
		resp := doGet(t, objectURL, "bytes=0-10,20-30")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, payload, body)
	})

	t.Run("malformed range ignored serves full object", func(t *testing.T) {
		resp := doGet(t, objectURL, "bytes=abc")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, payload, body)
	})

	t.Run("no range unchanged full response", func(t *testing.T) {
		resp := doGet(t, objectURL, "")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "256", resp.Header.Get("Content-Length"))
		assert.Equal(t, "bytes", resp.Header.Get("Accept-Ranges"))
		assert.NotEmpty(t, resp.Header.Get("x-amz-checksum-sha256"))
		assert.NotEmpty(t, resp.Header.Get("ETag"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Equal(t, payload, body)
	})

	t.Run("range on empty object returns 416", func(t *testing.T) {
		require.NoError(t, ossClient.Save("empty-object.bin", []byte{}))
		resp := doGet(t, server.URL+"/oss/"+bucket+"/empty-object.bin", "bytes=0-")
		defer resp.Body.Close()
		assert.Equal(t, http.StatusRequestedRangeNotSatisfiable, resp.StatusCode)
		assert.Equal(t, "bytes */0", resp.Header.Get("Content-Range"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		assert.Contains(t, string(body), "<Code>InvalidRange</Code>")
	})

	t.Run("head advertises accept ranges bytes", func(t *testing.T) {
		req, err := http.NewRequest("HEAD", objectURL, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+testSecretKey)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "bytes", resp.Header.Get("Accept-Ranges"))
	})
}

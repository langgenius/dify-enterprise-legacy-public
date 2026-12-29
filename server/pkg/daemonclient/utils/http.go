package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"time"

	daemonclientErrors "github.com/langgenius/dify-enterprise/pkg/daemonclient/errors"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	utilhttp "github.com/langgenius/dify-enterprise/pkg/util/http"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// HTTPClient wraps the standard http.Client to provide daemon-specific functionalities.
// It acts as a factory for creating requests.
type HTTPClient struct {
	client      *http.Client
	baseURL     *url.URL
	serverKey   string
	retryCount  int
	adminApiKey string
}

// HTTPClientConfig holds the configuration for creating a new HTTPClient.
type HTTPClientConfig struct {
	BaseURL     string
	ServerKey   string
	AdminApiKey string
	Timeout     time.Duration
	RetryCount  int
}

// NewHTTPClient creates a new HTTPClient with the given configuration.
func NewHTTPClient(config *HTTPClientConfig) (*HTTPClient, error) {
	if config.Timeout == 0 {
		config.Timeout = 10 * time.Second
	}
	if config.RetryCount < 0 {
		config.RetryCount = 0
	}

	baseURL, err := url.Parse(config.BaseURL)
	if err != nil {
		return nil, daemonclientErrors.NewInternalError(fmt.Errorf("invalid base URL: %v", err))
	}

	return &HTTPClient{
		client: &http.Client{
			Timeout:   config.Timeout,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		baseURL:     baseURL,
		serverKey:   config.ServerKey,
		adminApiKey: config.AdminApiKey,
		retryCount:  config.RetryCount,
	}, nil
}

// GET starts a new GET request.
func (c *HTTPClient) GET() *Request {
	return NewRequest(c).Method(http.MethodGet)
}

// POST starts a new POST request.
func (c *HTTPClient) POST() *Request {
	return NewRequest(c).Method(http.MethodPost)
}

// PUT starts a new PUT request.
func (c *HTTPClient) PUT() *Request {
	return NewRequest(c).Method(http.MethodPut)
}

// DELETE starts a new DELETE request.
func (c *HTTPClient) DELETE() *Request {
	return NewRequest(c).Method(http.MethodDelete)
}

type File struct {
	Field       string
	Filename    string
	Data        []byte
	ContentType string
}

// Request is a request builder used to construct and execute HTTP requests.
type Request struct {
	client *HTTPClient

	method    string
	path      string
	params    url.Values
	headers   http.Header
	files     []File
	bodyBytes []byte
	err       error
	form      map[string][]string
}

// NewRequest creates a new Request object.
func NewRequest(client *HTTPClient) *Request {
	return &Request{
		client: client,
	}
}

// Method sets the HTTP method for the request.
func (r *Request) Method(method string) *Request {
	if r.err != nil {
		return r
	}
	r.method = method
	return r
}

// Path sets the request path. It will be joined with the client's base URL.
func (r *Request) Path(requestPath string) *Request {
	if r.err != nil {
		return r
	}
	r.path = requestPath
	return r
}

func (r *Request) Files(files []File) *Request {
	if r.err != nil {
		return r
	}
	r.files = files
	return r
}

func (r *Request) Form(form map[string][]string) *Request {
	if r.err != nil {
		return r
	}
	r.form = form
	return r
}

// Params sets query parameters for the request from a map.
func (r *Request) Params(params map[string]string) *Request {
	if r.err != nil {
		return r
	}
	if r.params == nil {
		r.params = make(url.Values)
	}
	for key, value := range params {
		r.params.Add(key, value)
	}
	return r
}

// Body sets the request body from a Go object (which will be JSON-marshaled).
func (r *Request) Body(obj any) *Request {
	if r.err != nil {
		return r
	}
	if obj == nil {
		return r
	}

	bodyBytes, err := json.Marshal(obj)
	if err != nil {
		r.err = daemonclientErrors.NewInvalid(fmt.Sprintf("failed to marshal request body: %v", err))
		return r
	}
	r.bodyBytes = bodyBytes
	return r
}

// Header sets a header for the request.
func (r *Request) Header(key, value string) *Request {
	if r.err != nil {
		return r
	}
	if r.headers == nil {
		r.headers = make(http.Header)
	}
	r.headers.Set(key, value)
	return r
}

// Do executes the request and returns a Result.
func (r *Request) Do(ctx context.Context) *Result {
	if r.err != nil {
		return &Result{err: r.err}
	}

	rawReq, err := r.newHTTPRequest(ctx)
	if err != nil {
		return &Result{err: err}
	}

	resp, err := r.client.client.Do(rawReq)
	if err != nil {
		// Wrap the network error with additional context
		wrappedErr := fmt.Errorf("network error: %w", err)
		return &Result{err: daemonclientErrors.NewInternalError(wrappedErr)}
	}

	// Process response
	result := r.processResponse(resp)
	resp.Body.Close()

	return &result
}

func (r *Request) Stream(ctx context.Context) (*utilhttp.SSEStream, error) {
	rawReq, err := r.newHTTPRequest(ctx)
	if err != nil {
		return nil, err
	}

	return utilhttp.Stream(r.client.client, rawReq)
}

func (r *Request) newHTTPRequest(ctx context.Context) (*http.Request, error) {
	finalURL := *r.client.baseURL
	finalURL.Path = path.Join(finalURL.Path, r.path)
	if r.params != nil {
		finalURL.RawQuery = r.params.Encode()
	}

	var body io.Reader
	var contentType string

	// Handle multipart form data
	if r.files != nil || r.form != nil {
		bodyBuffer := &bytes.Buffer{}
		writer := multipart.NewWriter(bodyBuffer)

		// Add form fields
		for field, values := range r.form {
			for _, value := range values {
				if err := writer.WriteField(field, value); err != nil {
					return nil, daemonclientErrors.NewInvalid(fmt.Sprintf("failed to write form field: %v", err))
				}
			}
		}

		// Add files
		for _, fileData := range r.files {
			// Create part with custom content type if specified
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fileData.Field, fileData.Filename))
			if fileData.ContentType != "" {
				h.Set("Content-Type", fileData.ContentType)
			}

			part, err := writer.CreatePart(h)
			if err != nil {
				return nil, daemonclientErrors.NewInvalid(fmt.Sprintf("failed to create form file: %v", err))
			}
			if _, err := part.Write(fileData.Data); err != nil {
				return nil, daemonclientErrors.NewInvalid(fmt.Sprintf("failed to write file data: %v", err))
			}
		}

		// Close the writer to finalize the multipart message
		if err := writer.Close(); err != nil {
			return nil, daemonclientErrors.NewInvalid(fmt.Sprintf("failed to close multipart writer: %v", err))
		}

		body = bodyBuffer
		contentType = writer.FormDataContentType()
	} else if r.bodyBytes != nil {
		body = bytes.NewReader(r.bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, r.method, finalURL.String(), body)
	if err != nil {
		return nil, daemonclientErrors.NewInvalid(fmt.Sprintf("failed to create HTTP request: %v", err))
	}

	r.setDefaultHeaders(req)

	// Propagate trace context from incoming request to outgoing request
	obstrace.SetTraceparentHeader(ctx, req.Header)

	// Set Content-Type for multipart form data with boundary
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	for key, values := range r.headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}

	return req, nil
}

func (r *Request) setDefaultHeaders(req *http.Request) {
	if r.client.serverKey != "" {
		req.Header.Set("X-Api-Key", r.client.serverKey)
	}
	if r.client.adminApiKey != "" {
		req.Header.Set("X-Admin-Api-Key", r.client.adminApiKey)
	}
	if req.Method == http.MethodPost || req.Method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
}

// extractPluginErrorMessage recursively extracts the real error message from nested plugin error JSON
func extractPluginErrorMessage(message string) string {
	// If it doesn't look like JSON, return as is
	message = strings.TrimSpace(message)
	if !strings.HasPrefix(message, "{") {
		return message
	}

	// First try to parse as plugin error format
	if strings.Contains(message, "error_type") && strings.Contains(message, "message") {
		var pluginErr struct {
			Message   any    `json:"message"`
			ErrorType string `json:"error_type"`
			Args      any    `json:"args"`
		}

		if err := json.Unmarshal([]byte(message), &pluginErr); err == nil {
			// Check if message is a string
			if msgStr, ok := pluginErr.Message.(string); ok {
				// If the message itself starts with '{', it might be nested JSON
				if strings.HasPrefix(strings.TrimSpace(msgStr), "{") {
					// Recursively extract
					return extractPluginErrorMessage(msgStr)
				}
				// Return the message string
				return msgStr
			}
		}
	}

	// Try to parse as error object format (e.g., {"error": {"message": "...", ...}, ...})
	var errorObj struct {
		Error any `json:"error"`
	}

	if err := json.Unmarshal([]byte(message), &errorObj); err == nil && errorObj.Error != nil {
		// Try to extract message from error object
		if errorMap, ok := errorObj.Error.(map[string]any); ok {
			if msg, exists := errorMap["message"]; exists {
				if msgStr, ok := msg.(string); ok {
					if strings.HasPrefix(strings.TrimSpace(msgStr), "{") {
						return extractPluginErrorMessage(msgStr)
					}
					return msgStr
				}
			}
		}
	}

	// Try to parse as a generic JSON with "message" field
	var genericErr map[string]any
	if err := json.Unmarshal([]byte(message), &genericErr); err == nil {
		if msg, exists := genericErr["message"]; exists {
			if msgStr, ok := msg.(string); ok {
				if strings.HasPrefix(strings.TrimSpace(msgStr), "{") {
					return extractPluginErrorMessage(msgStr)
				}
				return msgStr
			}
		}
	}

	// If all parsing attempts fail, return original message
	return message
}

func (r *Request) processResponse(resp *http.Response) Result {
	var result Result
	result.statusCode = resp.StatusCode

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		result.err = fmt.Errorf("failed to read response body: %w", err)
		return result
	}
	result.body = body

	// Check if this is an error response
	isError := resp.StatusCode != http.StatusOK
	var message string

	// Try to parse response body as JSON to check for business error codes
	// Handle case where body starts with "data: " prefix
	bodyStr := string(body)
	if after, ok := strings.CutPrefix(bodyStr, "data: "); ok {
		bodyStr = after
	}

	var responseBody map[string]any
	if err := json.Unmarshal([]byte(bodyStr), &responseBody); err == nil {
		if code, exists := responseBody["code"]; exists {
			if codeFloat, ok := code.(float64); ok && codeFloat < 0 {
				result.errCode = int(code.(float64))
				isError = true
			}
		}

		if isError {
			if msg, exists := responseBody["message"]; exists {
				if msgStr, ok := msg.(string); ok {
					message = extractPluginErrorMessage(msgStr)
				}
			}
		}
	}

	// If we couldn't extract message from JSON structure, try extracting from raw body
	if isError && message == "" {
		message = extractPluginErrorMessage(string(body))
	}

	if isError {
		if message == "" {
			message = "HTTP error"
		}
		if result.errCode == -404 {
			result.err = daemonclientErrors.NewNotFound(message)
		} else {
			result.err = daemonclientErrors.NewInternalError(errors.New(message))
		}
	}

	return result
}

// Result holds the result of an executed request.
type Result struct {
	statusCode int
	body       []byte
	err        error

	// biz error code
	errCode int
}

// Into unmarshals the response body into the given object.
func (r *Result) Into(obj any) error {
	if r.err != nil {
		return r.err
	}
	if len(r.body) == 0 {
		return nil // Nothing to unmarshal
	}
	if err := json.Unmarshal(r.body, obj); err != nil {
		return daemonclientErrors.NewInvalid(fmt.Sprintf("failed to unmarshal response: %v. Body: %s", err, string(r.body)))
	}
	return nil
}

// Raw returns the raw response body.
func (r *Result) Raw() ([]byte, error) {
	return r.body, r.err
}

// StatusCode returns the HTTP status code of the response.
func (r *Result) StatusCode() (int, error) {
	return r.statusCode, r.err
}

func (r *Result) ErrorCode() int {
	return r.errCode
}

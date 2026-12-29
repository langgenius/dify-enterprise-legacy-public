package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
)

// innerAPIPrefix is the server URL declared by pkg/apis/dify/inner-api.json.
const innerAPIPrefix = "/inner/api"

type Client struct {
	httpClient *http.Client
	baseURL    string
	headers    map[string]string
	// Inner is the client generated from the inner API spec, sharing this
	// client's base URL, HTTP transport and default headers.
	Inner *gen.ClientWithResponses
}

func NewClient(baseURL string, timeout time.Duration, headers map[string]string) (*Client, error) {
	c := &Client{
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		baseURL: baseURL,
		headers: headers,
	}
	server, err := url.JoinPath(baseURL, innerAPIPrefix)
	if err != nil {
		return nil, fmt.Errorf("invalid dify endpoint %q: %w", baseURL, err)
	}
	c.Inner, err = gen.NewClientWithResponses(
		server,
		gen.WithHTTPClient(c.httpClient),
		gen.WithRequestEditorFn(func(_ context.Context, req *http.Request) error {
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("invalid dify endpoint %q: %w", baseURL, err)
	}
	return c, nil
}

// WithTimeout returns a client sharing the transport and headers with a
// different timeout. The original client is not modified.
func (c *Client) WithTimeout(timeout time.Duration) *Client {
	httpClient := *c.httpClient
	httpClient.Timeout = timeout
	client := *c
	client.httpClient = &httpClient
	return &client
}

func (c *Client) Get(ctx context.Context, p string, params map[string]string) (*http.Response, error) {
	return c.GetWithHeaders(ctx, p, params, nil)
}

func (c *Client) GetWithHeaders(
	ctx context.Context,
	p string,
	params map[string]string,
	headers map[string]string,
) (*http.Response, error) {
	newPath, err := url.JoinPath(c.baseURL, p)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", newPath, nil)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	for k, v := range params {
		q.Add(k, v)
	}
	req.URL.RawQuery = q.Encode()

	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return c.doRequest(req)
}

func (c *Client) Post(ctx context.Context, p string, data any) (*http.Response, error) {
	req, err := c.buildJSONRequest(ctx, "POST", p, data)
	if err != nil {
		return nil, err
	}
	return c.doRequest(req)
}

func (c *Client) PostWithHeaders(ctx context.Context, p string, data any, headers map[string]string) (*http.Response, error) {
	req, err := c.buildJSONRequest(ctx, http.MethodPost, p, data)
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return c.doRequest(req)
}

func (c *Client) buildJSONRequest(ctx context.Context, method, p string, data any) (*http.Request, error) {
	fullPath, err := url.JoinPath(c.baseURL, p)
	if err != nil {
		return nil, err
	}
	jsonData, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, fullPath, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	return req, nil
}

func (c *Client) Delete(ctx context.Context, p string, params map[string]string, data any) (*http.Response, error) {
	newPath, err := url.JoinPath(c.baseURL, p)
	if err != nil {
		return nil, err
	}

	jsonData, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "DELETE", newPath, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	for k, v := range params {
		q.Add(k, v)
	}
	req.URL.RawQuery = q.Encode()

	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	if data != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return c.doRequest(req)
}

type HTTPError struct {
	StatusCode int
	Code       string
	Message    string
	Body       string
}

func (e *HTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("http request failed with status code: %d, message: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("http request failed with status code: %d, body: %s", e.StatusCode, e.Body)
}

type errorResponse struct {
	Message string          `json:"message"`
	Code    json.RawMessage `json:"code"`
}

func parseErrorCode(raw json.RawMessage) string {
	var code string
	if err := json.Unmarshal(raw, &code); err == nil {
		return code
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err == nil {
		return number.String()
	}
	return ""
}

func (c *Client) doRequest(req *http.Request, acceptedStatusCodes ...int) (*http.Response, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode >= 400 {
		if slices.Contains(acceptedStatusCodes, resp.StatusCode) {
			return resp, nil
		}

		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return nil, newHTTPError(resp.StatusCode, body)
	}
	return resp, nil
}

// CheckStatus turns a non-2xx response whose body has already been read
// (as the generated client does) into an *HTTPError, unless its status is
// one of acceptedStatusCodes.
func CheckStatus(statusCode int, body []byte, acceptedStatusCodes ...int) error {
	if statusCode < 400 || slices.Contains(acceptedStatusCodes, statusCode) {
		return nil
	}
	return newHTTPError(statusCode, body)
}

func newHTTPError(statusCode int, body []byte) *HTTPError {
	httpErr := &HTTPError{StatusCode: statusCode, Body: string(body)}
	var payload errorResponse
	if err := json.Unmarshal(body, &payload); err == nil {
		httpErr.Code = parseErrorCode(payload.Code)
		httpErr.Message = payload.Message
	}
	return httpErr
}

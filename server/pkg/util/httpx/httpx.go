package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
)

// --------------------
// Example
// cli := httpx.New(
//     httpx.WithBaseURL("https://api.example.com"),
//     httpx.WithTimeout(5*time.Second),
//     httpx.WithDefaultHeader("Authorization", "Bearer ..."),
//     httpx.WithRetry(2, 300*time.Millisecond),
// )

// var out struct{ Token string }
// err := cli.Post("/login").
//     Param("lang", "en").
//     Header("X-Req", "id-123").
//     JSON(map[string]string{"user": "alice", "pass": "wonder"}).
//     Into(&out)
// --------------------

// -------------------
// Client Configuration
// -------------------

type ClientOption func(*Client)

type Client struct {
	baseURL        string
	defaultHeaders map[string]string
	timeout        time.Duration
	totalTimeout   time.Duration
	retryCount     int
	retryDelay     time.Duration
	client         *http.Client
}

func New(opts ...ClientOption) *Client {
	c := &Client{
		defaultHeaders: map[string]string{},
		timeout:        10 * time.Second,
		totalTimeout:   30 * time.Second, // Default total timeout
		retryCount:     0,
		retryDelay:     500 * time.Millisecond,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.client = &http.Client{Timeout: c.timeout}
	return c
}

func WithBaseURL(u string) ClientOption             { return func(c *Client) { c.baseURL = u } }
func WithTimeout(t time.Duration) ClientOption      { return func(c *Client) { c.timeout = t } }
func WithTotalTimeout(t time.Duration) ClientOption { return func(c *Client) { c.totalTimeout = t } }
func WithDefaultHeader(k, v string) ClientOption    { return func(c *Client) { c.defaultHeaders[k] = v } }
func WithRetry(count int, delay time.Duration) ClientOption {
	return func(c *Client) { c.retryCount = count; c.retryDelay = delay }
}

// -------------------
// Request Builder
// -------------------

type Request struct {
	cli     *Client
	method  string
	path    string
	headers map[string]string
	params  map[string][]string
	ctx     context.Context
	body    io.Reader
	setJSON bool
	err     error
}

func (c *Client) Get(path string) *Request    { return c.req("GET", path) }
func (c *Client) Post(path string) *Request   { return c.req("POST", path) }
func (c *Client) Put(path string) *Request    { return c.req("PUT", path) }
func (c *Client) Patch(path string) *Request  { return c.req("PATCH", path) }
func (c *Client) Delete(path string) *Request { return c.req("DELETE", path) }

func (c *Client) req(m, path string) *Request {
	return &Request{
		cli:     c,
		method:  m,
		path:    path,
		headers: make(map[string]string),
		ctx:     context.Background(),
	}
}

func (r *Request) Header(k, v string) *Request {
	r.headers[k] = v
	return r
}

func (r *Request) Param(key, value string) *Request {
	if r.params == nil {
		r.params = make(map[string][]string)
	}
	r.params[key] = append(r.params[key], value)
	return r
}

// Set multiple params at once (overwrites existing keys)
func (r *Request) Params(values map[string]string) *Request {
	if r.params == nil {
		r.params = make(map[string][]string)
	}
	for k, v := range values {
		r.params[k] = []string{v}
	}
	return r
}

func (r *Request) Context(ctx context.Context) *Request {
	r.ctx = ctx
	return r
}

// Body sets a raw body (for custom or binary data).
func (r *Request) Body(b io.Reader) *Request {
	r.body = b
	return r
}

// JSON marshals any object as JSON body and sets content-type.
func (r *Request) JSON(val any) *Request {
	buf, err := json.Marshal(val)
	if err != nil {
		r.err = err
		return r
	}
	r.body = bytes.NewReader(buf)
	r.setJSON = true
	return r
}

// File uploads a file as multipart form data.
func (r *Request) File(field, path string, extra map[string]string) *Request {
	file, err := os.Open(path)
	if err != nil {
		r.err = err
		return r
	}
	defer file.Close()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile(field, path)
	if err != nil {
		r.err = err
		return r
	}
	if _, err := io.Copy(part, file); err != nil {
		r.err = err
		return r
	}
	for k, v := range extra {
		_ = writer.WriteField(k, v)
	}
	writer.Close()
	r.body = body
	r.headers["Content-Type"] = writer.FormDataContentType()
	return r
}

// FileBuffer uploads a file as multipart form data using an in-memory buffer.
func (r *Request) FileBuffer(field, filename string, buf []byte, extra map[string]string) *Request {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile(field, filename)
	if err != nil {
		r.err = err
		return r
	}
	if _, err := part.Write(buf); err != nil {
		r.err = err
		return r
	}
	for k, v := range extra {
		_ = writer.WriteField(k, v)
	}
	writer.Close()
	r.body = body
	r.headers["Content-Type"] = writer.FormDataContentType()
	return r
}

// -------------------
// Response Handling
// -------------------

// Into unmarshals response JSON into 'out' and returns Kratos error.
func (r *Request) Into(out any) error {
	resp, err := r.send()
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func (r *Request) Bytes() ([]byte, error) {
	resp, err := r.send()
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	ret, err := io.ReadAll(resp.Body)
	return ret, err
}

func (r *Request) String() (string, error) {
	b, err := r.Bytes()
	return string(b), err
}

func (r *Request) Status() (int, error) {
	resp, err := r.send()
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// cancelOnCloseBody wraps an io.ReadCloser to call a cancel function when closed.
type cancelOnCloseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelOnCloseBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// send performs the HTTP request with all config, retry, and error handling.
func (r *Request) send() (*http.Response, error) {
	if r.err != nil {
		return nil, r.err
	}
	rawUrl := r.cli.baseURL + r.path
	parsed, err := url.Parse(rawUrl)
	if err != nil {
		return nil, kerrors.InternalServer("HTTP_ERROR", "invalid URL: "+rawUrl)
	}
	q := parsed.Query()
	for k, vals := range r.params {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	parsed.RawQuery = q.Encode()

	// Create total timeout context for the entire operation (including retries)
	// Use user's context as parent to follow upstream context (cancellation, tracing, etc.)
	totalTimeoutCtx, cancel := context.WithTimeout(r.ctx, r.cli.totalTimeout)

	// Prepare headers once (outside retry loop)
	headers := make(map[string]string)
	maps.Copy(headers, r.cli.defaultHeaders)
	maps.Copy(headers, r.headers)

	// Propagate trace context from incoming request to outgoing request
	obstrace.SetTraceparentHeaderOnMap(r.ctx, headers)

	// Retry logic
	var resp *http.Response
	var lastErr error
	for i := 0; i <= r.cli.retryCount; i++ {
		// Check if total timeout has been reached
		select {
		case <-totalTimeoutCtx.Done():
			cancel()
			return nil, kerrors.InternalServer("TIMEOUT", "total timeout exceeded")
		default:
		}

		// Create new request with total timeout context for each attempt
		req, err := http.NewRequestWithContext(totalTimeoutCtx, r.method, parsed.String(), r.body)
		if err != nil {
			cancel()
			return nil, kerrors.InternalServer("HTTP_ERROR", err.Error())
		}

		// Set headers
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if r.setJSON && req.Header.Get("Content-Type") == "" {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err = r.cli.client.Do(req)

		// Check if request was successful (no error and status < 500)
		if err == nil && resp.StatusCode < 500 {
			break // Success - exit retry loop
		}

		// Store the error for potential retry
		if err != nil {
			lastErr = err
		} else {
			// HTTP error - store the status error
			lastErr = mapStatusToKratos(resp.StatusCode, nil)
		}

		// Don't sleep on the last attempt
		if i < r.cli.retryCount {
			// Check if we should sleep or if timeout has been reached
			select {
			case <-totalTimeoutCtx.Done():
				cancel()
				return nil, kerrors.InternalServer("TIMEOUT", "total timeout exceeded")
			case <-time.After(r.cli.retryDelay):
				// Continue to next retry
			}
		}
	}
	if lastErr != nil {
		cancel()
		return nil, kerrors.InternalServer("HTTP_ERROR", lastErr.Error())
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		return nil, mapStatusToKratos(resp.StatusCode, body)
	}
	// Wrap the response body to call cancel when closed
	resp.Body = &cancelOnCloseBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// -------------------
// Kratos Error Mapping
// -------------------

func mapStatusToKratos(status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	switch status {
	case http.StatusBadRequest: // 400
		return kerrors.BadRequest("BAD_REQUEST", msg)
	case http.StatusUnauthorized: // 401
		return kerrors.Unauthorized("UNAUTHORIZED", msg)
	case http.StatusForbidden: // 403
		return kerrors.Forbidden("FORBIDDEN", msg)
	case http.StatusNotFound: // 404
		return kerrors.NotFound("NOT_FOUND", msg)
	case http.StatusConflict: // 409
		return kerrors.Conflict("CONFLICT", msg)
	case 499:
		return kerrors.ClientClosed("CLIENT_CLOSED", msg)
	case http.StatusInternalServerError: // 500
		return kerrors.InternalServer("INTERNAL_SERVER_ERROR", msg)
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout: // 502, 503, 504
		return kerrors.ServiceUnavailable("SERVICE_UNAVAILABLE", msg)
	default:
		if status >= 400 && status < 500 {
			return kerrors.BadRequest("HTTP_"+strconv.Itoa(status), msg)
		}
		if status >= 500 {
			return kerrors.InternalServer("HTTP_"+strconv.Itoa(status), msg)
		}
	}
	return errors.New(msg)
}

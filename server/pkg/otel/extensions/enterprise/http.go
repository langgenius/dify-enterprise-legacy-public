package enterprise

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"

	"github.com/google/uuid"
	"go.opentelemetry.io/collector/extension/extensionmiddleware"
)

type HttpFilter interface {
	PreRequest(id string, req *http.Request) error
	PostResponse(id string, resp *http.Response) error
	OnError(id string, req *http.Request, err error)
}

type defaultFilter struct {
}

func (f *defaultFilter) OnError(id string, req *http.Request, err error) {
}

func (e *Ext) GetHTTPRoundTripper(ctx context.Context) (extensionmiddleware.WrapHTTPRoundTripperFunc, error) {
	filters := []HttpFilter{
		newDataReportingFilter(e),
		newErrorLoggingFilter(e),
	}
	return func(ctx context.Context, next http.RoundTripper) (http.RoundTripper, error) {
		return &extensionRoundTripper{
			delegate: next,
			ext:      e,
			filters:  filters,
		}, nil
	}, nil
}

type extensionRoundTripper struct {
	delegate http.RoundTripper
	ext      *Ext
	filters  []HttpFilter
}

func (r *extensionRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	id := uuid.New().String()
	for _, filter := range r.filters {
		err := filter.PreRequest(id, req)
		if err != nil {
			return nil, err
		}
	}
	resp, err := r.delegate.RoundTrip(req)

	if err != nil {
		for _, filter := range r.filters {
			filter.OnError(id, req, err)
		}
		return nil, err
	}

	for _, filter := range r.filters {
		if err := filter.PostResponse(id, resp); err != nil {
			return nil, err
		}
	}
	return resp, err
}

type dataReportingFilter struct {
	ext *Ext
	mu  sync.Mutex
	m   map[string]int64
}

func newDataReportingFilter(ext *Ext) *dataReportingFilter {
	return &dataReportingFilter{
		ext: ext,
		m:   make(map[string]int64),
	}
}

func (f *dataReportingFilter) PreRequest(id string, req *http.Request) error {
	body := req.Body
	if body != nil {
		dataBytes, err := io.ReadAll(body)
		if err != nil {
			return err
		}
		f.mu.Lock()
		f.m[id] = int64(len(dataBytes))
		f.mu.Unlock()
		req.Body = io.NopCloser(bytes.NewReader(dataBytes))
	}
	return nil
}

func (f *dataReportingFilter) PostResponse(id string, resp *http.Response) error {
	f.mu.Lock()
	dataTransferred, ok := f.m[id]
	if ok {
		delete(f.m, id)
	}
	f.mu.Unlock()
	if !ok {
		return nil
	}
	if resp.StatusCode < 300 {
		f.ext.ReportDataTransferred(dataTransferred)
	}
	return nil
}

func (f *dataReportingFilter) OnError(id string, req *http.Request, err error) {
	f.mu.Lock()
	delete(f.m, id)
	f.mu.Unlock()
}

type supportedFilter struct {
	defaultFilter
	ext          *Ext
	supportCache map[string]bool
	lock         sync.Mutex
}

type errorLoggingFilter struct {
	ext *Ext
}

func newErrorLoggingFilter(ext *Ext) *errorLoggingFilter {
	return &errorLoggingFilter{
		ext: ext,
	}
}

func (f *errorLoggingFilter) PreRequest(id string, req *http.Request) error {
	return nil
}

func (f *errorLoggingFilter) PostResponse(id string, resp *http.Response) error {
	if resp.StatusCode < 400 {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	f.ext.ReportError(resp.Request.URL.Path, resp.StatusCode, string(body))
	f.ext.markEndpointAsErr(f.ext.epType)
	resp.Body = io.NopCloser(bytes.NewReader(body))

	return nil
}

func (f *errorLoggingFilter) OnError(id string, req *http.Request, err error) {
	f.ext.ReportError(req.URL.Path, 500, err.Error())
	f.ext.markEndpointAsErr(f.ext.epType)
}

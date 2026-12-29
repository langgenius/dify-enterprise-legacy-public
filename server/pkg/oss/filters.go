package oss

import (
	"net/http"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"golang.org/x/sync/semaphore"
)

func NewAuthFilter(innerApiKey string) kratoshttp.FilterFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !authenticate(r, innerApiKey) {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			// Call next handler if authentication succeeds
			next.ServeHTTP(w, r)
		})
	}
}

// NewVersioningRejectFilter returns a filter that rejects requests with versioning query parameters
func NewVersioningRejectFilter() kratoshttp.FilterFunc {
	return func(next http.Handler) http.Handler {

		notImplemented := func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotImplemented)
			w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error>
  <Code>NotImplemented</Code>
  <Message>Versioning is not supported</Message>
</Error>`))
		}

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Check for versionId query parameter (primary S3 versioning parameter)
			if versionId := r.URL.Query().Get("versionId"); versionId != "" {
				notImplemented(w)
				return
			}
			if versioning := r.URL.Query().Has("versioning"); versioning {
				notImplemented(w)
				return
			}
			// Call next handler if no versioning is requested
			next.ServeHTTP(w, r)
		})
	}
}

func NewBulkheadFilter(concurrentRequests int) kratoshttp.FilterFunc {
	bulkhead := semaphore.NewWeighted(int64(concurrentRequests))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			bulkhead.Acquire(r.Context(), 1)
			defer func() {
				if err := recover(); err != nil {
					bulkhead.Release(1)
					panic(err)
				}
				bulkhead.Release(1)
			}()
			next.ServeHTTP(w, r)

		})
	}
}

package enterprise

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"testing"
)

func TestDataReportingFilter_ConcurrentAccessAndCleanup(t *testing.T) {
	filter := newDataReportingFilter(&Ext{})

	const workers = 32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("req-%d", idx)
			req, err := http.NewRequest(http.MethodPost, "http://example.com/v1/logs", bytes.NewBufferString("payload"))
			if err != nil {
				t.Errorf("NewRequest failed: %v", err)
				return
			}
			if err := filter.PreRequest(id, req); err != nil {
				t.Errorf("PreRequest failed: %v", err)
				return
			}
			if idx%2 == 0 {
				// Status 500 avoids touching Ext.ReportDataTransferred while still exercising cleanup
				resp := &http.Response{
					StatusCode: http.StatusInternalServerError,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Request:    req,
				}
				if err := filter.PostResponse(id, resp); err != nil {
					t.Errorf("PostResponse failed: %v", err)
				}
			} else {
				filter.OnError(id, req, errors.New("network timeout"))
			}
		}(i)
	}
	wg.Wait()

	filter.mu.Lock()
	remaining := len(filter.m)
	filter.mu.Unlock()
	if remaining != 0 {
		t.Errorf("expected dataReportingFilter map to be empty after PostResponse/OnError, got %d entries", remaining)
	}
}

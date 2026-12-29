package dispenser

// Deprecated: RegexRouter is kept for reference only and is currently unused.
// The runtime router has been migrated to the radix tree implementation
// in radix_router.go. This file remains so historical implementations
// and tests referencing regex-based routing can still compile if needed.

import (
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

type RegexRouter struct {
	mu      sync.RWMutex
	entries map[string]map[httpUtils.HTTPMethod]biz.AuditHandler
}

func NewRegexRouter() *RegexRouter {
	return &RegexRouter{
		entries: make(map[string]map[httpUtils.HTTPMethod]biz.AuditHandler),
		mu:      sync.RWMutex{},
	}
}

func (r *RegexRouter) Register(method httpUtils.HTTPMethod, pattern string, handler biz.AuditHandler) {
	_, err := regexp.Compile(pattern)
	if err != nil {
		panic(fmt.Sprintf("failed to compile regex pattern %s: %v", pattern, err))
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.entries[pattern]; !ok {
		r.entries[pattern] = make(map[httpUtils.HTTPMethod]biz.AuditHandler)
	}
	if _, ok := r.entries[pattern][method]; ok {
		slog.Error("handler already exists", "method", method, "pattern", pattern)
		return
	}
	r.entries[pattern][method] = handler
}

func (r *RegexRouter) Match(entry *biz.LogEntry, logger *slog.Logger) (biz.AuditHandler, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	entry.Path = path.Clean("/" + entry.Path)

	for pattern, handlers := range r.entries {
		matched, err := regexp.MatchString(pattern, entry.Path)
		if err != nil {
			continue
		}
		if matched {
			if handler, ok := handlers[entry.Method]; ok {
				reg, err := regexp.Compile(pattern)
				if err != nil {
					return nil, fmt.Errorf("failed to compile regex for pattern %s", pattern)
				}
				r.fillLogEntry(entry, reg)

				return handler, nil
			}
		}
	}
	return nil, fmt.Errorf("no handler found for %s %s", entry.Method, entry.Path)
}

func (r *RegexRouter) fillLogEntry(entry *biz.LogEntry, regex *regexp.Regexp) {
	params := r.extractPathParamsByRegex(entry.Path, regex)
	if params != nil {
		entry.PathParams = params
	}

	if entry.QueryParams == nil {
		queryParams := r.extractQueryParams(entry.Path)
		if queryParams != nil {
			entry.QueryParams = queryParams
		}
	}
}

func (r *RegexRouter) extractPathParamsByRegex(path string, regex *regexp.Regexp) map[string]string {
	matches := regex.FindStringSubmatch(path)
	if len(matches) > 0 {
		params := make(map[string]string)
		for i, name := range regex.SubexpNames() {
			if i > 0 && name != "" {
				params[name] = matches[i]
			}
		}
		return params
	}
	return nil
}

func (r *RegexRouter) extractQueryParams(path string) map[string][]string {
	parts := strings.SplitN(path, "?", 2)
	if len(parts) < 2 {
		return nil
	}
	ret := make(map[string][]string)
	queryString := parts[1]
	queryParams, _ := url.ParseQuery(queryString)
	for k, v := range queryParams {
		if len(v) > 0 {
			ret[k] = v
		}
	}
	return ret
}

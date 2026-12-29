package dispenser

import (
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/audit/util/http"
)

var namedGroupPattern = regexp.MustCompile(`\(\?P<([a-zA-Z0-9_]+)>[^)]+\)`)

type RadixRouter struct {
	root *radixNode
	mu   sync.RWMutex
}

type radixNode struct {
	static     map[string]*radixNode
	paramName  string
	paramChild *radixNode
	handlers   map[httpUtils.HTTPMethod]routeHandler
}

type routeHandler struct {
	handler    biz.AuditHandler
	paramRemap map[string]string
}

func newRadixNode() *radixNode {
	return &radixNode{
		static: make(map[string]*radixNode),
	}
}

func NewRadixRouter() *RadixRouter {
	return &RadixRouter{
		root: newRadixNode(),
	}
}

func (r *RadixRouter) Register(method httpUtils.HTTPMethod, pattern string, handler biz.AuditHandler) {
	normalized := normalizePattern(pattern)
	segments := splitPathSegments(normalized)
	if handler == nil {
		panic(fmt.Errorf("nil handler for %s", pattern))
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	current := r.root
	var remap map[string]string
	for _, seg := range segments {
		if strings.HasPrefix(seg, ":") {
			param := seg[1:]
			if current.paramChild == nil {
				current.paramChild = newRadixNode()
				current.paramName = param
			} else if current.paramName != param {
				// Different handlers can use different names for the same logical
				// path segment. Record a per-handler remap so we can give each
				// handler the parameter names it originally expected.
				if remap == nil {
					remap = make(map[string]string)
				}
				remap[current.paramName] = param
			}
			current = current.paramChild
			continue
		}

		child, ok := current.static[seg]
		if !ok {
			child = newRadixNode()
			current.static[seg] = child
		}
		current = child
	}

	if current.handlers == nil {
		current.handlers = make(map[httpUtils.HTTPMethod]routeHandler)
	}
	if _, exists := current.handlers[method]; exists {
		panic(fmt.Errorf("handler for %s %s already registered", method, pattern))
	}
	current.handlers[method] = routeHandler{
		handler:    handler,
		paramRemap: remap,
	}
}

func (r *RadixRouter) Match(entry *biz.LogEntry, logger *slog.Logger) (biz.AuditHandler, error) {
	entry.Path = path.Clean("/" + entry.Path)
	segments := splitPathSegments(entry.Path)

	params := make(map[string]string)

	r.mu.RLock()
	defer r.mu.RUnlock()

	rh, ok := r.root.match(segments, entry.Method, params)
	if !ok {
		return nil, fmt.Errorf("no handler found for %s %s", entry.Method, entry.Path)
	}

	if len(params) == 0 {
		return rh.handler, nil
	}

	entry.PathParams = make(map[string]string, len(params))
	maps.Copy(entry.PathParams, params)
	if len(rh.paramRemap) > 0 {
		entry.PathParams = remapParams(entry.PathParams, rh.paramRemap)
	}

	return rh.handler, nil
}

func (n *radixNode) match(segments []string, method httpUtils.HTTPMethod, params map[string]string) (routeHandler, bool) {
	if len(segments) == 0 {
		if n.handlers == nil {
			return routeHandler{}, false
		}
		rh, ok := n.handlers[method]
		return rh, ok
	}

	head := segments[0]
	tail := segments[1:]

	if child, ok := n.static[head]; ok {
		if rh, matched := child.match(tail, method, params); matched {
			return rh, true
		}
	}

	if n.paramChild != nil {
		decoded := head
		if v, err := url.PathUnescape(head); err == nil {
			decoded = v
		}
		params[n.paramName] = decoded
		if rh, matched := n.paramChild.match(tail, method, params); matched {
			return rh, true
		}
		delete(params, n.paramName)
	}

	return routeHandler{}, false
}

func remapParams(params map[string]string, remap map[string]string) map[string]string {
	out := make(map[string]string, len(params))
	for k, v := range params {
		if newKey, ok := remap[k]; ok {
			out[newKey] = v
			continue
		}
		out[k] = v
	}
	return out
}

func normalizePattern(pattern string) string {
	if pattern == "" {
		return "/"
	}
	p := strings.TrimSpace(pattern)
	p = strings.TrimLeft(p, "^")
	for strings.HasSuffix(p, "$") {
		p = strings.TrimSuffix(p, "$")
	}

	main := p
	if idx := strings.Index(main, `(?:\?`); idx >= 0 {
		main = main[:idx]
	}
	if idx := strings.Index(main, `\?`); idx >= 0 {
		main = main[:idx]
	}
	if main == "" {
		main = "/"
	}
	main = namedGroupPattern.ReplaceAllString(main, ":$1")
	main = strings.ReplaceAll(main, "//", "/")
	if !strings.HasPrefix(main, "/") {
		main = "/" + main
	}
	return path.Clean(main)
}

func splitPathSegments(p string) []string {
	clean := strings.Trim(path.Clean(p), "/")
	if clean == "" {
		return []string{}
	}
	return strings.Split(clean, "/")
}

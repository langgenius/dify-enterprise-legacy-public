package audit

import (
	"net"
	"net/http"
	"strings"
)

// clientIP returns the IP reported by the proxy directly in front of the gateway,
// or the peer address if no proxy reported one
func clientIP(r *http.Request) string {
	entries := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if ip := strings.TrimSpace(entries[len(entries)-1]); ip != "" {
		return ip
	}
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

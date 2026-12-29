package events

import (
	"net"
	"net/http"
	"strings"
)

// GetClientIP extracts the client IP from common proxy headers.
func GetClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}

	xForwardedFor := r.Header.Get("X-Forwarded-For")
	if xForwardedFor != "" {
		ips := strings.Split(xForwardedFor, ",")
		ip := strings.TrimSpace(ips[0])
		if ip != "" {
			return ip
		}
	}

	xRealIP := r.Header.Get("X-Real-Ip")
	if xRealIP != "" {
		return xRealIP
	}

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}

	// verify ip is valid
	if net.ParseIP(ip) == nil {
		return ""
	}

	return ip
}

package audit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIP(t *testing.T) {
	const (
		forged = "6.6.6.6"
		client = "203.0.113.5"
		peer   = "10.0.0.5"
	)
	tests := []struct {
		name       string
		forwarded  []string
		realIP     string
		remoteAddr string
		want       string
	}{
		{"proxy replaces the header", []string{client}, "", peer + ":1234", client},
		{"proxy extends a forged header", []string{forged + ", " + client}, "", peer + ":1234", client},
		{"proxy adds a second header line", []string{forged, client}, "", peer + ":1234", client},
		{"last entry wins over X-Real-IP", []string{client}, forged, peer + ":1234", client},
		{"IPv6 entry", []string{forged + ",2001:db8::1"}, "", peer + ":1234", "2001:db8::1"},
		{"empty last entry does not fall back to a forged one", []string{forged + ", "}, "", peer + ":1234", peer},
		{"no X-Forwarded-For uses X-Real-IP", nil, client, peer + ":1234", client},
		{"no headers uses the peer", nil, "", peer + ":1234", peer},
		{"IPv6 peer", nil, "", "[2001:db8::2]:1234", "2001:db8::2"},
		{"peer without a port", nil, "", "@", "@"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			r.RemoteAddr = tt.remoteAddr
			for _, line := range tt.forwarded {
				r.Header.Add("X-Forwarded-For", line)
			}
			if tt.realIP != "" {
				r.Header.Set("X-Real-IP", tt.realIP)
			}
			if got := clientIP(r); got != tt.want {
				t.Fatalf("clientIP = %q, want %q", got, tt.want)
			}
		})
	}
}

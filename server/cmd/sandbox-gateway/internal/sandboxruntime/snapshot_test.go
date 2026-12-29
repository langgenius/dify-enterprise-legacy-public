package sandboxruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

// saveServer stands in for a sandbox runtime, capturing the request body and
// replying with a valid save stream plus its trailers.
func saveServer(t *testing.T, captured *saveRequest, payload []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(captured); err != nil && err != io.EOF {
			t.Errorf("decode save request: %v", err)
		}
		sum := sha256.Sum256(payload)
		w.Header().Set("Trailer", trailerStatus+", "+trailerSha256)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
		w.Header().Set(trailerStatus, statusOK)
		w.Header().Set(trailerSha256, hex.EncodeToString(sum[:]))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func clientFor(t *testing.T, srv *httptest.Server, excludes []string) (Client, string) {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{
		Port:     int32(port),
		Excludes: excludes,
	}), host
}

// The gateway's configured excludes must reach the runtime in the save body;
// they are no longer environment on the sandbox pod.
func TestSaveSnapshotSendsConfiguredExcludes(t *testing.T) {
	var got saveRequest
	srv := saveServer(t, &got, []byte("archive-bytes"))
	want := []string{"*.log", "**/node_modules", "!keep.log"}

	client, host := clientFor(t, srv, want)
	if _, err := client.SaveSnapshot(t.Context(), host); err != nil {
		t.Fatalf("SaveSnapshot: %v", err)
	}
	if len(got.Excludes) != len(want) {
		t.Fatalf("excludes = %v, want %v", got.Excludes, want)
	}
	for i := range want {
		if got.Excludes[i] != want[i] {
			t.Fatalf("excludes = %v, want %v", got.Excludes, want)
		}
	}
}

// With none configured the runtime must still get a well-formed body, so it
// falls back to its own defaults rather than failing to parse.
func TestSaveSnapshotSendsEmptyExcludes(t *testing.T) {
	for name, excludes := range map[string][]string{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			var got saveRequest
			srv := saveServer(t, &got, []byte("archive-bytes"))
			client, host := clientFor(t, srv, excludes)
			if _, err := client.SaveSnapshot(t.Context(), host); err != nil {
				t.Fatalf("SaveSnapshot: %v", err)
			}
			if len(got.Excludes) != 0 {
				t.Errorf("excludes = %v, want none", got.Excludes)
			}
		})
	}
}

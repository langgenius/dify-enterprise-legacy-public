package sandboxruntime

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func replyWith(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestErrorFromResponseMapsEveryKnownReason(t *testing.T) {
	for code, want := range envelopeKinds {
		resp := replyWith(500, `{"error":{"code":"`+code+`","message":"detail here"}}`)
		got := errorFromResponse(resp, "sb-1")
		if !errors.Is(got, want) {
			t.Errorf("code %q mapped to %v, want %v", code, got.kind, want)
		}
		if got.Reason != code || got.Detail() != "detail here" {
			t.Errorf("code %q: %+v", code, got)
		}
	}
}

// home_unavailable and unauthorized both come from a pod that answered the
// request, so they must never resolve to ErrUnreachable: that would make a
// biz-layer caller report them as sandbox_not_found, discarding the
// runtime's own diagnosis.
func TestErrorFromResponseMapsHomeUnavailableAndUnauthorizedToFailure(t *testing.T) {
	for code, status := range map[string]int{"home_unavailable": 500, "unauthorized": 401} {
		resp := replyWith(status, `{"error":{"code":"`+code+`","message":"detail here"}}`)
		got := errorFromResponse(resp, "sb-1")
		if !errors.Is(got, ErrFailed) {
			t.Errorf("code %q kind = %v, want ErrFailed", code, got.kind)
		}
		if errors.Is(got, ErrUnreachable) {
			t.Errorf("code %q must not resolve to ErrUnreachable", code)
		}
	}
}

func TestErrorFromResponseMapsUnknownReasonToFailure(t *testing.T) {
	resp := replyWith(507, `{"error":{"code":"quota_exhausted","message":"from a newer runtime"}}`)
	got := errorFromResponse(resp, "sb-1")
	if !errors.Is(got, ErrFailed) {
		t.Fatalf("kind = %v, want ErrFailed", got.kind)
	}
	if got.Reason != "quota_exhausted" || got.StatusCode != 507 {
		t.Fatalf("got %+v", got)
	}
}

// The flat shape is what an earlier draft assumed. It must not parse into an
// empty reason that silently becomes a detail-free generic failure.
func TestErrorFromResponseSurvivesUnexpectedBodies(t *testing.T) {
	for name, body := range map[string]string{
		"empty":     "",
		"not json":  "<html>502 Bad Gateway</html>",
		"flat":      `{"error":"snapshot_busy","message":"wrong shape"}`,
		"truncated": `{"error":{"code":"snapshot_b`,
	} {
		t.Run(name, func(t *testing.T) {
			got := errorFromResponse(replyWith(502, body), "sb-1")
			if got == nil {
				t.Fatal("nil error for a non-200 reply")
			}
			if !errors.Is(got, ErrFailed) {
				t.Fatalf("kind = %v, want ErrFailed", got.kind)
			}
			if got.StatusCode != 502 {
				t.Fatalf("StatusCode = %d, want 502", got.StatusCode)
			}
		})
	}
}

// A bare 404 is what a stale pod IP now owned by something else answers with:
// nothing is listening for the snapshot API, so it is an addressing failure,
// not an operation failure. A 404 that does carry a code is the runtime
// speaking and must keep the code's own kind.
func TestErrorFromResponseTreatsBareNotFoundAsUnreachable(t *testing.T) {
	got := errorFromResponse(replyWith(404, "404 page not found"), "sb-1")
	if !errors.Is(got, ErrUnreachable) {
		t.Fatalf("kind = %v, want ErrUnreachable", got.kind)
	}
	withCode := errorFromResponse(replyWith(404, `{"error":{"code":"snapshot_absent","message":"gone"}}`), "sb-1")
	if !errors.Is(withCode, ErrFailed) {
		t.Fatalf("kind = %v, want ErrFailed for a coded 404", withCode.kind)
	}
}

func TestErrorMessageCarriesReasonAndDetail(t *testing.T) {
	e := &Error{PodHost: "127.0.0.1", StatusCode: 409, Reason: "snapshot_busy",
		Message: "another operation is in progress", kind: ErrBusy}
	msg := e.Error()
	for _, want := range []string{"127.0.0.1", "409", "snapshot_busy", "another operation is in progress"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q missing %q", msg, want)
		}
	}
}

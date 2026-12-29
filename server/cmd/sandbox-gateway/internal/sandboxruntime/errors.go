package sandboxruntime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

var (
	ErrUnreachable      = errors.New("sandbox runtime unreachable")
	ErrBusy             = errors.New("sandbox runtime is already running a snapshot operation")
	ErrArchiveMalformed = errors.New("sandbox runtime rejected the archive as malformed")
	ErrSizeExceeded     = errors.New("save stream exceeded the configured cap")
	ErrIntegrity        = errors.New("save stream failed integrity verification")
	ErrFailed           = errors.New("sandbox runtime reported an operation failure")
)

// envelopeKinds is the only place the runtime's error codes appear.
var envelopeKinds = map[string]error{
	"snapshot_busy":     ErrBusy,             // 409, both ops
	"home_unavailable":  ErrFailed,           // 500, both ops
	"unauthorized":      ErrFailed,           // 401, auth middleware
	"archive_malformed": ErrArchiveMalformed, // 400, restore
	"snapshot_failed":   ErrFailed,           // 500, save
	"restore_failed":    ErrFailed,           // 500, restore
}

// kindFor resolves an envelope code. A code this build has never seen is still
// a real failure, so it resolves to ErrFailed rather than being guessed at.
func kindFor(code string) error {
	if kind, ok := envelopeKinds[code]; ok {
		return kind
	}
	return ErrFailed
}

// Error describes a failed archive call to the runtime at PodHost.
type Error struct {
	PodHost    string
	StatusCode int    // 0 when the call failed before a response arrived
	Reason     string // envelope code, empty when the runtime sent none
	Message    string
	kind       error
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "sandbox %s: %v", e.PodHost, e.kind)
	if e.StatusCode != 0 {
		fmt.Fprintf(&b, " (http %d)", e.StatusCode)
	}
	if e.Reason != "" {
		fmt.Fprintf(&b, " reason=%s", e.Reason)
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.kind }

// Detail is the runtime's own message, for embedding in a caller's error
// without repeating the runtime address.
func (e *Error) Detail() string {
	if e.Message != "" {
		return e.Message
	}
	return e.kind.Error()
}

func newError(podHost string, kind error, msg string) *Error {
	return &Error{PodHost: podHost, kind: kind, Message: msg}
}

func errorFromResponse(resp *http.Response, podHost string) *Error {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxReplyBytes))
	_ = json.Unmarshal(body, &env)

	kind := kindFor(env.Error.Code)
	if env.Error.Code == "" && resp.StatusCode == http.StatusNotFound {
		kind = ErrUnreachable
	}
	return &Error{
		PodHost:    podHost,
		StatusCode: resp.StatusCode,
		Reason:     env.Error.Code,
		Message:    env.Error.Message,
		kind:       kind,
	}
}

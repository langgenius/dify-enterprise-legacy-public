package sandboxruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
)

const (
	pathSaveSnapshot    = "/v1/snapshot/save"
	pathRestoreSnapshot = "/v1/snapshot/restore"
	pathSaveState       = "/v1/state/save"
	pathRestoreState    = "/v1/state/restore"

	trailerStatus = "X-Snapshot-Status"
	trailerSha256 = "X-Snapshot-Sha256"
	statusOK      = "ok"
)

// SaveSnapshotResult is a verified save stream.
type SaveSnapshotResult struct {
	Archive []byte
	Bytes   int64
	SHA256  string
}

// SaveStateMeta describes the verified compressed stream written to the caller.
type SaveStateMeta struct {
	Bytes  int64
	SHA256 string
}

// RestoreSnapshotResult mirrors the runtime's RestoreResponse.
type RestoreSnapshotResult struct {
	Entries      int   `json:"entries"`
	BytesWritten int64 `json:"bytes_written"`
}

// saveRequest mirrors the runtime's SaveRequest body.
type saveRequest struct {
	Excludes []string `json:"excludes"`
}

func (c *client) SaveSnapshot(ctx context.Context, podHost string) (*SaveSnapshotResult, error) {
	body, err := json.Marshal(saveRequest{Excludes: c.excludes})
	if err != nil {
		return nil, newError(podHost, ErrFailed, "encode save request: "+err.Error())
	}
	var buf bytes.Buffer
	meta, err := c.saveStream(ctx, podHost, pathSaveSnapshot, bytes.NewReader(body), c.maxSaveBytes, &buf)
	if err != nil {
		return nil, err
	}
	return &SaveSnapshotResult{Archive: buf.Bytes(), Bytes: meta.Bytes, SHA256: meta.SHA256}, nil
}

func (c *client) SaveStateStream(ctx context.Context, podHost string, maxBytes int64, dst io.Writer) (*SaveStateMeta, error) {
	return c.saveStream(ctx, podHost, pathSaveState, nil, maxBytes, dst)
}

func (c *client) saveStream(ctx context.Context, podHost, path string, body io.Reader, maxBytes int64, dst io.Writer) (*SaveStateMeta, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := c.post(ctx, path, podHost, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.do(req, podHost)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	hasher := sha256.New()
	limit := maxBytes
	if limit < math.MaxInt64 {
		limit++
	}
	n, copyErr := io.Copy(io.MultiWriter(dst, hasher), io.LimitReader(resp.Body, limit))
	if n > maxBytes {
		cancel()
		return nil, newError(podHost, ErrSizeExceeded, fmt.Sprintf("stream exceeded %d bytes", maxBytes))
	}
	if copyErr != nil {
		return nil, newError(podHost, ErrIntegrity, copyErr.Error())
	}

	// Trailers are populated only once the body has been read to EOF.
	if got := resp.Trailer.Get(trailerStatus); got != statusOK {
		return nil, newError(podHost, ErrIntegrity,
			fmt.Sprintf("status trailer %q, want %q", got, statusOK))
	}
	sum := hex.EncodeToString(hasher.Sum(nil))
	if want := resp.Trailer.Get(trailerSha256); want != sum {
		return nil, newError(podHost, ErrIntegrity,
			fmt.Sprintf("sha256 %s, runtime reported %s", sum, want))
	}
	return &SaveStateMeta{Bytes: n, SHA256: sum}, nil
}

func (c *client) RestoreSnapshot(ctx context.Context, podHost string, archive io.Reader) (*RestoreSnapshotResult, error) {
	return c.restoreStream(ctx, podHost, pathRestoreSnapshot, archive)
}

func (c *client) RestoreStateStream(ctx context.Context, podHost string, src io.Reader) (*RestoreSnapshotResult, error) {
	return c.restoreStream(ctx, podHost, pathRestoreState, src)
}

func (c *client) restoreStream(ctx context.Context, podHost, path string, archive io.Reader) (*RestoreSnapshotResult, error) {
	req, err := c.post(ctx, path, podHost, archive)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.do(req, podHost)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	var out RestoreSnapshotResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReplyBytes)).Decode(&out); err != nil {
		return nil, newError(podHost, ErrFailed, "unreadable restore reply: "+err.Error())
	}
	return &out, nil
}

package service_api_router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"google.golang.org/protobuf/encoding/protojson"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/runtimeproxy"
)

const pathDifyFilesUpload = "/files/appdeploy/upload"

const maxUserFieldBytes = 512

// maxSpooledUploadBytes bounds what may be buffered while the user field is
// still ahead in the stream. It is Dify's largest default upload ceiling
// (UPLOAD_VIDEO_FILE_SIZE_LIMIT), so no upload Dify would have taken is refused
// here for being spooled.
const maxSpooledUploadBytes = 100 << 20

var (
	errUserFieldMissing = errors.New("service_api_router: user form field is required")
	errUploadTooLarge   = errors.New("service_api_router: upload exceeds the spool limit")
)

// applyFileUpload mints a per-request grant instead of reusing the resolved
// route: owner varies with user on every call, so unlike a run this can never
// sit behind resolve's route cache.
func (m *Middleware) applyFileUpload(
	w http.ResponseWriter,
	r *http.Request,
	next caddyhttp.Handler,
	route *apprunnerroute.CachedRoute,
) error {
	reader, err := r.MultipartReader()
	if err != nil {
		return badRequest(w, "invalid multipart form")
	}
	user, spool, err := readUserField(reader)
	if err != nil {
		closeSpool(spool)
		return respondUploadError(w, err)
	}

	grant, status, err := m.mintFileGrant(r.Context(), route, user)
	if err != nil || (status != http.StatusOK && status != http.StatusBadRequest) {
		closeSpool(spool)
		return runtimeproxy.WriteError(w, runtimeproxy.Response{
			Status:  http.StatusServiceUnavailable,
			Code:    codeFileGrantUnavailable,
			Message: "file upload is temporarily unavailable",
		})
	}
	if status == http.StatusBadRequest {
		closeSpool(spool)
		return badRequest(w, "user is invalid")
	}

	body, contentType := streamMultipartBody(spool, reader)
	r.Body = body
	r.ContentLength = -1
	r.Header.Set("Content-Type", contentType)
	r.URL.Path = pathDifyFilesUpload
	r.URL.RawPath = ""
	r.Header.Set("Authorization", "Bearer "+grant.GetGrant())
	caddyhttp.SetVar(r.Context(), runtimeproxy.UpstreamVar, m.fileAPIUpstream)
	return next.ServeHTTP(w, r)
}

func respondUploadError(w http.ResponseWriter, err error) error {
	switch {
	case errors.Is(err, errUserFieldMissing):
		return badRequest(w, "user form field is required")
	case errors.Is(err, errUploadTooLarge):
		return runtimeproxy.WriteError(w, runtimeproxy.Response{
			Status:  http.StatusRequestEntityTooLarge,
			Code:    codeFileTooLarge,
			Message: "File size exceeded.",
		})
	default:
		return badRequest(w, "invalid multipart form")
	}
}

func badRequest(w http.ResponseWriter, message string) error {
	return runtimeproxy.WriteError(w, runtimeproxy.Response{
		Status:  http.StatusBadRequest,
		Code:    codeInvalidParam,
		Message: message,
	})
}

// spooledPart is a part that arrived before the user field, held on an unlinked
// temp file: the bytes live exactly as long as the descriptor, so no failure
// path can leave one behind.
type spooledPart struct {
	header textproto.MIMEHeader
	body   *os.File
}

// readUserField reads the form up to and including the user field. Dify parses
// the whole form before it looks at user, so field order is the client's to
// choose; a client that sends its file first pays for it in a temp file rather
// than in a rejection.
func readUserField(reader *multipart.Reader) (string, []spooledPart, error) {
	var spool []spooledPart
	budget := int64(maxSpooledUploadBytes)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return "", spool, errUserFieldMissing
		}
		if err != nil {
			return "", spool, err
		}
		if part.FormName() == "user" {
			user, err := readUserValue(part)
			return user, spool, err
		}
		spooled, read, err := spoolPart(part, budget)
		if spooled != nil {
			spool = append(spool, spooledPart{header: part.Header, body: spooled})
		}
		if err != nil {
			return "", spool, err
		}
		budget -= read
	}
}

func readUserValue(part *multipart.Part) (string, error) {
	value, err := io.ReadAll(io.LimitReader(part, maxUserFieldBytes+1))
	if err != nil {
		return "", err
	}
	if len(value) > maxUserFieldBytes {
		return "", fmt.Errorf("service_api_router: user field exceeds %d bytes", maxUserFieldBytes)
	}
	return string(value), nil
}

func spoolPart(part *multipart.Part, budget int64) (*os.File, int64, error) {
	file, err := os.CreateTemp("", "appdeploy-upload-")
	if err != nil {
		return nil, 0, err
	}
	if err := os.Remove(file.Name()); err != nil {
		_ = file.Close()
		return nil, 0, err
	}
	read, err := io.Copy(file, io.LimitReader(part, budget+1))
	if err != nil {
		return file, read, err
	}
	if read > budget {
		return file, read, errUploadTooLarge
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return file, read, err
	}
	return file, read, nil
}

func closeSpool(spool []spooledPart) {
	for _, part := range spool {
		_ = part.body.Close()
	}
}

// streamMultipartBody re-frames the spooled parts and everything still unread
// into a body piped straight to the upstream request: each chunk read from the
// client is written to the pipe and then forgotten, so a file that arrived after
// the user field is never held anywhere.
func streamMultipartBody(spool []spooledPart, reader *multipart.Reader) (io.ReadCloser, string) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		defer closeSpool(spool)
		if err := copyMultipartParts(mw, spool, reader); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.CloseWithError(mw.Close())
	}()
	return pr, mw.FormDataContentType()
}

func copyMultipartParts(mw *multipart.Writer, spool []spooledPart, reader *multipart.Reader) error {
	for _, part := range spool {
		if err := copyMultipartPart(mw, part.header, part.body); err != nil {
			return err
		}
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := copyMultipartPart(mw, part.Header, part); err != nil {
			return err
		}
	}
}

func copyMultipartPart(mw *multipart.Writer, header textproto.MIMEHeader, body io.Reader) error {
	dst, err := mw.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, body)
	return err
}

// mintFileGrant sends the route enterprise already resolved (tenant/app/
// environment) plus the per-request user; unlike the route lookup, the result
// is never cached here -- biz.FileGrantIssuer owns that behind the RPC.
func (m *Middleware) mintFileGrant(
	ctx context.Context,
	route *apprunnerroute.CachedRoute,
	user string,
) (*appdeployv1.MintServiceApiFileGrantResponse, int, error) {
	body, err := json.Marshal(struct {
		TenantID      string `json:"tenant_id"`
		AppID         string `json:"app_id"`
		EnvironmentID string `json:"environment_id"`
		User          string `json:"user"`
	}{
		TenantID:      route.TenantID,
		AppID:         route.AppID,
		EnvironmentID: route.EnvironmentID,
		User:          user,
	})
	if err != nil {
		return nil, 0, err
	}

	ctx, cancel := context.WithTimeout(ctx, enterpriseTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.fileGrantURL, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(enterpriseSecretKeyHeader, m.InnerSecret)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil, resp.StatusCode, nil
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, err
	}
	var reply appdeployv1.MintServiceApiFileGrantResponse
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &reply); err != nil {
		return nil, 0, fmt.Errorf("decode file grant reply: %w", err)
	}
	return &reply, http.StatusOK, nil
}

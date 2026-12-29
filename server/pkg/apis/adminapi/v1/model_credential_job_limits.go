package v1

import (
	"bytes"
	"io"
	"net/http"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	MaxModelCredentialJobItems     = 500
	MaxModelCredentialJobBodyBytes = 1 << 20
)

func ModelCredentialJobBodyTooLarge() error {
	return kerrors.New(http.StatusRequestEntityTooLarge, "MODEL_CREDENTIAL_JOB_BODY_TOO_LARGE", "provide a credential job body of at most 1 MiB")
}

// DecodeRequestWithCredentialJobLimit bounds the body before the default decoder reads it.
// Limiting the reader also covers requests that do not declare a Content-Length.
func DecodeRequestWithCredentialJobLimit(r *http.Request, v any) error {
	switch v.(type) {
	case *SubmitModelCredentialJobReq, *SubmitToolCredentialJobReq:
		// Apply the same limit at both the public and internal HTTP boundaries.
	default:
		return khttp.DefaultRequestDecoder(r, v)
	}
	if r.ContentLength > MaxModelCredentialJobBodyBytes {
		return ModelCredentialJobBodyTooLarge()
	}
	body := &io.LimitedReader{R: r.Body, N: MaxModelCredentialJobBodyBytes + 1}
	r.Body = struct {
		io.Reader
		io.Closer
	}{body, r.Body}
	var err error
	if tool, ok := v.(*SubmitToolCredentialJobReq); ok {
		err = decodeToolCredentialJob(r, tool)
	} else {
		err = khttp.DefaultRequestDecoder(r, v)
	}
	if body.N == 0 {
		return ModelCredentialJobBodyTooLarge()
	}
	return err
}

// decodeToolCredentialJob keeps the tool assignment contract strict across JSON and protobuf.
// Codec errors use a fixed message because rejected inputs can contain credential material.
func decodeToolCredentialJob(r *http.Request, req *SubmitToolCredentialJobReq) error {
	invalidBody := kerrors.BadRequest("INVALID_TOOL_CREDENTIAL_JOB", "provide a tool credential job with only the supported fields")
	if codec, ok := khttp.CodecForRequest(r, "Content-Type"); ok && (codec.Name() == "json" || codec.Name() == "protojson") {
		data, err := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(data))
		if err != nil || (len(data) != 0 && protojson.Unmarshal(data, req) != nil) {
			return invalidBody
		}
		return nil
	}

	if err := khttp.DefaultRequestDecoder(r, req); err != nil {
		return invalidBody
	}
	if len(req.ProtoReflect().GetUnknown()) != 0 {
		return invalidBody
	}
	for _, item := range req.Items {
		if item != nil && len(item.ProtoReflect().GetUnknown()) != 0 {
			return invalidBody
		}
	}
	return nil
}

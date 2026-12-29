package oss

import (
	"encoding/xml"
	"net/http"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
)

var (
	ErrorContentLengthRequired = errors.BadRequest("MissingContentLength", "Content-Length header is required")
	ErrorObjectTooLarge        = errors.BadRequest("EntityTooLarge", "Object too large")
	ErrorObjectNotFound        = errors.NotFound("NoSuchKey", "Object not found")
	ErrorBucketNotFound        = errors.NotFound("NoSuchBucket", "Bucket not found")
	ErrorInvalidBucketName     = errors.BadRequest("InvalidBucketName", "Invalid bucket name")
	ErrorInvalidRange          = errors.New(http.StatusRequestedRangeNotSatisfiable, "InvalidRange", "The requested range is not satisfiable")
	ErrorInternal              = func(err error) error {
		return errors.InternalServer("InternalError", err.Error())
	}
)

// see https://docs.aws.amazon.com/AmazonS3/latest/API/ErrorResponses.html
type s3Error struct {
	XMLName xml.Name `xml:"Error"`
	Code    string   `xml:"Code"`
	Message string   `xml:"Message"`
}

func S3ErrorEncoder(defaultEncoder kratoshttp.EncodeErrorFunc) kratoshttp.EncodeErrorFunc {

	return func(w http.ResponseWriter, r *http.Request, err error) {
		path := r.URL.Path
		if strings.HasPrefix(path, "/oss/") {
			se := errors.FromError(err)
			s3Err := s3Error{
				Code:    se.Reason,
				Message: se.Message,
			}

			xmlData, marshalErr := xml.Marshal(s3Err)
			if marshalErr != nil {
				// Fallback to default encoder if XML marshaling fails
				defaultEncoder(w, r, err)
				return
			}

			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(int(se.Code))
			_, _ = w.Write([]byte(xml.Header + string(xmlData)))
			return
		}

		// Use default encoder for non-OSS endpoints
		defaultEncoder(w, r, err)
	}
}

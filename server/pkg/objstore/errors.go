package objstore

import (
	"errors"
	"net/http"
	"os"

	"cloud.google.com/go/storage"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	aliyun "github.com/aliyun/aliyun-oss-go-sdk/oss"
	"github.com/huaweicloud/huaweicloud-sdk-go-obs/obs"
	cos "github.com/tencentyun/cos-go-sdk-v5"
	"github.com/volcengine/ve-tos-golang-sdk/v2/tos"
)

// IsObjectMissing recognizes confirmed absence from the supported backends.
// Raw Load and Delete errors carry information that some Exists methods lose.
func IsObjectMissing(err error) bool {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, storage.ErrObjectNotExist) {
		return true
	}
	if response, ok := errors.AsType[interface {
		error
		HTTPStatusCode() int
	}](err); ok {
		return response.HTTPStatusCode() == http.StatusNotFound
	}
	if response, ok := errors.AsType[*azcore.ResponseError](err); ok {
		return response.StatusCode == http.StatusNotFound
	}
	if response, ok := errors.AsType[*cos.ErrorResponse](err); ok && response.Response != nil {
		return response.Response.StatusCode == http.StatusNotFound
	}
	if response, ok := errors.AsType[aliyun.ServiceError](err); ok {
		return response.StatusCode == http.StatusNotFound
	}
	if response, ok := errors.AsType[*tos.TosServerError](err); ok {
		return response.StatusCode == http.StatusNotFound || (response.StatusCode == 0 && response.Code == "NoSuchKey")
	}
	if response, ok := errors.AsType[obs.ObsError](err); ok {
		return response.StatusCode == http.StatusNotFound
	}
	if response, ok := errors.AsType[interface {
		error
		ErrorCode() string
	}](err); ok {
		return response.ErrorCode() == "NoSuchKey" || response.ErrorCode() == "NotFound"
	}
	return false
}

package apiv1

import (
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
)

// innerResult is implemented by every response type of the generated client.
type innerResult interface {
	StatusCode() int
	ContentType() string
	GetBody() []byte
}

// checkInner surfaces transport errors and non-2xx statuses (other than the
// accepted ones) of a generated client call as *utils.HTTPError.
func checkInner(res innerResult, err error, acceptedStatusCodes ...int) error {
	if err != nil {
		return err
	}
	return utils.CheckStatus(res.StatusCode(), res.GetBody(), acceptedStatusCodes...)
}

// expectJSON returns the body the generated client decoded, failing when the
// response carried none (an undeclared status or a non-JSON content type).
// The raw body is deliberately left out of the error: endpoints such as
// credentials/resolve return plaintext secrets, and errors end up in logs.
func expectJSON[T any](res innerResult, body *T) (*T, error) {
	if body == nil {
		return nil, fmt.Errorf("unexpected dify response %d %q (%d bytes)", res.StatusCode(), res.ContentType(), len(res.GetBody()))
	}
	return body, nil
}

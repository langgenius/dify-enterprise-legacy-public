package enterprise

import "errors"

var (
	ErrNotImplemented = errors.New("not implemented")
)

func shouldLogError(err error) bool {
	return !errors.Is(err, ErrNotImplemented)
}

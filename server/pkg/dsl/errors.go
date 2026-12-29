package dsl

import "errors"

var (
	ErrInvalidDSL                  = errors.New("dsl: invalid dsl")
	ErrProviderIDInvalid           = errors.New("dsl: provider id invalid")
	ErrWorkflowVersionNotFound     = errors.New("dsl: workflow version not found")
	ErrWorkflowVersionNotPublished = errors.New("dsl: workflow version is not published")
)

// ProviderIDInvalidError reports a malformed plugin/provider id (not the
// plugin-org/plugin-name/provider three-segment form), carrying the raw value.
type ProviderIDInvalidError struct {
	ProviderID string
}

func (e *ProviderIDInvalidError) Error() string { return ErrProviderIDInvalid.Error() }
func (e *ProviderIDInvalidError) Unwrap() error { return ErrProviderIDInvalid }

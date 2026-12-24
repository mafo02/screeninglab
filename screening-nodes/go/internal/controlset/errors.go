package controlset

import "fmt"

type ErrorCategory string

const (
	InvalidRepresentation ErrorCategory = "invalid_representation"
	UnsupportedCapability ErrorCategory = "unsupported_capability"
	ResourceLimit         ErrorCategory = "resource_limit"
	RequestTooLarge       ErrorCategory = "request_too_large"
	IncompatibleSemantics ErrorCategory = "incompatible_semantics"
	IdentityConflict      ErrorCategory = "identity_conflict"
	IdentityNotFound      ErrorCategory = "identity_not_found"
)

type Error struct {
	Category ErrorCategory
	Err      error
}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func Categorize(category ErrorCategory, err error) error {
	if err == nil {
		return nil
	}
	return &Error{Category: category, Err: err}
}

func categoryError(category ErrorCategory, format string, values ...any) error {
	return Categorize(category, fmt.Errorf(format, values...))
}

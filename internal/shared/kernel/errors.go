package kernel

import "errors"

// Kind classifies an application error (ADR-0077).
type Kind string

// The error kinds.
const (
	KindInvalidInput    Kind = "invalid_input"
	KindUnauthenticated Kind = "unauthenticated"
	KindForbidden       Kind = "forbidden"
	KindNotFound        Kind = "not_found"
	KindConflict        Kind = "conflict"
	KindRateLimited     Kind = "rate_limited"
	KindContentTooLarge Kind = "content_too_large" // ADR-0090
	KindUnavailable     Kind = "unavailable"       // ADR-0096
	KindInternal        Kind = "internal"
)

// FieldError describes what is wrong with one input field.
type FieldError struct {
	Field   string
	Message string
}

// Error is an application error. Message and Fields may be shown to clients; the cause is only
// for logs.
type Error struct {
	Kind    Kind
	Message string
	Fields  []FieldError
	cause   error
}

// NewError returns an error of the given kind.
func NewError(kind Kind, message string) *Error {
	return &Error{Kind: kind, Message: message}
}

// WrapError returns an error of the given kind that keeps its cause.
func WrapError(kind Kind, message string, cause error) *Error {
	return &Error{Kind: kind, Message: message, cause: cause}
}

// InvalidInput returns an invalid input error with its field errors.
func InvalidInput(message string, fields ...FieldError) *Error {
	return &Error{Kind: KindInvalidInput, Message: message, Fields: fields}
}

// Error includes the cause, so it is meant for logs and not for clients.
func (e *Error) Error() string {
	if e.cause == nil {
		return e.Message
	}
	return e.Message + ": " + e.cause.Error()
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.cause }

// KindOf returns the kind of err. An error that is not an *Error counts as internal.
func KindOf(err error) Kind {
	var target *Error
	if errors.As(err, &target) {
		return target.Kind
	}
	return KindInternal
}

// Reason is a short cause of an error, such as why a token was refused. It is for logs and never
// reaches a client.
type Reason string

// Error returns the reason.
func (r Reason) Error() string { return string(r) }

// Package errors defines Cadence's unified error model.
//
// Domain and service layers return sentinel errors or *Error values that
// carry an HTTP status and a machine-readable code; the HTTP layer maps
// them to a consistent JSON envelope. Handlers never invent status codes.
package errors

import (
	"errors"
	"fmt"
	"net/http"
)

// Sentinel errors used across domains.
var (
	// ErrNotFound means the requested resource does not exist (in this
	// workspace — see the workspace authorization layer).
	ErrNotFound = New(http.StatusNotFound, "not_found", "resource not found")

	// ErrUnauthorized means no valid session.
	ErrUnauthorized = New(http.StatusUnauthorized, "unauthorized", "authentication required")

	// ErrForbidden means the user has no access to the target workspace.
	ErrForbidden = New(http.StatusForbidden, "forbidden", "no access to this workspace")

	// ErrConflict means a state or uniqueness conflict.
	ErrConflict = New(http.StatusConflict, "conflict", "conflicting state")

	// ErrValidation means request payload validation failed.
	ErrValidation = New(http.StatusBadRequest, "validation_failed", "validation failed")
)

// Error is a domain error with HTTP mapping metadata.
type Error struct {
	Status int
	Code   string
	Msg    string
	// Details optionally carries field-level validation errors:
	// map[field]message.
	Details map[string]string
}

// Error implements the error interface.
func (e *Error) Error() string {
	if len(e.Details) > 0 {
		return fmt.Sprintf("%s: %s (%d details)", e.Code, e.Msg, len(e.Details))
	}
	return e.Code + ": " + e.Msg
}

// New creates an *Error.
func New(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Msg: msg}
}

// WithDetails attaches field-level details to a validation error.
func (e *Error) WithDetails(details map[string]string) *Error {
	return &Error{Status: e.Status, Code: e.Code, Msg: e.Msg, Details: details}
}

// AsError extracts an *Error from err, returning nil if it is not one.
func AsError(err error) *Error {
	e, ok := errors.AsType[*Error](err)
	if !ok {
		return nil
	}
	return e
}

// Field builds a single-entry details map.
func Field(field, msg string) map[string]string {
	return map[string]string{field: msg}
}

// Package problem holds the errors clients are told about. Services return them, and package web sends them as
// application/problem+json. Any other error is a fault of the server: it is logged, and the client gets a plain 500.
package problem

import (
	"net/http"
	"strings"
)

type Error struct {
	Status     int
	Code       string // what clients react to, like FAVORITE_NOT_FOUND; same as in the Java backend
	Detail     string
	Field      string         // that could not be read, or ""
	Parameters map[string]any // values clients need to react to it, or nil
	Violations []Violation    // of a request with invalid values
}

func (e *Error) Error() string { return strings.TrimSpace(e.Code + " " + e.Detail) }

// With adds parameters.
func (e *Error) With(parameters map[string]any) *Error {
	e.Parameters = parameters
	return e
}

func BadRequest(code, detail string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Detail: detail}
}

func Unauthorized(code, detail string) *Error {
	return &Error{Status: http.StatusUnauthorized, Code: code, Detail: detail}
}

func Forbidden(code, detail string) *Error {
	return &Error{Status: http.StatusForbidden, Code: code, Detail: detail}
}

func NotFound(code, detail string) *Error {
	return &Error{Status: http.StatusNotFound, Code: code, Detail: detail}
}

func Conflict(code, detail string) *Error {
	return &Error{Status: http.StatusConflict, Code: code, Detail: detail}
}

func Gone(code, detail string) *Error {
	return &Error{Status: http.StatusGone, Code: code, Detail: detail}
}

// Internal is a failure whose reason the client is told.
func Internal(code, detail string) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: code, Detail: detail}
}

// BadGateway is for another server that does not answer as it should.
func BadGateway(code, detail string) *Error {
	return &Error{Status: http.StatusBadGateway, Code: code, Detail: detail}
}

package dbms

// StatusCode and its String method are trimmed from
// github.com/StevenACoffman/toerr/errors/errcode, which adapts
// github.com/remko/go-errors (MIT License, Copyright (c) 2025 Remko Tronçon).
// Error, ErrorCode, and ErrorMessage follow Ben Johnson's "Failure is your Domain"
// (https://middlemost.com/failure-is-your-domain/).

import (
	"errors"
	"strings"
)

// Status codes classify a failure by what the caller can do about it. They are the
// gRPC canonical codes a storage engine needs, named without reference to any
// transport. Values are assigned by iota, so append new codes at the end only, and
// add each one to StatusCode.String.
const (
	// StatusUnknown means no code was attached.
	StatusUnknown StatusCode = iota
	// StatusInvalidArgument means the request is wrong whatever the store's state.
	// Retrying the same request cannot succeed.
	StatusInvalidArgument
	// StatusInternal means an invariant broke: a bug, not a condition to retry.
	StatusInternal
	// StatusNotFound means the requested entity does not exist.
	StatusNotFound
	// StatusAlreadyExists means the entity a create would make is already there.
	StatusAlreadyExists
	// StatusAborted means a concurrency conflict, such as a failed transaction.
	// Retry the whole read-modify-write, not the last step.
	StatusAborted
	// StatusOutOfRange means the request reached past a valid range, such as an
	// offset past the end. Unlike StatusInvalidArgument, it may succeed once the
	// range grows.
	StatusOutOfRange
	// StatusDataLoss means unrecoverable loss or corruption of data.
	StatusDataLoss
)

// StatusCode is a transport-neutral error status code.
type StatusCode int

// SentinelError is a recognisable failure that callers match with errors.Is. Its
// values are constants, so no importer can reassign one or change what a
// comparison matches. A SentinelError is a leaf error: it carries a code and a
// user-facing message, never a cause. Values start at 1, so the zero value is
// not a recognised failure.
type SentinelError int

// codeTargetError and messageTargetError are the errors.As targets ErrorCode and
// ErrorMessage search for. Each error type in this package matches one, through
// its As method, only when it carries a code or a message, so errors.As skips
// wraps and keeps searching every branch of the tree, joins and multiple-%w
// wraps included, until it finds an error that does. Their names end in Error
// because errors.As requires a target to implement error; neither is returned.
type (
	codeTargetError    struct{ code StatusCode }
	messageTargetError struct{ msg string }
)

// Error is the package's one error type. A leaf error records a failure where it
// is first understood and sets only Code and Message. A wrapping error records
// the operation it passed through and sets only Op and Err. Never set Code and
// Err on the same Error.
//
// Callers read an error through ErrorCode and ErrorMessage rather than
// type-asserting *Error.
type Error struct {
	// Code classifies the failure; set only on leaf errors.
	Code StatusCode
	// Message is safe to show an end user; set only on leaf errors.
	Message string
	// Op names the operation, as "package.Type.Method"; set only on wrapping errors.
	Op string
	// Err is the wrapped cause; set only on wrapping errors.
	Err error
}

// String returns a transport-neutral name for the code.
func (c StatusCode) String() string {
	switch c {
	case StatusUnknown:
		return "unknown"
	case StatusInvalidArgument:
		return "invalid_argument"
	case StatusInternal:
		return "internal"
	case StatusNotFound:
		return "not_found"
	case StatusAlreadyExists:
		return "already_exists"
	case StatusAborted:
		return "aborted"
	case StatusOutOfRange:
		return "out_of_range"
	case StatusDataLoss:
		return "data_loss"
	}
	// No default arm on purpose: the exhaustive linter then fails the build until a
	// new StatusCode is named above. This return handles values outside the set.
	return "unknown"
}

// ErrorCode returns the code of the first error carrying one in errors.As's
// depth-first search of err's tree, skipping wrapping errors. When a join holds
// errors with different codes, the first in that order wins. It returns
// StatusUnknown for a nil error and StatusInternal for an error that carries no
// code: an unclassified failure escaping the package is a bug.
func ErrorCode(err error) StatusCode {
	if err == nil {
		return StatusUnknown
	}
	var t codeTargetError
	if !errors.As(err, &t) {
		return StatusInternal
	}
	return t.code
}

// ErrorMessage returns the user-facing message of the first error carrying one in
// errors.As's depth-first search of err's tree, or "" if none does. It searches
// independently of ErrorCode, so in a join the message may come from a different
// error than the code. Unlike err.Error(), it never exposes wrapped internal
// detail. When it returns "", show a generic message, never err.Error().
func ErrorMessage(err error) string {
	var t messageTargetError
	if !errors.As(err, &t) {
		return ""
	}
	return t.msg
}

// Error returns a wrapping error as its Op followed by its cause, so a chain of
// wraps reads as a logical stack trace, and a leaf error as its Message, or its
// code in words when Message is empty.
func (e *Error) Error() string {
	if e.Err != nil {
		if e.Op == "" {
			return e.Err.Error()
		}
		return e.Op + ": " + e.Err.Error()
	}
	if e.Message != "" {
		return e.Message
	}
	return strings.ReplaceAll(e.Code.String(), "_", " ")
}

// Unwrap returns the wrapped cause, so errors.Is and errors.As see through e.
func (e *Error) Unwrap() error {
	return e.Err
}

// As implements the errors.As protocol for ErrorCode and ErrorMessage: it
// matches their lookup targets when e carries a code or a message. Callers use
// ErrorCode and ErrorMessage rather than calling As.
func (e *Error) As(target any) bool {
	return asTarget(target, e.Code, e.Message)
}

// Error returns the sentinel's user-facing message.
func (s SentinelError) Error() string {
	switch s {
	case ErrKeySize:
		return "key size out of range"
	case ErrValueSize:
		return "value size out of range"
	}
	// No default arm on purpose: the exhaustive linter then fails the build until a
	// new SentinelError is named above. This return handles the zero value.
	return "unknown error"
}

// As implements the errors.As protocol for ErrorCode and ErrorMessage: it
// matches their lookup targets for a declared sentinel, never for the zero value
// or any other undeclared value.
func (s SentinelError) As(target any) bool {
	switch s {
	case ErrKeySize, ErrValueSize:
		return asTarget(target, StatusInvalidArgument, s.Error())
	}
	return false
}

// asTarget fills target with code or msg when target is a codeTargetError or
// messageTargetError and the value is set.
func asTarget(target any, code StatusCode, msg string) bool {
	switch t := target.(type) {
	case *codeTargetError:
		if code == StatusUnknown {
			return false
		}
		t.code = code
		return true
	case *messageTargetError:
		if msg == "" {
			return false
		}
		t.msg = msg
		return true
	}
	return false
}

// Error satisfies errors.As's requirement that a target implement error.
func (codeTargetError) Error() string { return "dbms: code lookup" }

// Error satisfies errors.As's requirement that a target implement error.
func (messageTargetError) Error() string { return "dbms: message lookup" }

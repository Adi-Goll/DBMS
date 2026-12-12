package proptest_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/Adi-Goll/DBMS"
)

var (
	codes = []dbms.StatusCode{
		dbms.StatusUnknown, dbms.StatusInvalidArgument, dbms.StatusInternal,
		dbms.StatusNotFound, dbms.StatusAlreadyExists, dbms.StatusAborted,
		dbms.StatusOutOfRange, dbms.StatusDataLoss,
	}
	sentinels = []dbms.SentinelError{dbms.ErrKeySize, dbms.ErrValueSize}
)

// chain is an error built from one leaf and any number of wrapping layers, with
// what the documentation says ErrorCode and ErrorMessage must report for it.
type chain struct {
	err      error
	leaf     error
	wantCode dbms.StatusCode
	wantMsg  string
}

// leaf is a leaf error with the code and user-facing message it carries.
type leaf struct {
	err  error
	code dbms.StatusCode
	msg  string
}

// drawLeaf draws a leaf error: a sentinel, or an *Error carrying any code and message.
func drawLeaf(t *rapid.T) leaf {
	if rapid.Bool().Draw(t, "sentinel leaf") {
		s := rapid.SampledFrom(sentinels).Draw(t, "sentinel")
		// spec: both sentinels have code StatusInvalidArgument (Insert's doc), and a
		// sentinel's Error is its user-facing message (SentinelError.Error's doc).
		return leaf{err: s, code: dbms.StatusInvalidArgument, msg: s.Error()}
	}
	code := rapid.SampledFrom(codes).Draw(t, "code")
	msg := rapid.String().Draw(t, "message")
	return leaf{err: &dbms.Error{Code: code, Message: msg}, code: code, msg: msg}
}

// drawWrap wraps err in one layer that adds no code and no user message: a
// domain wrap with an Op, an fmt.Errorf %w wrap, or a join with an error that
// carries neither: one from outside the domain, or a codeless domain wrap.
func drawWrap(t *rapid.T, err error) error {
	switch rapid.IntRange(0, 2).Draw(t, "layer") {
	case 0:
		return &dbms.Error{Op: rapid.String().Draw(t, "op"), Err: err}
	case 1:
		return fmt.Errorf("%s: %w", rapid.String().Draw(t, "context"), err)
	default:
		other := errors.New(rapid.String().Draw(t, "sibling"))
		if rapid.Bool().Draw(t, "codeless domain sibling") {
			// A domain wrap with no code or message must not hide a leaf in a later
			// branch of the join.
			other = &dbms.Error{Op: rapid.String().Draw(t, "sibling op"), Err: other}
		}
		if rapid.Bool().Draw(t, "sibling first") {
			return errors.Join(other, err)
		}
		return errors.Join(err, other)
	}
}

// drawChain draws a leaf wrapped in any number of layers.
func drawChain(t *rapid.T) chain {
	l := drawLeaf(t)
	want := l.code
	// spec: ErrorCode reports StatusInternal for an error that carries no code.
	if want == dbms.StatusUnknown {
		want = dbms.StatusInternal
	}
	err := l.err
	for range rapid.IntRange(0, 8).Draw(t, "layers") {
		err = drawWrap(t, err)
	}
	return chain{err: err, leaf: l.err, wantCode: want, wantMsg: l.msg}
}

// TestErrorCodeIsTheLeafCode checks that no wrapping layer hides or changes the
// code of the leaf beneath it.
//
// Callers branch on ErrorCode, never on the error's text, so a layer that lost
// the code would turn a caller's invalid-argument handling into an internal error.
func TestErrorCodeIsTheLeafCode(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := drawChain(t)
		if got := dbms.ErrorCode(c.err); got != c.wantCode {
			t.Fatalf("ErrorCode(%q) = %s, want %s", c.err, got, c.wantCode)
		}
	})
}

// TestErrorMessageIsTheLeafMessage checks that ErrorMessage reports the leaf's
// user-facing message and nothing a wrapping layer added.
//
// spec: ErrorMessage "never exposes wrapped internal detail", so ops, fmt.Errorf
// context and joined siblings must not leak into it.
func TestErrorMessageIsTheLeafMessage(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := drawChain(t)
		if got := dbms.ErrorMessage(c.err); got != c.wantMsg {
			t.Fatalf("ErrorMessage(%q) = %q, want %q", c.err, got, c.wantMsg)
		}
	})
}

// TestWrappingKeepsTheLeafReachable checks that errors.Is still finds the leaf
// through any stack of wrapping layers.
func TestWrappingKeepsTheLeafReachable(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := drawChain(t)
		if !errors.Is(c.err, c.leaf) {
			t.Fatalf("errors.Is(%q, %q) = false, want true", c.err, c.leaf)
		}
	})
}

// TestOpWrapsReadAsALogicalStackTrace checks that a stack of domain wraps prints
// each Op, outermost first, before the leaf's text.
//
// spec: Error "returns a wrapping error as its Op followed by its cause"; a wrap
// with an empty Op prints only its cause.
func TestOpWrapsReadAsALogicalStackTrace(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		l := drawLeaf(t)
		ops := rapid.SliceOf(rapid.String()).Draw(t, "ops") // innermost first
		err := l.err
		for _, op := range ops {
			err = &dbms.Error{Op: op, Err: err}
		}

		var want []string
		for _, op := range slices.Backward(ops) {
			if op != "" {
				want = append(want, op)
			}
		}
		want = append(want, l.err.Error())

		if got := err.Error(); got != strings.Join(want, ": ") {
			t.Fatalf("Error() = %q, want %q", got, strings.Join(want, ": "))
		}
	})
}

// TestStatusCodeStringNamesOnlyDefinedCodes checks that String names every
// defined code other than StatusUnknown, and reports "unknown" for any other value.
func TestStatusCodeStringNamesOnlyDefinedCodes(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		code := dbms.StatusCode(rapid.Int().Draw(t, "code"))
		defined := slices.Contains(codes, code) && code != dbms.StatusUnknown
		if got := code.String(); (got != "unknown") != defined {
			t.Fatalf("StatusCode(%d).String() = %q; defined = %t", int(code), got, defined)
		}
	})
}

// TestUndefinedSentinelIsNotARecognisedFailure checks that a SentinelError
// value outside the declared constants, including the zero value, carries no
// code and no user message.
//
// spec: "Values start at 1, so the zero value is not a recognised failure."
func TestUndefinedSentinelIsNotARecognisedFailure(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := dbms.SentinelError(rapid.Int().Draw(t, "value"))
		if slices.Contains(sentinels, s) {
			t.Skip("declared sentinel")
		}
		if got := dbms.ErrorCode(s); got != dbms.StatusInternal {
			t.Errorf("ErrorCode(SentinelError(%d)) = %s, want %s", int(s), got, dbms.StatusInternal)
		}
		if got := dbms.ErrorMessage(s); got != "" {
			t.Errorf("ErrorMessage(SentinelError(%d)) = %q, want \"\"", int(s), got)
		}
	})
}

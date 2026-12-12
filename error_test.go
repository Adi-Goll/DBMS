package dbms_test

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/Adi-Goll/DBMS"
)

// The sentinels must be constants, so no importer can reassign them or change
// what errors.Is matches. These declarations stop compiling if either becomes a
// variable.
const (
	_ = dbms.ErrKeySize
	_ = dbms.ErrValueSize
)

var (
	leaf = &dbms.Error{Code: dbms.StatusNotFound, Message: "page not found"}
	wrap = &dbms.Error{Op: "dbms.BTree.Get", Err: leaf}
	// codeless is a domain wrap with no code or message anywhere beneath it.
	codeless = &dbms.Error{Op: "dbms.flush", Err: errors.New("disk full")}
)

func TestSentinelErrorError(t *testing.T) {
	cases := []struct {
		name string
		err  dbms.SentinelError
		want string
	}{
		{name: "ErrKeySize", err: dbms.ErrKeySize, want: "key size out of range"},
		{name: "ErrValueSize", err: dbms.ErrValueSize, want: "value size out of range"},
		{name: "zero value", err: dbms.SentinelError(0), want: "unknown error"},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.err.Error()
			if got != tt.want {
				t.Errorf("SentinelError(%d).Error() = %q, want %q", int(tt.err), got, tt.want)
			}
		})
	}
}

func TestErrorCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want dbms.StatusCode
	}{
		{name: "nil error has no code", err: nil, want: dbms.StatusUnknown},
		{
			name: "error from outside the domain is internal",
			err:  errors.New("boom"),
			want: dbms.StatusInternal,
		},
		{name: "leaf reports its code", err: leaf, want: dbms.StatusNotFound},
		{name: "wrap reports the code beneath it", err: wrap, want: dbms.StatusNotFound},
		{
			name: "code survives fmt.Errorf wrapping",
			err:  fmt.Errorf("load root: %w", wrap),
			want: dbms.StatusNotFound,
		},
		{name: "sentinel reports its code", err: dbms.ErrKeySize, want: dbms.StatusInvalidArgument},
		{
			name: "sentinel code survives fmt.Errorf and Op wrapping",
			err: &dbms.Error{
				Op:  "dbms.BTree.Insert",
				Err: fmt.Errorf("%w: key length 0", dbms.ErrKeySize),
			},
			want: dbms.StatusInvalidArgument,
		},
		{
			name: "zero-value sentinel has no code, so it is internal",
			err:  dbms.SentinelError(0),
			want: dbms.StatusInternal,
		},
		{
			name: "domain error with no code beneath it is internal",
			err:  &dbms.Error{Op: "dbms.BTree.Get", Err: errors.New("boom")},
			want: dbms.StatusInternal,
		},
		{
			name: "code after a codeless join member",
			err:  errors.Join(codeless, dbms.ErrKeySize),
			want: dbms.StatusInvalidArgument,
		},
		{
			name: "code after a codeless member of a multiple %w wrap",
			err:  fmt.Errorf("%w; %w", codeless, dbms.ErrKeySize),
			want: dbms.StatusInvalidArgument,
		},
		{
			name: "code in a join beneath an Op wrap",
			err: &dbms.Error{
				Op:  "dbms.BTree.Insert",
				Err: errors.Join(codeless, dbms.ErrKeySize),
			},
			want: dbms.StatusInvalidArgument,
		},
		{
			name: "code after a zero-value sentinel join member",
			err:  errors.Join(dbms.SentinelError(0), dbms.ErrKeySize),
			want: dbms.StatusInvalidArgument,
		},
		{
			name: "code after a message-only join member",
			err:  errors.Join(&dbms.Error{Message: "try later"}, dbms.ErrKeySize),
			want: dbms.StatusInvalidArgument,
		},
		{
			name: "join with two codes reports the first in depth-first order",
			err:  errors.Join(leaf, dbms.ErrKeySize),
			want: dbms.StatusNotFound,
		},
		{
			name: "join with two codes reversed reports the other",
			err:  errors.Join(dbms.ErrKeySize, leaf),
			want: dbms.StatusInvalidArgument,
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := dbms.ErrorCode(tt.err)
			if got != tt.want {
				t.Errorf("ErrorCode(%v) = %s, want %s", tt.err, got, tt.want)
			}
		})
	}
}

func TestErrorMessage(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "nil error has no message", err: nil, want: ""},
		{name: "error from outside the domain has no message", err: errors.New("boom"), want: ""},
		{name: "leaf reports its message", err: leaf, want: "page not found"},
		{name: "wrap reports the message beneath it", err: wrap, want: "page not found"},
		{
			name: "sentinel reports its message",
			err:  dbms.ErrValueSize,
			want: "value size out of range",
		},
		{name: "zero-value sentinel has no message", err: dbms.SentinelError(0), want: ""},
		{
			name: "sentinel message hides fmt.Errorf detail and Op",
			err: &dbms.Error{
				Op:  "dbms.BTree.Insert",
				Err: fmt.Errorf("%w: value length 3001", dbms.ErrValueSize),
			},
			want: "value size out of range",
		},
		{
			name: "message hides fmt.Errorf detail",
			err:  fmt.Errorf("load root %d: %w", 7, wrap),
			want: "page not found",
		},
		{
			name: "message after a codeless join member",
			err:  errors.Join(codeless, dbms.ErrValueSize),
			want: "value size out of range",
		},
		{
			name: "message after a code-only join member",
			err:  errors.Join(&dbms.Error{Code: dbms.StatusNotFound}, dbms.ErrValueSize),
			want: "value size out of range",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := dbms.ErrorMessage(tt.err)
			if got != tt.want {
				t.Errorf("ErrorMessage(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

func TestErrorError(t *testing.T) {
	cases := []struct {
		name string
		err  *dbms.Error
		want string
	}{
		{name: "leaf prints its message", err: leaf, want: "page not found"},
		{
			name: "leaf without a message prints its code in words",
			err:  &dbms.Error{Code: dbms.StatusInvalidArgument},
			want: "invalid argument",
		},
		{
			name: "wrap prefixes its op to the cause",
			err:  wrap,
			want: "dbms.BTree.Get: page not found",
		},
		{
			name: "wrap without an op prints only the cause",
			err:  &dbms.Error{Err: leaf},
			want: "page not found",
		},
		{
			name: "nested wraps read as a logical stack trace",
			err:  &dbms.Error{Op: "dbms.DB.Get", Err: wrap},
			want: "dbms.DB.Get: dbms.BTree.Get: page not found",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.err.Error()
			if got != tt.want {
				t.Errorf("%#v.Error() = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}

func TestErrorUnwrapReachesTheCause(t *testing.T) {
	if !errors.Is(wrap, leaf) {
		t.Errorf("errors.Is(%v, %v) = false, want true", wrap, leaf)
	}
}

func TestErrorAsDoesNotMatchUnrelatedTargets(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{name: "leaf", err: leaf},
		{name: "sentinel", err: dbms.ErrKeySize},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var target *fs.PathError
			if errors.As(tt.err, &target) {
				t.Errorf("errors.As(%v, *fs.PathError) = true, want false", tt.err)
			}
		})
	}
}

func TestStatusCodeString(t *testing.T) {
	cases := []struct {
		code dbms.StatusCode
		want string
	}{
		{code: dbms.StatusUnknown, want: "unknown"},
		{code: dbms.StatusInvalidArgument, want: "invalid_argument"},
		{code: dbms.StatusInternal, want: "internal"},
		{code: dbms.StatusNotFound, want: "not_found"},
		{code: dbms.StatusAlreadyExists, want: "already_exists"},
		{code: dbms.StatusAborted, want: "aborted"},
		{code: dbms.StatusOutOfRange, want: "out_of_range"},
		{code: dbms.StatusDataLoss, want: "data_loss"},
		{code: dbms.StatusCode(-1), want: "unknown"},
	}

	for _, tt := range cases {
		t.Run(fmt.Sprintf("StatusCode(%d)", int(tt.code)), func(t *testing.T) {
			got := tt.code.String()
			if got != tt.want {
				t.Errorf("StatusCode(%d).String() = %q, want %q", int(tt.code), got, tt.want)
			}
		})
	}
}

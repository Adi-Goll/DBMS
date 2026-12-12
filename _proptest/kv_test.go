package proptest_test

import (
	"bytes"
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/Adi-Goll/DBMS"
)

// rejected is an Insert call whose key, value, or both are outside the
// documented size limits.
type rejected struct {
	key, val       []byte
	keyBad, valBad bool
}

// drawRejected draws an Insert call with at least one out-of-range size.
func drawRejected(t *rapid.T) rejected {
	// Lengths past twice a limit behave like any other out-of-range length; the
	// bound keeps each case's allocation small, not the input space narrow.
	keyLen := rapid.IntRange(0, 2*dbms.BTreeMaxKeySize).Draw(t, "key length")
	valLen := rapid.IntRange(0, 2*dbms.BTreeMaxValSize).Draw(t, "value length")
	keyBad := keyLen == 0 || keyLen > dbms.BTreeMaxKeySize
	valBad := valLen > dbms.BTreeMaxValSize
	if !keyBad && !valBad {
		// A valid Insert needs page callbacks, which the zero BTree does not have
		// and the public API cannot supply.
		t.Skip("sizes are within the limits")
	}
	fill := rapid.Byte().Draw(t, "fill")
	return rejected{
		key:    bytes.Repeat([]byte{fill}, keyLen),
		val:    bytes.Repeat([]byte{fill}, valLen),
		keyBad: keyBad,
		valBad: valBad,
	}
}

// insert calls Insert on the zero BTree. It has no page callbacks, so an Insert
// that got past validation panics: a rejected Insert must not touch storage.
func insert(r rejected) error {
	var tree dbms.BTree
	return tree.Insert(r.key, r.val)
}

// TestInsertNamesTheOutOfRangeSize checks that a rejected Insert wraps the
// sentinel for an argument that is actually out of range, and never the
// sentinel for one that is within its limit.
//
// spec: Insert wraps ErrKeySize if the key is empty or longer than
// BTreeMaxKeySize, and ErrValueSize if the value is longer than BTreeMaxValSize.
// When both are out of range, the documentation does not say which wins.
func TestInsertNamesTheOutOfRangeSize(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := drawRejected(t)
		err := insert(r)
		isKey, isVal := errors.Is(err, dbms.ErrKeySize), errors.Is(err, dbms.ErrValueSize)
		switch {
		case !isKey && !isVal:
			t.Fatalf("Insert(key len %d, val len %d) = %v, want ErrKeySize or ErrValueSize",
				len(r.key), len(r.val), err)
		case isKey && !r.keyBad:
			t.Fatalf("Insert(key len %d, val len %d) = %v; key is within its limit",
				len(r.key), len(r.val), err)
		case isVal && !r.valBad:
			t.Fatalf("Insert(key len %d, val len %d) = %v; value is within its limit",
				len(r.key), len(r.val), err)
		}
	})
}

// TestInsertRejectionIsInvalidArgument checks that every rejected Insert, for
// either reason, reports StatusInvalidArgument.
//
// Callers decide whether retrying can help from the code alone, and an
// out-of-range size never becomes valid on retry.
func TestInsertRejectionIsInvalidArgument(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		r := drawRejected(t)
		err := insert(r)
		if got := dbms.ErrorCode(err); got != dbms.StatusInvalidArgument {
			t.Fatalf("ErrorCode(Insert(key len %d, val len %d)) = %s, want %s",
				len(r.key), len(r.val), got, dbms.StatusInvalidArgument)
		}
	})
}

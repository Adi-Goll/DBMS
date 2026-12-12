package dbms_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Adi-Goll/DBMS"
)

type rejectionCase struct {
	name    string
	key     string
	val     string
	wantErr error
}

func rejectionCases() []rejectionCase {
	return []rejectionCase{
		{
			name:    "empty key",
			key:     "",
			val:     "v",
			wantErr: dbms.ErrKeySize,
		},
		{
			name:    "key one byte over the limit",
			key:     strings.Repeat("k", dbms.BTreeMaxKeySize+1),
			val:     "v",
			wantErr: dbms.ErrKeySize,
		},
		{
			name:    "value one byte over the limit",
			key:     "k",
			val:     strings.Repeat("v", dbms.BTreeMaxValSize+1),
			wantErr: dbms.ErrValueSize,
		},
	}
}

// insertRejected calls Insert on a zero BTree. The zero BTree has no page
// callbacks, so an Insert that got past validation would panic instead of
// passing: a rejected Insert must not touch storage.
func insertRejected(t *testing.T, tt rejectionCase) error {
	t.Helper()
	var tree dbms.BTree
	err := tree.Insert([]byte(tt.key), []byte(tt.val))
	if err == nil {
		t.Fatalf("Insert(key len %d, val len %d) error = nil, want %v",
			len(tt.key), len(tt.val), tt.wantErr)
	}
	return err
}

func TestBTreeInsertRejectsOutOfRangeSizes(t *testing.T) {
	for _, tt := range rejectionCases() {
		t.Run(tt.name, func(t *testing.T) {
			err := insertRejected(t, tt)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Insert(key len %d, val len %d) error = %v, want %v",
					len(tt.key), len(tt.val), err, tt.wantErr)
			}
		})
	}
}

func TestBTreeInsertRejectionsAreInvalidArgument(t *testing.T) {
	for _, tt := range rejectionCases() {
		t.Run(tt.name, func(t *testing.T) {
			err := insertRejected(t, tt)
			if got := dbms.ErrorCode(err); got != dbms.StatusInvalidArgument {
				t.Errorf("ErrorCode(%v) = %s, want %s", err, got, dbms.StatusInvalidArgument)
			}
		})
	}
}

func TestBTreeInsertRejectionsNameTheOp(t *testing.T) {
	const wantOp = "dbms.BTree.Insert"
	for _, tt := range rejectionCases() {
		t.Run(tt.name, func(t *testing.T) {
			err := insertRejected(t, tt)
			var got *dbms.Error
			if !errors.As(err, &got) {
				t.Fatalf("Insert error %v (%T) is not a *dbms.Error", err, err)
			}
			if got.Op != wantOp {
				t.Errorf("outermost Op = %q, want %q", got.Op, wantOp)
			}
		})
	}
}

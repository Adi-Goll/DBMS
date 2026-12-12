package dbms

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// BTree has no exported constructor or read method yet, so successful inserts
// can only be exercised and verified from inside the package.

type kv struct {
	key string
	val string
}

type insertCase struct {
	name    string
	inserts []kv
	want    map[string]string
}

// manyKeys returns n inserts whose values are large enough to force node splits.
func manyKeys(n int) ([]kv, map[string]string) {
	inserts := make([]kv, 0, n)
	want := make(map[string]string, n)
	for i := range n {
		key := fmt.Sprintf("key%04d", (i*7919)%n) // shuffled order
		val := strings.Repeat("v", 100) + key
		inserts = append(inserts, kv{key: key, val: val})
		want[key] = val
	}
	return inserts, want
}

// lopsided returns 100 small pairs, keys k000 to k099, that fill most of one leaf,
// followed by nBig maximum-size pairs whose keys sort just after after. A small
// pair takes about 38 bytes of a 4096-byte page and a maximum-size pair about
// 4014, so a maximum-size pair landing among the small ones leaves the node too
// uneven for an even split: nodeSplit2 must move its split point, and the left
// half can still overflow, forcing nodeSplit3's three-way split.
func lopsided(after string, nBig int) ([]kv, map[string]string) {
	const nSmall = 100
	inserts := make([]kv, 0, nSmall+nBig)
	want := make(map[string]string, nSmall+nBig)
	for i := range nSmall {
		key := fmt.Sprintf("k%03d", i)
		val := strings.Repeat("s", 20)
		inserts = append(inserts, kv{key: key, val: val})
		want[key] = val
	}
	for i := range nBig {
		prefix := fmt.Sprintf("%s-%d-", after, i)
		key := prefix + strings.Repeat("x", BTreeMaxKeySize-len(prefix))
		val := strings.Repeat("v", BTreeMaxValSize)
		inserts = append(inserts, kv{key: key, val: val})
		want[key] = val
	}
	return inserts, want
}

func insertCases() []insertCase {
	splitInserts, splitWant := manyKeys(500)
	// The big pair lands in the left half: nodeSplit2 moves the split point left
	// past it, then right again, and the left half overflows.
	earlyInserts, earlyWant := lopsided("k020", 1)
	// The big pair lands in the right half: nodeSplit2 moves the split point right
	// past it, and the left half overflows.
	lateInserts, lateWant := lopsided("k080", 1)
	afterInserts, afterWant := lopsided("z", 3)
	maxKey := strings.Repeat("k", BTreeMaxKeySize)
	maxVal := strings.Repeat("v", BTreeMaxValSize)
	return []insertCase{
		{
			name:    "single key into an empty tree",
			inserts: []kv{{key: "a", val: "1"}},
			want:    map[string]string{"a": "1"},
		},
		{
			name:    "existing key takes the latest value",
			inserts: []kv{{key: "a", val: "1"}, {key: "a", val: "2"}},
			want:    map[string]string{"a": "2"},
		},
		{
			name:    "keys inserted in descending order",
			inserts: []kv{{key: "c", val: "3"}, {key: "b", val: "2"}, {key: "a", val: "1"}},
			want:    map[string]string{"a": "1", "b": "2", "c": "3"},
		},
		{
			name:    "empty value",
			inserts: []kv{{key: "k", val: ""}},
			want:    map[string]string{"k": ""},
		},
		{
			name:    "maximum-size key and value",
			inserts: []kv{{key: maxKey, val: maxVal}},
			want:    map[string]string{maxKey: maxVal},
		},
		{
			name:    "enough keys to split nodes",
			inserts: splitInserts,
			want:    splitWant,
		},
		{
			name: "update the middle key of a multi-key leaf",
			inserts: []kv{
				{key: "a", val: "1"},
				{key: "b", val: "2"},
				{key: "c", val: "3"},
				{key: "b", val: "two"},
			},
			want: map[string]string{"a": "1", "b": "two", "c": "3"},
		},
		{
			name: "update the first key of a multi-key leaf",
			inserts: []kv{
				{key: "a", val: "1"},
				{key: "b", val: "2"},
				{key: "c", val: "3"},
				{key: "a", val: "one"},
			},
			want: map[string]string{"a": "one", "b": "2", "c": "3"},
		},
		{
			name: "update the last key of a multi-key leaf",
			inserts: []kv{
				{key: "a", val: "1"},
				{key: "b", val: "2"},
				{key: "c", val: "3"},
				{key: "c", val: "three"},
			},
			want: map[string]string{"a": "1", "b": "2", "c": "three"},
		},
		{
			name:    "maximum-size pair among small pairs, early in the leaf",
			inserts: earlyInserts,
			want:    earlyWant,
		},
		{
			name:    "maximum-size pair among small pairs, late in the leaf",
			inserts: lateInserts,
			want:    lateWant,
		},
		{
			name:    "small pairs followed by maximum-size pairs sorted after them",
			inserts: afterInserts,
			want:    afterWant,
		},
	}
}

func TestBTreeInsertStoresValues(t *testing.T) {
	for _, tt := range insertCases() {
		t.Run(tt.name, func(t *testing.T) {
			c := newC()
			for _, p := range tt.inserts {
				c.add(t, p.key, p.val)
			}

			for key, want := range tt.want {
				assertStored(t, c, key, want)
			}
		})
	}
}

func TestBTreeInsertFreesReplacedPages(t *testing.T) {
	for _, tt := range insertCases() {
		t.Run(tt.name, func(t *testing.T) {
			c := newC()
			for _, p := range tt.inserts {
				c.add(t, p.key, p.val)
			}

			got := len(c.pages)
			want := countReachable(t, c, c.tree.root)
			if got != want {
				t.Errorf("pages allocated = %d, want %d reachable from the root", got, want)
			}
		})
	}
}

func assertStored(t *testing.T, c *C, key, want string) {
	t.Helper()
	got, ok := lookup(t, c, key)
	if !ok {
		t.Errorf("lookup(%.20q) found nothing, want value len %d", key, len(want))
		return
	}
	if got != want {
		t.Errorf("lookup(%.20q) = %.20q (len %d), want %.20q (len %d)",
			key, got, len(got), want, len(want))
	}
}

// lookup descends from the root to the leaf that would hold key.
func lookup(t *testing.T, c *C, key string) (string, bool) {
	t.Helper()
	if c.tree.root == 0 {
		return "", false
	}
	node := BNode(c.tree.get(c.tree.root))
	for {
		idx := nodeLookupLE(node, []byte(key))
		switch node.btype() {
		case BNodeLeaf:
			if !bytes.Equal(node.getKey(idx), []byte(key)) {
				return "", false
			}
			return string(node.getVal(idx)), true
		case BNodeNode:
			node = BNode(c.tree.get(node.getPtr(idx)))
		default:
			t.Fatalf("node has unknown type %d", node.btype())
		}
	}
}

// countReachable counts the pages in the subtree rooted at ptr.
func countReachable(t *testing.T, c *C, ptr uint64) int {
	t.Helper()
	if ptr == 0 {
		return 0
	}
	node := BNode(c.tree.get(ptr))
	if node.btype() == BNodeLeaf {
		return 1
	}
	n := 1
	for i := range node.nkeys() {
		n += countReachable(t, c, node.getPtr(i))
	}
	return n
}

package dbms

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

type deleteEntry struct {
	ptr uint64
	key string
	val string
}

func deleteTestNode(kind uint16, entries []deleteEntry) BNode {
	node := BNode(make([]byte, BTreePageSize))
	node.setHeader(kind, u16(len(entries)))
	for i, entry := range entries {
		nodeAppendKV(node, u16(i), entry.ptr, []byte(entry.key), []byte(entry.val))
	}
	return node
}

func assertDeleteNode(t *testing.T, node BNode, kind uint16, entries []deleteEntry) {
	t.Helper()
	if node.btype() != kind || int(node.nkeys()) != len(entries) {
		t.Fatalf("header = (%d, %d), want (%d, %d)", node.btype(), node.nkeys(), kind, len(entries))
	}
	used := Header + 10*len(entries)
	for i, entry := range entries {
		idx := u16(i)
		if node.getPtr(idx) != entry.ptr || string(node.getKey(idx)) != entry.key ||
			string(node.getVal(idx)) != entry.val {
			t.Fatalf("entry %d differs from expected pointer, key, or value", i)
		}
		used += 4 + len(entry.key) + len(entry.val)
		if int(node.kvPos(idx+1)) != used {
			t.Fatalf("entry %d ends at %d, want %d", i, node.kvPos(idx+1), used)
		}
	}
	if int(node.nbytes()) != used || used > BTreePageSize {
		t.Fatalf("node size = %d, want %d within page size", node.nbytes(), used)
	}
}

func TestLeafDeletePreservesOtherEntries(t *testing.T) {
	cases := [][]deleteEntry{
		{{key: "a", val: "only"}},
		{{}, {key: "a", val: "one"}, {key: "b", val: ""}, {key: "c", val: "three"}},
		{{}, {key: strings.Repeat("k", BTreeMaxKeySize), val: strings.Repeat("v", BTreeMaxValSize)}},
	}
	for c, entries := range cases {
		for idx := range entries {
			t.Run(fmt.Sprintf("case_%d/delete_%d", c, idx), func(t *testing.T) {
				old := deleteTestNode(BNodeLeaf, entries)
				before := bytes.Clone(old)
				node := BNode(make([]byte, BTreePageSize))
				leafDelete(node, old, u16(idx))
				want := append([]deleteEntry{}, entries[:idx]...)
				want = append(want, entries[idx+1:]...)
				assertDeleteNode(t, node, BNodeLeaf, want)
				if !bytes.Equal(old, before) {
					t.Fatal("deleting changed the source page")
				}
			})
		}
	}
}

func TestNodeMergePreservesEntryOrder(t *testing.T) {
	cases := []struct {
		name        string
		kind        uint16
		left, right []deleteEntry
	}{
		{"leaves", BNodeLeaf, []deleteEntry{{}, {key: "a", val: "one"}}, []deleteEntry{{key: "b"}, {key: "c", val: "three"}}},
		{"internal", BNodeNode, []deleteEntry{{ptr: 10}, {ptr: 20, key: "a"}}, []deleteEntry{{ptr: 30, key: "b"}, {ptr: 40, key: "c"}}},
		// Header + two entry slots + their payloads fill exactly one page.
		{"full_page", BNodeLeaf, []deleteEntry{{key: "a", val: strings.Repeat("v", 3000)}}, []deleteEntry{{key: "b", val: strings.Repeat("w", 1062)}}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			left := deleteTestNode(tt.kind, tt.left)
			right := deleteTestNode(tt.kind, tt.right)
			beforeLeft, beforeRight := bytes.Clone(left), bytes.Clone(right)
			node := BNode(make([]byte, BTreePageSize))
			nodeMerge(node, left, right)
			want := append(append([]deleteEntry{}, tt.left...), tt.right...)
			assertDeleteNode(t, node, tt.kind, want)
			if !bytes.Equal(left, beforeLeft) || !bytes.Equal(right, beforeRight) {
				t.Fatal("merging changed a source page")
			}
		})
	}
}

func TestNodeReplace2KidReplacesAdjacentPair(t *testing.T) {
	all := []deleteEntry{{ptr: 10}, {ptr: 20, key: "b"}, {ptr: 30, key: "c"}, {ptr: 40, key: "d"}}
	for count := 2; count <= len(all); count++ {
		for idx := 0; idx < count-1; idx++ {
			t.Run(fmt.Sprintf("children_%d/pair_%d", count, idx), func(t *testing.T) {
				entries := all[:count]
				old := deleteTestNode(BNodeNode, entries)
				before := bytes.Clone(old)
				node := BNode(make([]byte, BTreePageSize))
				replacement := deleteEntry{ptr: 99, key: entries[idx].key}
				nodeReplace2Kid(node, old, u16(idx), replacement.ptr, []byte(replacement.key))
				want := append([]deleteEntry{}, entries[:idx]...)
				want = append(want, replacement)
				want = append(want, entries[idx+2:]...)
				assertDeleteNode(t, node, BNodeNode, want)
				if !bytes.Equal(old, before) {
					t.Fatal("replacing children changed the source page")
				}
			})
		}
	}
}

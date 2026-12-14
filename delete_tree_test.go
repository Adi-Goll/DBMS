package dbms

import (
	"bytes"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// deleteRecursiveForTest supplies root bookkeeping while BTree.Delete is absent.
// It must be replaced with a call to that method once the public API exists.
func deleteRecursiveForTest(c *C, key string) bool {
	if c.tree.root == 0 {
		return false
	}
	updated := treeDelete(&c.tree, c.tree.get(c.tree.root), []byte(key))
	if len(updated) == 0 {
		return false
	}
	c.tree.del(c.tree.root)
	if updated.btype() == BNodeNode && updated.nkeys() == 1 {
		c.tree.root = updated.getPtr(0)
	} else {
		nsplit, split := nodeSplit3(updated)
		if nsplit == 1 {
			c.tree.root = c.tree.new(split[0])
		} else {
			root := BNode(make([]byte, BTreePageSize))
			root.setHeader(BNodeNode, nsplit)
			for i, child := range split[:nsplit] {
				nodeAppendKV(root, u16(i), c.tree.new(child), child.getKey(0), nil)
			}
			c.tree.root = c.tree.new(root)
		}
	}
	return true
}

// assertTreeModel checks the whole reachable tree, including keys the model
// does not expect. Checking only lookups would miss stale keys and leaked pages.
func assertTreeModel(t *testing.T, c *C, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	seen := map[uint64]bool{}
	leafDepth := -1
	var previous []byte
	var walk func(uint64, int) []byte
	walk = func(ptr uint64, depth int) []byte {
		if seen[ptr] {
			t.Fatalf("page %d is reachable more than once", ptr)
		}
		seen[ptr] = true
		node, ok := c.pages[ptr]
		if !ok {
			t.Fatalf("missing page %d", ptr)
		}
		if len(node) != BTreePageSize || node.nbytes() > BTreePageSize || node.nkeys() == 0 {
			t.Fatalf("page %d has invalid size or key count", ptr)
		}
		for i := uint16(0); i < node.nkeys(); i++ {
			key := node.getKey(i)
			if i > 0 && bytes.Compare(node.getKey(i-1), key) >= 0 {
				t.Fatalf("page %d has unordered keys", ptr)
			}
			switch node.btype() {
			case BNodeNode:
				if first := walk(node.getPtr(i), depth+1); !bytes.Equal(first, key) {
					t.Fatalf("page %d separator differs from child minimum", ptr)
				}
			case BNodeLeaf:
				if leafDepth < 0 {
					leafDepth = depth
				}
				if leafDepth != depth {
					t.Fatal("leaves are at different depths")
				}
				if len(got) > 0 && bytes.Compare(previous, key) >= 0 {
					t.Fatal("leaf keys are not globally ordered")
				}
				previous = key
				got[string(key)] = string(node.getVal(i))
			default:
				t.Fatalf("page %d has unknown node type", ptr)
			}
		}
		return node.getKey(0)
	}
	if c.tree.root != 0 {
		walk(c.tree.root, 0)
		if val, ok := got[""]; !ok || val != "" {
			t.Fatal("missing or invalid empty-key sentinel")
		}
		delete(got, "")
	}
	if len(seen) != len(c.pages) {
		t.Fatalf("%d allocated pages, %d reachable", len(c.pages), len(seen))
	}
	if len(got) != len(want) {
		t.Fatalf("%d stored keys, want %d", len(got), len(want))
	}
	for key, val := range want {
		if actual, ok := got[key]; !ok || actual != val {
			t.Fatalf("wrong value for key %.20q", key)
		}
		assertStored(t, c, key, val)
	}
}

func TestTreeDeleteMissingPreservesPages(t *testing.T) {
	c := newC()
	inserts, want := manyKeys(500)
	for _, p := range inserts {
		c.add(t, p.key, p.val)
	}
	before := make(map[uint64][]byte, len(c.pages))
	for ptr, page := range c.pages {
		before[ptr] = bytes.Clone(page)
	}
	for _, key := range []string{"a", "key0250-missing", "z"} {
		if updated := treeDelete(&c.tree, c.tree.get(c.tree.root), []byte(key)); len(updated) != 0 {
			t.Fatalf("deleting missing key %q returned an updated node", key)
		}
		if len(c.pages) != len(before) {
			t.Fatal("deleting a missing key allocated or freed pages")
		}
		for ptr, page := range before {
			if !bytes.Equal(page, c.pages[ptr]) {
				t.Fatalf("deleting a missing key changed page %d", ptr)
			}
		}
	}
	assertTreeModel(t, c, want)
}

func TestTreeDeleteMixedOperationsMatchMap(t *testing.T) {
	for seed := int64(0); seed < 8; seed++ {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			c := newC()
			want := map[string]string{}
			keys := make([]string, 200)
			for i := range keys {
				keys[i] = fmt.Sprintf("k%05d", i)
			}
			for step := 0; step < 600; step++ {
				key := keys[rng.Intn(len(keys))]
				if rng.Intn(3) == 0 {
					_, exists := want[key]
					if deleteRecursiveForTest(c, key) != exists {
						t.Fatalf("step %d: incorrect deletion result", step)
					}
					delete(want, key)
				} else {
					val := strings.Repeat("v", rng.Intn(BTreeMaxValSize+1))
					c.add(t, key, val)
					want[key] = val
				}
				assertTreeModel(t, c, want)
			}
			for _, idx := range rng.Perm(len(keys)) {
				key := keys[idx]
				_, exists := want[key]
				if deleteRecursiveForTest(c, key) != exists {
					t.Fatalf("incorrect deletion result while draining key %q", key)
				}
				delete(want, key)
				assertTreeModel(t, c, want)
			}
			if deleteRecursiveForTest(c, "missing") {
				t.Fatal("deleting from a drained tree reported success")
			}
			c.add(t, "after-drain", "value")
			want["after-drain"] = "value"
			assertTreeModel(t, c, want)
		})
	}
}

func TestTreeDeleteLongerSeparator(t *testing.T) {
	c := newC()
	keys := []string{"", "a" + strings.Repeat("x", 900), "b" + strings.Repeat("x", 900),
		"c" + strings.Repeat("x", 900), "d" + strings.Repeat("x", 900), "e", "f"}
	entries := make([]deleteEntry, len(keys))
	want := map[string]string{}
	for i, key := range keys {
		leaf := []deleteEntry{{key: key}}
		if key != "" {
			want[key] = ""
		}
		if key == "e" {
			// The child remains above the merge threshold after deleting e,
			// but its new minimum key grows the parent by 900 bytes.
			next := deleteEntry{key: "e" + strings.Repeat("x", 900), val: strings.Repeat("v", 1500)}
			leaf = append(leaf, next)
			want[next.key] = next.val
		}
		entries[i] = deleteEntry{ptr: c.tree.new(deleteTestNode(BNodeLeaf, leaf)), key: key}
	}
	c.tree.root = c.tree.new(deleteTestNode(BNodeNode, entries))
	assertTreeModel(t, c, want)
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("deleting e must preserve the tree when its parent separator grows: %v", p)
		}
	}()
	if !deleteRecursiveForTest(c, "e") {
		t.Fatal("deleting an existing key reported failure")
	}
	delete(want, "e")
	assertTreeModel(t, c, want)
}

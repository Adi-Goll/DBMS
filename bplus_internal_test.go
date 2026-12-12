package dbms

import "testing"

type C struct {
	tree  BTree
	ref   map[string]string
	pages map[uint64]BNode
}

func newC() *C {
	pages := map[uint64]BNode{}
	// Page numbers start at 1 because BTree.root == 0 means the tree is empty.
	var lastPtr uint64
	return &C{
		tree: BTree{
			get: func(ptr uint64) []byte {
				node, ok := pages[ptr]
				assert(ok)
				return node
			},
			new: func(node []byte) uint64 {
				assert(BNode(node).nbytes() <= BTreePageSize)
				// A page is written to storage whole, so every page must be exactly
				// one page long, not a longer scratch buffer holding a smaller node.
				assert(len(node) == BTreePageSize)
				lastPtr++
				pages[lastPtr] = node
				return lastPtr
			},
			del: func(ptr uint64) {
				assert(pages[ptr] != nil)
				delete(pages, ptr)
			},
		},
		ref:   map[string]string{},
		pages: pages,
	}
}

func (c *C) add(t *testing.T, key string, val string) {
	t.Helper()
	if err := c.tree.Insert([]byte(key), []byte(val)); err != nil {
		t.Fatalf("Insert(%q): %v", key, err)
	}
	c.ref[key] = val
}

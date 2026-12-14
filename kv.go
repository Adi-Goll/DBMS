package dbms

import "fmt"

// Sentinel errors returned by Insert, both with code StatusInvalidArgument.
const (
	// ErrKeySize reports a key that is empty or longer than BTreeMaxKeySize.
	ErrKeySize SentinelError = iota + 1
	// ErrValueSize reports a value longer than BTreeMaxValSize.
	ErrValueSize
)

func checklimit(key []byte, val []byte) error {
	if len(key) == 0 || len(key) > BTreeMaxKeySize {
		return fmt.Errorf("%w: key length %d must be between 1 and %d bytes",
			ErrKeySize, len(key), BTreeMaxKeySize)
	}
	if len(val) > BTreeMaxValSize {
		return fmt.Errorf("%w: value length %d must not exceed %d bytes",
			ErrValueSize, len(val), BTreeMaxValSize)
	}
	return nil
}

// Insert adds key with value val, replacing the value if key is already present.
// It returns an error wrapping ErrKeySize if key is empty or longer than
// BTreeMaxKeySize, or wrapping ErrValueSize if val is longer than BTreeMaxValSize;
// both have code StatusInvalidArgument.
func (tree *BTree) Insert(key []byte, val []byte) error {
	const op = "dbms.BTree.Insert"
	if err := checklimit(key, val); err != nil {
		return &Error{Op: op, Err: err}
	}

	if tree.root == 0 {
		root := BNode(make([]byte, BTreePageSize))

		root.setHeader(BNodeLeaf, 2)

		nodeAppendKV(root, 0, 0, nil, nil)
		nodeAppendKV(root, 1, 0, key, val)

		tree.root = tree.new(root)
		return nil
	}

	node := treeInsert(tree, tree.get(tree.root), key, val)

	nsplit, split := nodeSplit3(node)
	tree.del(tree.root)
	if nsplit > 1 {
		root := BNode(make([]byte, BTreePageSize))

		root.setHeader(BNodeNode, nsplit)
		for i, knode := range split[:nsplit] {
			ptr, key := tree.new(knode), knode.getKey(0)
			nodeAppendKV(root, u16(i), ptr, key, nil)
		}

		tree.root = tree.new(root)
	} else {
		tree.root = tree.new(split[0])
	}
	return nil
}

func (tree *BTree) Delete(key []byte) (bool, error) {
	const op = "dbms.BTree.Delete"
	if err := checklimit(key, nil); err != nil {
		return false, &Error{Op: op, Err: err}
	}

	if tree.root == 0 {
		return false, nil
	}

	replacementBytes := treeDelete(tree, tree.get(tree.root), key)
	if len(replacementBytes) == 0 {
		return false, nil
	}

	tree.del(tree.root)

	if replacementBytes.btype() == BNodeNode && replacementBytes.nkeys() == 1 {
		tree.root = replacementBytes.getPtr(0)
	} else {
		tree.root = tree.new(replacementBytes)
	}

	return true, nil
}

func nodeDelete(tree *BTree, node BNode, idx uint16, key []byte) BNode {
	kptr := node.getPtr(idx)
	updated := treeDelete(tree, tree.get(kptr), key)
	if len(updated) == 0 {
		return BNode{}
	}
	tree.del(kptr)

	newNode := BNode(make([]byte, BTreePageSize))
	mergeDir, sibling := shouldMerge(tree, node, idx, updated)
	switch {
	case mergeDir < 0:
		merged := BNode(make([]byte, BTreePageSize))
		nodeMerge(merged, sibling, updated)
		tree.del(node.getPtr(idx - 1))
		nodeReplace2Kid(newNode, node, idx-1, tree.new(merged), merged.getKey(0))
	case mergeDir > 0:
		merged := BNode(make([]byte, BTreePageSize))
		nodeMerge(merged, updated, sibling)
		tree.del(node.getPtr(idx + 1))
		nodeReplace2Kid(newNode, node, idx, tree.new(merged), merged.getKey(0))
	case mergeDir == 0 && updated.nkeys() == 0:
		assert(node.nkeys() == 1 && idx == 0)
		newNode.setHeader(BNodeNode, 0)
	case mergeDir == 0 && updated.nkeys() > 0:
		nodeReplaceKidN(tree, newNode, node, idx, updated)
	}

	return newNode
}

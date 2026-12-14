// Package dbms implements a key-value store on a copy-on-write B+tree whose
// nodes are fixed-size pages.
package dbms

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Node layout and size limits. A node starts with a Header-byte header holding
// its type (BNodeNode or BNodeLeaf) and key count, and never exceeds
// BTreePageSize bytes once written to a page.
const (
	Header          = 4
	BNodeNode       = 1
	BNodeLeaf       = 2
	BTreePageSize   = 4096
	BTreeMaxKeySize = 1000
	BTreeMaxValSize = 3000
)

// node1max is the size of a node holding a single maximum-sized key-value pair.
const node1max = Header + 1*8 + 1*2 + 4 + BTreeMaxKeySize + BTreeMaxValSize

// The conversion overflows, and the package fails to compile, if a node holding one
// maximum-sized key-value pair cannot fit in a page.
const _ = uint(BTreePageSize - node1max)

// BNode is a B+tree node encoded in a page-sized byte slice.
type BNode []byte

// BTree is a B+tree whose pages are read, allocated, and freed through the
// get, new, and del callbacks.
type BTree struct {
	root uint64
	get  func(uint64) []byte
	new  func([]byte) uint64
	del  func(uint64)
}

func assert(ok bool) {
	if !ok {
		panic("assertion failed")
	}
}

// u16 converts n to the 16-bit width used for lengths and offsets in the node
// encoding, panicking instead of silently wrapping if n is out of range.
func u16(n int) uint16 {
	if n < 0 || n > math.MaxUint16 {
		panic("value overflows uint16")
	}
	return uint16(n)
}

func (node BNode) btype() uint16 {
	return binary.LittleEndian.Uint16(node[0:2])
}

func (node BNode) nkeys() uint16 {
	return binary.LittleEndian.Uint16(node[2:4])
}

func (node BNode) setHeader(btype uint16, nkeys uint16) {
	binary.LittleEndian.PutUint16(node[0:2], btype)
	binary.LittleEndian.PutUint16(node[2:4], nkeys)
}

func (node BNode) getPtr(idx uint16) uint64 {
	assert(idx < node.nkeys())
	pos := 4 + 8*idx
	return binary.LittleEndian.Uint64(node[pos:])
}

func (node BNode) setPtr(idx uint16, val uint64) {
	assert(idx < node.nkeys())
	pos := 4 + 8*idx
	binary.LittleEndian.PutUint64(node[pos:], val)
}

func (node BNode) getOffset(idx uint16) uint16 {
	if idx == 0 {
		return 0
	}
	pos := 4 + 8*node.nkeys() + 2*(idx-1)
	return binary.LittleEndian.Uint16(node[pos:])
}

func (node BNode) setOffset(idx uint16, offset uint16) {
	assert(1 <= idx && idx <= node.nkeys())
	pos := 4 + 8*node.nkeys() + 2*(idx-1)
	binary.LittleEndian.PutUint16(node[pos:], offset)
}

func (node BNode) kvPos(idx uint16) uint16 {
	assert(idx <= node.nkeys())
	return 4 + 8*node.nkeys() + 2*node.nkeys() + node.getOffset(idx)
}

func (node BNode) getKey(idx uint16) []byte {
	assert(idx < node.nkeys())
	pos := node.kvPos(idx)
	klen := binary.LittleEndian.Uint16(node[pos:])
	return node[pos+4:][:klen]
}

func (node BNode) getVal(idx uint16) []byte {
	assert(idx < node.nkeys())
	pos := node.kvPos(idx)
	klen := binary.LittleEndian.Uint16(node[pos+0:])
	vlen := binary.LittleEndian.Uint16(node[pos+2:])
	return node[pos+4+klen:][:vlen]
}

func nodeAppendKV(newNode BNode, idx uint16, ptr uint64, key []byte, val []byte) {
	newNode.setPtr(idx, ptr)

	pos := newNode.kvPos(idx)

	binary.LittleEndian.PutUint16(newNode[pos+0:], u16(len(key)))
	binary.LittleEndian.PutUint16(newNode[pos+2:], u16(len(val)))

	copy(newNode[pos+4:], key)
	copy(newNode[pos+4+u16(len(key)):], val)

	newNode.setOffset(idx+1, newNode.getOffset(idx)+4+u16(len(key)+len(val)))
}

func (node BNode) nbytes() uint16 {
	return node.kvPos(node.nkeys())
}

func nodeAppendRange(
	newNode BNode, old BNode, dstNew uint16, srcOld uint16, n uint16,
) {
	for i := uint16(0); i < n; i++ {
		dst, src := dstNew+i, srcOld+i
		nodeAppendKV(newNode, dst,
			old.getPtr(src), old.getKey(src), old.getVal(src))
	}
}

func leafInsert(
	newNode BNode, old BNode, idx uint16, key []byte, val []byte,
) {
	newNode.setHeader(BNodeLeaf, old.nkeys()+1)
	nodeAppendRange(newNode, old, 0, 0, idx)
	nodeAppendKV(newNode, idx, 0, key, val)
	nodeAppendRange(newNode, old, idx+1, idx, old.nkeys()-idx)
}

func leafUpdate(
	newNode BNode, old BNode, idx uint16, key []byte, val []byte,
) {
	newNode.setHeader(BNodeLeaf, old.nkeys())
	nodeAppendRange(newNode, old, 0, 0, idx)
	nodeAppendKV(newNode, idx, 0, key, val)
	nodeAppendRange(newNode, old, idx+1, idx+1, old.nkeys()-(idx+1))
}

func nodeLookupLE(node BNode, key []byte) uint16 {
	nkeys := node.nkeys()
	var i uint16
	for i = 0; i < nkeys; i++ {
		cmp := bytes.Compare(node.getKey(i), key)
		if cmp == 0 {
			return i
		}
		if cmp > 0 {
			return i - 1
		}
	}
	return i - 1
}

func nodeSplit2(left BNode, right BNode, old BNode) {
	assert(old.nkeys() >= 2)

	nleft := old.nkeys() / 2

	leftBytes := func() uint16 {
		return 4 + 8*nleft + 2*nleft + old.getOffset(nleft)
	}

	for leftBytes() > BTreePageSize {
		nleft--
	}
	assert(nleft >= 1)

	rightBytes := func() uint16 {
		return old.nbytes() - leftBytes() + 4
	}
	for rightBytes() > BTreePageSize {
		nleft++
	}
	assert(nleft < old.nkeys())

	nright := old.nkeys() - nleft

	left.setHeader(old.btype(), nleft)
	right.setHeader(old.btype(), nright)
	nodeAppendRange(left, old, 0, 0, nleft)
	nodeAppendRange(right, old, 0, nleft, nright)

	assert(right.nbytes() <= BTreePageSize)
}

func nodeSplit3(old BNode) (uint16, [3]BNode) {
	if old.nbytes() <= BTreePageSize {
		old = old[:BTreePageSize]
		return 1, [3]BNode{old}
	}
	left := BNode(make([]byte, 2*BTreePageSize))
	right := BNode(make([]byte, BTreePageSize))
	nodeSplit2(left, right, old)
	if left.nbytes() <= BTreePageSize {
		left = left[:BTreePageSize]
		return 2, [3]BNode{left, right}
	}
	leftleft := BNode(make([]byte, BTreePageSize))
	middle := BNode(make([]byte, BTreePageSize))
	nodeSplit2(leftleft, middle, left)
	assert(leftleft.nbytes() <= BTreePageSize)
	return 3, [3]BNode{leftleft, middle, right}
}

func nodeReplaceKidN(
	tree *BTree, newNode BNode, old BNode, idx uint16,
	kids ...BNode,
) {
	inc := u16(len(kids))
	newNode.setHeader(BNodeNode, old.nkeys()+inc-1)
	nodeAppendRange(newNode, old, 0, 0, idx)
	for i, node := range kids {
		nodeAppendKV(newNode, idx+u16(i), tree.new(node), node.getKey(0), nil)
	}
	nodeAppendRange(newNode, old, idx+inc, idx+1, old.nkeys()-(idx+1))
}

func treeInsert(tree *BTree, node BNode, key []byte, val []byte) BNode {
	newNode := BNode(make([]byte, 2*BTreePageSize))

	idx := nodeLookupLE(node, key)
	switch node.btype() {
	case BNodeLeaf:
		if bytes.Equal(key, node.getKey(idx)) {
			leafUpdate(newNode, node, idx, key, val)
		} else {
			leafInsert(newNode, node, idx+1, key, val)
		}
	case BNodeNode:
		kptr := node.getPtr(idx)
		knode := treeInsert(tree, tree.get(kptr), key, val)
		nsplit, split := nodeSplit3(knode)
		tree.del(kptr)
		nodeReplaceKidN(tree, newNode, node, idx, split[:nsplit]...)
	}
	return newNode
}

func leafDelete(newNode BNode, old BNode, idx uint16) {
	newNode.setHeader(BNodeLeaf, old.nkeys()-1)
	nodeAppendRange(newNode, old, 0, 0, idx)
	nodeAppendRange(newNode, old, idx, idx+1, old.nkeys()-idx-1)
}

func nodeMerge(newNode BNode, left BNode, right BNode) {
	newNode.setHeader(left.btype(), left.nkeys()+right.nkeys())
	nodeAppendRange(newNode, left, 0, 0, left.nkeys())
	nodeAppendRange(newNode, right, left.nkeys(), 0, right.nkeys())
}

func nodeReplace2Kid(newNode BNode, old BNode, idx uint16, ptr uint64, key []byte) {
	newNode.setHeader(old.btype(), old.nkeys()-1)
	nodeAppendRange(newNode, old, 0, 0, idx)
	nodeAppendKV(newNode, idx, ptr, key, nil)
	nodeAppendRange(newNode, old, idx+1, idx+2, old.nkeys()-idx-2)
}

//nolint:unused // called only by nodeDelete, whose delete path is unfinished
func shouldMerge(
	tree *BTree, node BNode, idx uint16, updated BNode,
) (int, BNode) {
	if updated.nbytes() > BTreePageSize/4 {
		return 0, BNode{}
	}
	if idx > 0 {
		sibling := BNode(tree.get(node.getPtr(idx - 1)))
		merged := sibling.nbytes() + updated.nbytes() - Header
		if merged <= BTreePageSize {
			return -1, sibling
		}
	}
	if idx+1 < node.nkeys() {
		sibling := BNode(tree.get(node.getPtr(idx + 1)))
		merged := sibling.nbytes() + updated.nbytes() - Header
		if merged <= BTreePageSize {
			return +1, sibling
		}
	}
	return 0, BNode{}
}

func treeDelete(tree *BTree, node BNode, key []byte) BNode {
	lookupResult := nodeLookupLE(node, key)
	if node.btype() == BNodeLeaf {
		if bytes.Equal(node.getKey(lookupResult), key) {
			replacementLeaf := BNode(make([]byte, BTreePageSize))
			leafDelete(replacementLeaf, node, lookupResult)
			return replacementLeaf
		} else {
			return BNode{}
		}
	} else {
		return nodeDelete(tree, node, lookupResult, key)
	}
}

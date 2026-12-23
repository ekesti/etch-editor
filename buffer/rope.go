// Package buffer provides a persistent copy-on-write rope text buffer with
// O(1) immutable goroutine-safe Snapshots, O(log N) Byte/Rune/UTF-16/LineCol
// coordinate conversions, line-ending preservation, grouped/named Undo/Redo,
// and incremental edit deltas.
//
// Package buffer has zero UI or external dependencies (stdlib only).
package buffer

import (
	"io"
	"strings"
	"unicode/utf8"
)

const (
	// Rope B-Tree parameters tuned for 1K-10M+ byte documents.
	maxLeafBytes  = 1024
	minLeafBytes  = 256
	maxBranchKids = 12
	minBranchKids = 4
)

// metrics summarizes a rope subtree for O(log N) indexing in any coordinate system.
type metrics struct {
	bytes int
	lines int // count of '\n' bytes
	utf16 int // UTF-16 code units
	runes int // Unicode scalar values
}

func (m metrics) add(o metrics) metrics {
	return metrics{
		bytes: m.bytes + o.bytes,
		lines: m.lines + o.lines,
		utf16: m.utf16 + o.utf16,
		runes: m.runes + o.runes,
	}
}

func measureString(s string) metrics {
	m := metrics{bytes: len(s)}
	i := 0
	for i < len(s) {
		b := s[i]
		if b < utf8.RuneSelf {
			if b == '\n' {
				m.lines++
			}
			m.utf16++
			m.runes++
			i++
			continue
		}
		r, sz := utf8.DecodeRuneInString(s[i:])
		m.runes++
		if r > 0xFFFF {
			m.utf16 += 2
		} else {
			m.utf16++
		}
		i += sz
	}
	return m
}

// ropeNode is an immutable B-Tree node shared structurally across Snapshots.
type ropeNode struct {
	height uint8
	m      metrics
	// Leaf payload (height == 0).
	text string
	// Internal node payload (height > 0).
	kids []*ropeNode
}

// rope is a persistent immutable text value backed by a copy-on-write B-Tree.
type rope struct {
	root *ropeNode
}

func newRope(s string) rope {
	if len(s) == 0 {
		return rope{}
	}
	if len(s) <= maxLeafBytes {
		return rope{root: newLeaf(s)}
	}
	var leaves []*ropeNode
	for len(s) > 0 {
		n := min(len(s), maxLeafBytes)
		if n < len(s) {
			n = snapUTF8BoundaryLeft(s, n)
			if n == 0 {
				_, n = utf8.DecodeRuneInString(s)
			}
		}
		leaves = append(leaves, newLeaf(s[:n]))
		s = s[n:]
	}
	return rope{root: buildFromLevel(leaves)}
}

func newLeaf(s string) *ropeNode {
	return &ropeNode{
		height: 0,
		m:      measureString(s),
		text:   s,
	}
}

func newBranch(kids []*ropeNode) *ropeNode {
	var m metrics
	for _, k := range kids {
		m = m.add(k.m)
	}
	return &ropeNode{
		height: kids[0].height + 1,
		m:      m,
		kids:   kids,
	}
}

func buildFromLevel(nodes []*ropeNode) *ropeNode {
	if len(nodes) == 0 {
		return nil
	}
	for len(nodes) > 1 {
		next := make([]*ropeNode, 0, (len(nodes)+maxBranchKids-1)/maxBranchKids)
		for i := 0; i < len(nodes); {
			rem := len(nodes) - i
			take := maxBranchKids
			if rem < maxBranchKids {
				take = rem
			} else if rem > maxBranchKids && rem < maxBranchKids+minBranchKids {
				take = rem / 2
			}
			kids := make([]*ropeNode, take)
			copy(kids, nodes[i:i+take])
			next = append(next, newBranch(kids))
			i += take
		}
		nodes = next
	}
	return nodes[0]
}

// snapUTF8BoundaryLeft moves idx left to the nearest valid UTF-8 rune start.
func snapUTF8BoundaryLeft(s string, idx int) int {
	if idx <= 0 {
		return 0
	}
	if idx >= len(s) {
		return len(s)
	}
	for idx > 0 && !utf8.RuneStart(s[idx]) {
		idx--
	}
	return idx
}

func (r rope) len() int {
	if r.root == nil {
		return 0
	}
	return r.root.m.bytes
}

func (r rope) runeLen() int {
	if r.root == nil {
		return 0
	}
	return r.root.m.runes
}

func (r rope) utf16Len() int {
	if r.root == nil {
		return 0
	}
	return r.root.m.utf16
}

func (r rope) lineCount() int {
	if r.root == nil {
		return 1
	}
	return r.root.m.lines + 1
}

// replace returns a new rope with bytes [start, end) replaced by insert.
func (r rope) replace(start, end int, insert string) rope {
	total := r.len()
	start = max(0, min(start, total))
	end = max(start, min(end, total))
	if start == end && len(insert) == 0 {
		return r
	}
	left, _ := splitRope(r.root, start)
	_, right := splitRope(r.root, end)
	mid := newRope(insert).root
	return rope{root: concatNodes(concatNodes(left, mid), right)}
}

func splitRope(n *ropeNode, byteOff int) (*ropeNode, *ropeNode) {
	if n == nil || byteOff <= 0 {
		return nil, n
	}
	if byteOff >= n.m.bytes {
		return n, nil
	}
	if n.height == 0 {
		b := snapUTF8BoundaryLeft(n.text, byteOff)
		if b == 0 {
			return nil, n
		}
		if b >= len(n.text) {
			return n, nil
		}
		return newLeaf(n.text[:b]), newLeaf(n.text[b:])
	}
	off := byteOff
	for i, k := range n.kids {
		if off < k.m.bytes {
			lSub, rSub := splitRope(k, off)
			var left *ropeNode
			if i > 0 {
				left = makeSubBranch(n.kids[:i])
			}
			left = concatNodes(left, lSub)

			var right *ropeNode
			if i+1 < len(n.kids) {
				right = makeSubBranch(n.kids[i+1:])
			}
			right = concatNodes(rSub, right)
			return left, right
		}
		off -= k.m.bytes
	}
	return n, nil
}

func makeSubBranch(kids []*ropeNode) *ropeNode {
	if len(kids) == 0 {
		return nil
	}
	if len(kids) == 1 {
		return kids[0]
	}
	cp := make([]*ropeNode, len(kids))
	copy(cp, kids)
	return newBranch(cp)
}

func concatNodes(a, b *ropeNode) *ropeNode {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.height == 0 && b.height == 0 && a.m.bytes+b.m.bytes <= maxLeafBytes {
		return newLeaf(a.text + b.text)
	}
	if a.height == b.height {
		if a.height == 0 {
			return newBranch([]*ropeNode{a, b})
		}
		if len(a.kids)+len(b.kids) <= maxBranchKids {
			kids := make([]*ropeNode, 0, len(a.kids)+len(b.kids))
			kids = append(kids, a.kids...)
			kids = append(kids, b.kids...)
			return newBranch(kids)
		}
		return newBranch([]*ropeNode{a, b})
	}
	if a.height > b.height {
		last := a.kids[len(a.kids)-1]
		merged := concatNodes(last, b)
		return replaceLastChild(a, merged)
	}
	first := b.kids[0]
	merged := concatNodes(a, first)
	return replaceFirstChild(b, merged)
}

func replaceLastChild(parent, child *ropeNode) *ropeNode {
	if child.height == parent.height-1 {
		kids := make([]*ropeNode, len(parent.kids))
		copy(kids, parent.kids)
		kids[len(kids)-1] = child
		return newBranch(kids)
	}
	// child split into same height as parent (height == parent.height).
	total := len(parent.kids) - 1 + len(child.kids)
	kids := make([]*ropeNode, 0, total)
	kids = append(kids, parent.kids[:len(parent.kids)-1]...)
	kids = append(kids, child.kids...)
	return splitBranchIfNeeded(kids)
}

func replaceFirstChild(parent, child *ropeNode) *ropeNode {
	if child.height == parent.height-1 {
		kids := make([]*ropeNode, len(parent.kids))
		copy(kids, parent.kids)
		kids[0] = child
		return newBranch(kids)
	}
	total := len(child.kids) + len(parent.kids) - 1
	kids := make([]*ropeNode, 0, total)
	kids = append(kids, child.kids...)
	kids = append(kids, parent.kids[1:]...)
	return splitBranchIfNeeded(kids)
}

func splitBranchIfNeeded(kids []*ropeNode) *ropeNode {
	if len(kids) <= maxBranchKids {
		return newBranch(kids)
	}
	mid := len(kids) / 2
	left := make([]*ropeNode, mid)
	copy(left, kids[:mid])
	right := make([]*ropeNode, len(kids)-mid)
	copy(right, kids[mid:])
	return newBranch([]*ropeNode{newBranch(left), newBranch(right)})
}

// slice returns the substring for byte range [start, end).
func (r rope) slice(start, end int) string {
	total := r.len()
	start = max(0, min(start, total))
	end = max(start, min(end, total))
	if start >= end || r.root == nil {
		return ""
	}
	// Fast path when range falls inside a single leaf.
	if s, ok := sliceSingleLeaf(r.root, start, end); ok {
		return s
	}
	var sb strings.Builder
	sb.Grow(end - start)
	appendSlice(&sb, r.root, start, end)
	return sb.String()
}

func sliceSingleLeaf(n *ropeNode, start, end int) (string, bool) {
	for n != nil {
		if n.height == 0 {
			return n.text[start:end], true
		}
		moved := false
		for _, k := range n.kids {
			if start < k.m.bytes {
				if end <= k.m.bytes {
					n = k
					moved = true
					break
				}
				return "", false
			}
			start -= k.m.bytes
			end -= k.m.bytes
		}
		if !moved {
			return "", false
		}
	}
	return "", false
}

func appendSlice(sb *strings.Builder, n *ropeNode, start, end int) {
	if n == nil || start >= end || end <= 0 || start >= n.m.bytes {
		return
	}
	if n.height == 0 {
		lo := max(0, start)
		hi := min(len(n.text), end)
		sb.WriteString(n.text[lo:hi])
		return
	}
	off := 0
	for _, k := range n.kids {
		kEnd := off + k.m.bytes
		if kEnd > start && off < end {
			appendSlice(sb, k, start-off, end-off)
		}
		off = kEnd
		if off >= end {
			break
		}
	}
}

func (r rope) writeRawTo(w io.Writer) (int64, error) {
	if r.root == nil {
		return 0, nil
	}
	var written int64
	err := walkLeaves(r.root, func(s string) error {
		n, err := io.WriteString(w, s)
		written += int64(n)
		return err
	})
	return written, err
}

func walkLeaves(n *ropeNode, fn func(string) error) error {
	if n == nil {
		return nil
	}
	if n.height == 0 {
		return fn(n.text)
	}
	for _, k := range n.kids {
		if err := walkLeaves(k, fn); err != nil {
			return err
		}
	}
	return nil
}

// lineStartByte returns the byte offset where 0-based line begins.
func (r rope) lineStartByte(line int) int {
	if line <= 0 || r.root == nil {
		return 0
	}
	if line > r.root.m.lines {
		return r.root.m.bytes
	}
	// Find the byte immediately after the (line-1)-th '\n' (i.e. target newline index = line-1).
	targetNL := line - 1
	n := r.root
	byteOff := 0
	for n.height > 0 {
		for _, k := range n.kids {
			if targetNL < k.m.lines {
				n = k
				break
			}
			targetNL -= k.m.lines
			byteOff += k.m.bytes
		}
	}
	s := n.text
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if targetNL == 0 {
				return byteOff + i + 1
			}
			targetNL--
		}
	}
	return byteOff + len(s)
}

// lineRange returns [start, end) byte offsets of line (excluding trailing '\n').
func (r rope) lineRange(line int) (start, end int) {
	lc := r.lineCount()
	if line < 0 {
		line = 0
	}
	if line >= lc {
		n := r.len()
		return n, n
	}
	start = r.lineStartByte(line)
	if line+1 < lc {
		end = r.lineStartByte(line+1) - 1 // exclude '\n'
	} else {
		end = r.len()
	}
	return start, end
}

// byteToPos converts a byte offset to 0-based (Line, Col) where Col is byte offset within the line.
func (r rope) byteToPos(byteOff int) Pos {
	if r.root == nil || byteOff <= 0 {
		return Pos{}
	}
	if byteOff > r.root.m.bytes {
		byteOff = r.root.m.bytes
	}
	n := r.root
	rem := byteOff
	lines := 0
	for n.height > 0 {
		for i, k := range n.kids {
			if rem < k.m.bytes || i == len(n.kids)-1 {
				n = k
				break
			}
			rem -= k.m.bytes
			lines += k.m.lines
		}
	}
	s := n.text
	if rem > len(s) {
		rem = len(s)
	}
	rem = snapUTF8BoundaryLeft(s, rem)
	for i := 0; i < rem; i++ {
		if s[i] == '\n' {
			lines++
		}
	}
	lineStart := r.lineStartByte(lines)
	return Pos{Line: lines, Col: max(0, byteOff-lineStart)}
}

// posToByte converts 0-based (Line, Col) into a clamped valid UTF-8 byte offset.
func (r rope) posToByte(p Pos) int {
	if p.Line < 0 {
		return 0
	}
	lc := r.lineCount()
	if p.Line >= lc {
		return r.len()
	}
	start, end := r.lineRange(p.Line)
	if p.Col <= 0 {
		return start
	}
	if start+p.Col >= end {
		return end
	}
	return r.clampUTF8(start + p.Col)
}

func (r rope) clampUTF8(byteOff int) int {
	if r.root == nil || byteOff <= 0 {
		return 0
	}
	if byteOff >= r.root.m.bytes {
		return r.root.m.bytes
	}
	n := r.root
	rem := byteOff
	base := 0
	for n.height > 0 {
		for _, k := range n.kids {
			if rem < k.m.bytes {
				n = k
				break
			}
			rem -= k.m.bytes
			base += k.m.bytes
		}
	}
	return base + snapUTF8BoundaryLeft(n.text, rem)
}

// byteToUTF16 converts a UTF-8 byte offset into a UTF-16 code unit offset in O(log N).
func (r rope) byteToUTF16(byteOff int) int {
	if r.root == nil || byteOff <= 0 {
		return 0
	}
	if byteOff >= r.root.m.bytes {
		return r.root.m.utf16
	}
	n := r.root
	rem := byteOff
	u16 := 0
	for n.height > 0 {
		for i, k := range n.kids {
			if rem < k.m.bytes || i == len(n.kids)-1 {
				n = k
				break
			}
			rem -= k.m.bytes
			u16 += k.m.utf16
		}
	}
	s := n.text
	rem = snapUTF8BoundaryLeft(s, min(rem, len(s)))
	for i := 0; i < rem; {
		if s[i] < utf8.RuneSelf {
			u16++
			i++
			continue
		}
		ru, sz := utf8.DecodeRuneInString(s[i:])
		if ru > 0xFFFF {
			u16 += 2
		} else {
			u16++
		}
		i += sz
	}
	return u16
}

// utf16ToByte converts a UTF-16 code unit offset into a valid UTF-8 byte offset in O(log N).
func (r rope) utf16ToByte(u16Off int) int {
	if r.root == nil || u16Off <= 0 {
		return 0
	}
	if u16Off >= r.root.m.utf16 {
		return r.root.m.bytes
	}
	n := r.root
	rem := u16Off
	byteOff := 0
	for n.height > 0 {
		for i, k := range n.kids {
			if rem < k.m.utf16 || i == len(n.kids)-1 {
				n = k
				break
			}
			rem -= k.m.utf16
			byteOff += k.m.bytes
		}
	}
	s := n.text
	i := 0
	for i < len(s) && rem > 0 {
		if s[i] < utf8.RuneSelf {
			rem--
			i++
			continue
		}
		ru, sz := utf8.DecodeRuneInString(s[i:])
		units := 1
		if ru > 0xFFFF {
			units = 2
		}
		if rem < units {
			break
		}
		rem -= units
		i += sz
	}
	return byteOff + i
}

// byteToRune converts a UTF-8 byte offset into a rune offset in O(log N).
func (r rope) byteToRune(byteOff int) int {
	if r.root == nil || byteOff <= 0 {
		return 0
	}
	if byteOff >= r.root.m.bytes {
		return r.root.m.runes
	}
	n := r.root
	rem := byteOff
	runes := 0
	for n.height > 0 {
		for i, k := range n.kids {
			if rem < k.m.bytes || i == len(n.kids)-1 {
				n = k
				break
			}
			rem -= k.m.bytes
			runes += k.m.runes
		}
	}
	s := n.text
	rem = snapUTF8BoundaryLeft(s, min(rem, len(s)))
	return runes + utf8.RuneCountInString(s[:rem])
}

// runeToByte converts a rune offset into a UTF-8 byte offset in O(log N).
func (r rope) runeToByte(runeOff int) int {
	if r.root == nil || runeOff <= 0 {
		return 0
	}
	if runeOff >= r.root.m.runes {
		return r.root.m.bytes
	}
	n := r.root
	rem := runeOff
	byteOff := 0
	for n.height > 0 {
		for i, k := range n.kids {
			if rem < k.m.runes || i == len(n.kids)-1 {
				n = k
				break
			}
			rem -= k.m.runes
			byteOff += k.m.bytes
		}
	}
	s := n.text
	i := 0
	for i < len(s) && rem > 0 {
		if s[i] < utf8.RuneSelf {
			i++
		} else {
			_, sz := utf8.DecodeRuneInString(s[i:])
			i += sz
		}
		rem--
	}
	return byteOff + i
}

// byteAt returns the byte at off (caller ensures 0 <= off < r.len()).
func (r rope) byteAt(off int) byte {
	n := r.root
	for n.height > 0 {
		for _, k := range n.kids {
			if off < k.m.bytes {
				n = k
				break
			}
			off -= k.m.bytes
		}
	}
	return n.text[off]
}

// equal compares two ropes for byte equality with O(1) pointer fast path.
func (r rope) equal(o rope) bool {
	if r.root == o.root {
		return true
	}
	if r.len() != o.len() {
		return false
	}
	if r.len() == 0 {
		return true
	}
	return r.slice(0, r.len()) == o.slice(0, o.len())
}

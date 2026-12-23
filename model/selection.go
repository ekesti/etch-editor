// Package model implements the pure-Go, UI-independent headless code editor
// engine: multi-cursor & selections, commands & keymaps, DisplayMap (folds,
// soft wrap, inlays, inline replacements, inter-line blocks), Find/Replace,
// snippet tabstops, annotations, and headless LSP overlay controllers.
//
// Package model imports only stdlib, buffer, and syntax (zero UI imports).
package model

import (
	"cmp"
	"slices"
	"unicode"
	"unicode/utf8"

	"ekesti.dev/etch-editor/buffer"
)

// Selection is a directed byte selection from Anchor to Head (caret).
// GoalCol preserves the desired horizontal byte/visual column across vertical
// cursor movement (-1 when unset).
type Selection struct {
	Anchor  int
	Head    int
	GoalCol int
}

// Caret returns a zero-width selection at byte offset off.
func Caret(off int) Selection {
	return Selection{Anchor: off, Head: off, GoalCol: -1}
}

// Start returns min(Anchor, Head).
func (s Selection) Start() int { return min(s.Anchor, s.Head) }

// End returns max(Anchor, Head).
func (s Selection) End() int { return max(s.Anchor, s.Head) }

// Empty reports whether Anchor == Head.
func (s Selection) Empty() bool { return s.Anchor == s.Head }

// Range returns the normalized [Start, End) byte range.
func (s Selection) Range() buffer.Range { return buffer.Range{Start: s.Start(), End: s.End()} }

// Reversed reports whether Head precedes Anchor.
func (s Selection) Reversed() bool { return s.Head < s.Anchor }

// normalizeSelections clamps all selections to snap, sorts ascending, and
// merges overlapping or touching (when non-empty) selections while tracking
// which index corresponds to the primary cursor.
func normalizeSelections(snap buffer.Snapshot, sels []Selection, primary int) ([]Selection, int) {
	if len(sels) == 0 {
		return []Selection{Caret(0)}, 0
	}
	if primary < 0 || primary >= len(sels) {
		primary = len(sels) - 1
	}
	type tagged struct {
		sel     Selection
		primary bool
	}
	items := make([]tagged, len(sels))
	for i, s := range sels {
		s.Anchor = snap.ClampUTF8(s.Anchor)
		s.Head = snap.ClampUTF8(s.Head)
		items[i] = tagged{sel: s, primary: i == primary}
	}
	slices.SortStableFunc(items, func(a, b tagged) int {
		if c := cmp.Compare(a.sel.Start(), b.sel.Start()); c != 0 {
			return c
		}
		return cmp.Compare(a.sel.End(), b.sel.End())
	})

	out := make([]Selection, 0, len(items))
	outPrimary := 0
	for _, it := range items {
		if len(out) > 0 {
			prev := &out[len(out)-1]
			overlaps := it.sel.Start() < prev.End() ||
				(it.sel.Start() == prev.End() && (prev.Empty() && it.sel.Empty()))
			if overlaps {
				lo := min(prev.Start(), it.sel.Start())
				hi := max(prev.End(), it.sel.End())
				if it.sel.Reversed() {
					prev.Anchor, prev.Head = hi, lo
				} else {
					prev.Anchor, prev.Head = lo, hi
				}
				prev.GoalCol = -1
				if it.primary {
					outPrimary = len(out) - 1
				}
				continue
			}
		}
		if it.primary {
			outPrimary = len(out)
		}
		out = append(out, it.sel)
	}
	return out, outPrimary
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func wordRangeAt(snap buffer.Snapshot, off int) buffer.Range {
	pos := snap.ByteToPos(off)
	lineStart, _ := snap.LineRange(pos.Line)
	line := snap.Line(pos.Line)
	col := max(0, min(pos.Col, len(line)))
	if len(line) == 0 {
		return buffer.Range{Start: lineStart, End: lineStart}
	}
	// If caret is at end of word or end of line, look left one rune.
	probe := col
	if probe == len(line) {
		_, sz := utf8.DecodeLastRuneInString(line[:probe])
		probe -= sz
	} else {
		r, _ := utf8.DecodeRuneInString(line[probe:])
		if !isWordRune(r) && probe > 0 {
			pr, psz := utf8.DecodeLastRuneInString(line[:probe])
			if isWordRune(pr) {
				probe -= psz
			}
		}
	}
	r, sz := utf8.DecodeRuneInString(line[probe:])
	classify := func(x rune) int {
		switch {
		case isWordRune(x):
			return 1
		case unicode.IsSpace(x):
			return 2
		default:
			return 3
		}
	}
	cls := classify(r)
	lo := probe
	for lo > 0 {
		pr, psz := utf8.DecodeLastRuneInString(line[:lo])
		if classify(pr) != cls {
			break
		}
		lo -= psz
	}
	hi := probe + sz
	for hi < len(line) {
		nr, nsz := utf8.DecodeRuneInString(line[hi:])
		if classify(nr) != cls {
			break
		}
		hi += nsz
	}
	return buffer.Range{Start: lineStart + lo, End: lineStart + hi}
}

func prevRuneOffset(snap buffer.Snapshot, off int) int {
	if off <= 0 {
		return 0
	}
	pos := snap.ByteToPos(off)
	if pos.Col == 0 {
		// Step across '\n' to end of previous line.
		return off - 1
	}
	line := snap.Line(pos.Line)
	_, sz := utf8.DecodeLastRuneInString(line[:pos.Col])
	return off - sz
}

func nextRuneOffset(snap buffer.Snapshot, off int) int {
	if off >= snap.Len() {
		return snap.Len()
	}
	pos := snap.ByteToPos(off)
	line := snap.Line(pos.Line)
	if pos.Col >= len(line) {
		return off + 1
	}
	_, sz := utf8.DecodeRuneInString(line[pos.Col:])
	return off + sz
}

func prevWordOffset(snap buffer.Snapshot, off int) int {
	if off <= 0 {
		return 0
	}
	pos := snap.ByteToPos(off)
	if pos.Col == 0 {
		return off - 1
	}
	lineStart, _ := snap.LineRange(pos.Line)
	line := snap.Line(pos.Line)
	i := pos.Col
	// Skip spaces backward.
	for i > 0 {
		r, sz := utf8.DecodeLastRuneInString(line[:i])
		if !unicode.IsSpace(r) {
			break
		}
		i -= sz
	}
	if i == 0 {
		return lineStart
	}
	r, sz := utf8.DecodeLastRuneInString(line[:i])
	wantWord := isWordRune(r)
	i -= sz
	for i > 0 {
		pr, psz := utf8.DecodeLastRuneInString(line[:i])
		if unicode.IsSpace(pr) || isWordRune(pr) != wantWord {
			break
		}
		i -= psz
	}
	return lineStart + i
}

func nextWordOffset(snap buffer.Snapshot, off int) int {
	if off >= snap.Len() {
		return snap.Len()
	}
	pos := snap.ByteToPos(off)
	lineStart, _ := snap.LineRange(pos.Line)
	line := snap.Line(pos.Line)
	if pos.Col >= len(line) {
		return off + 1
	}
	i := pos.Col
	for i < len(line) {
		r, sz := utf8.DecodeRuneInString(line[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += sz
	}
	if i >= len(line) {
		return lineStart + len(line)
	}
	r, sz := utf8.DecodeRuneInString(line[i:])
	wantWord := isWordRune(r)
	i += sz
	for i < len(line) {
		nr, nsz := utf8.DecodeRuneInString(line[i:])
		if unicode.IsSpace(nr) || isWordRune(nr) != wantWord {
			break
		}
		i += nsz
	}
	return lineStart + i
}

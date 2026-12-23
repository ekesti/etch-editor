// Package diff provides a pure-Go, UI-independent line and word diff engine,
// unified patch parser, git-style gutter diff tracker, and headless DiffState
// for side-by-side and unified diff viewers.
package diff

import (
	"hash/fnv"
	"strings"
	"unicode"
)

// Hunk describes a contiguous range of changed lines between old [OldStart, OldEnd)
// and new [NewStart, NewEnd), using 0-based line indices.
type Hunk struct {
	OldStart int
	OldEnd   int
	NewStart int
	NewEnd   int
	Header   string // optional "@@ ... @@" header when constructed from a unified patch
}

// Kind describes whether a hunk is pure insertion, pure deletion, or modification.
type HunkKind uint8

const (
	HunkModified HunkKind = iota
	HunkAdded
	HunkDeleted
)

// Kind classifies the hunk.
func (h Hunk) Kind() HunkKind {
	switch {
	case h.OldStart == h.OldEnd:
		return HunkAdded
	case h.NewStart == h.NewEnd:
		return HunkDeleted
	default:
		return HunkModified
	}
}

// InlineSpan is a byte range [Start, End) within a single line representing an
// intra-line changed segment.
type InlineSpan struct {
	Start int
	End   int
}

// InlineMode selects how intra-line changes are highlighted on modified pairs.
type InlineMode uint8

const (
	InlineWord InlineMode = iota
	InlineChar
	InlineNone
)

// Options configures line comparison behavior.
type Options struct {
	IgnoreWhitespace bool
}

// DiffLines computes minimal diff hunks transforming oldLines into newLines
// using Myers' O(ND) shortest edit script with common prefix/suffix trimming.
func DiffLines(oldLines, newLines []string, opts Options) []Hunk {
	n := len(oldLines)
	m := len(newLines)

	eq := func(a, b string) bool {
		if opts.IgnoreWhitespace {
			return stripWhitespace(a) == stripWhitespace(b)
		}
		return a == b
	}

	// Trim common prefix.
	prefix := 0
	for prefix < n && prefix < m && eq(oldLines[prefix], newLines[prefix]) {
		prefix++
	}
	// Trim common suffix.
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && eq(oldLines[n-1-suffix], newLines[m-1-suffix]) {
		suffix++
	}

	a := oldLines[prefix : n-suffix]
	b := newLines[prefix : m-suffix]
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(a) == 0 {
		return []Hunk{{OldStart: prefix, OldEnd: prefix, NewStart: prefix, NewEnd: prefix + len(b)}}
	}
	if len(b) == 0 {
		return []Hunk{{OldStart: prefix, OldEnd: prefix + len(a), NewStart: prefix, NewEnd: prefix}}
	}

	// Pre-hash lines for fast equality checks during Myers.
	ah := hashLines(a, opts.IgnoreWhitespace)
	bh := hashLines(b, opts.IgnoreWhitespace)
	eqIdx := func(i, j int) bool {
		if ah[i] != bh[j] {
			return false
		}
		return eq(a[i], b[j])
	}

	// Run Myers with a search budget guard so pathological 100K-line completely
	// rewritten files degrade gracefully instead of allocating gigabytes.
	const maxD = 8192
	hunks := myersDiff(len(a), len(b), maxD, eqIdx)
	if hunks == nil {
		// Budget exceeded: return a single replacement hunk for the middle region.
		return []Hunk{{
			OldStart: prefix,
			OldEnd:   prefix + len(a),
			NewStart: prefix,
			NewEnd:   prefix + len(b),
		}}
	}

	// Shift back by prefix and coalesce adjacent hunks.
	out := make([]Hunk, 0, len(hunks))
	for _, h := range hunks {
		h.OldStart += prefix
		h.OldEnd += prefix
		h.NewStart += prefix
		h.NewEnd += prefix
		if len(out) > 0 {
			last := &out[len(out)-1]
			if last.OldEnd == h.OldStart && last.NewEnd == h.NewStart {
				last.OldEnd = h.OldEnd
				last.NewEnd = h.NewEnd
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

func hashLines(lines []string, ignoreWS bool) []uint64 {
	out := make([]uint64, len(lines))
	h := fnv.New64a()
	for i, s := range lines {
		h.Reset()
		if ignoreWS {
			for j := 0; j < len(s); j++ {
				c := s[j]
				if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
					continue
				}
				_, _ = h.Write([]byte{c})
			}
		} else {
			_, _ = h.Write([]byte(s))
		}
		out[i] = h.Sum64()
	}
	return out
}

func stripWhitespace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// myersDiff runs Myers O(ND) SES returning hunks in [0..n) x [0..m).
// Returns nil if edit distance exceeds maxD.
func myersDiff(n, m, maxD int, eq func(i, j int) bool) []Hunk {
	limit := n + m
	if limit > maxD {
		limit = maxD
	}
	offset := limit
	v := make([]int, 2*limit+1)
	trace := make([][]int, 0, 64)

	foundD := -1
	for d := 0; d <= limit; d++ {
		snap := make([]int, 2*d+1)
		copy(snap, v[offset-d:offset+d+1])
		trace = append(trace, snap)

		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1] // down (insert from b)
			} else {
				x = v[offset+k-1] + 1 // right (delete from a)
			}
			y := x - k
			for x < n && y < m && eq(x, y) {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		return nil
	}

	// Backtrack to collect edit operations as changed (x, y) steps.
	type step struct {
		x0, y0, x1, y1 int
	}
	var edits []step
	x, y := n, m
	for d := foundD; d > 0; d-- {
		snap := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && snap[d+k-1] < snap[d+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := snap[d+prevK]
		prevY := prevX - prevK

		// Diagonal snake from (midX, midY) to (x, y) is unchanged.
		if prevK == k+1 {
			// Insert: (prevX, prevY) -> (prevX, prevY+1)
			edits = append(edits, step{prevX, prevY, prevX, prevY + 1})
		} else {
			// Delete: (prevX, prevY) -> (prevX+1, prevY)
			edits = append(edits, step{prevX, prevY, prevX + 1, prevY})
		}
		x, y = prevX, prevY
	}

	// Reverse edits into forward order and merge contiguous edits into hunks.
	var hunks []Hunk
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		if len(hunks) > 0 {
			last := &hunks[len(hunks)-1]
			if last.OldEnd == e.x0 && last.NewEnd == e.y0 {
				last.OldEnd = e.x1
				last.NewEnd = e.y1
				continue
			}
		}
		hunks = append(hunks, Hunk{
			OldStart: e.x0,
			OldEnd:   e.x1,
			NewStart: e.y0,
			NewEnd:   e.y1,
		})
	}
	return hunks
}

// DiffWords computes word-level inline diff spans between two single lines.
// Returned spans are byte ranges in oldLine and newLine respectively.
func DiffWords(oldLine, newLine string) (oldSpans, newSpans []InlineSpan) {
	if oldLine == newLine {
		return nil, nil
	}
	oldToks := splitWordTokens(oldLine)
	newToks := splitWordTokens(newLine)
	if len(oldToks) == 0 && len(newToks) == 0 {
		return nil, nil
	}

	a := make([]string, len(oldToks))
	for i, t := range oldToks {
		a[i] = oldLine[t.Start:t.End]
	}
	b := make([]string, len(newToks))
	for i, t := range newToks {
		b[i] = newLine[t.Start:t.End]
	}

	hunks := DiffLines(a, b, Options{})
	for _, h := range hunks {
		if h.OldStart < h.OldEnd {
			span := InlineSpan{
				Start: oldToks[h.OldStart].Start,
				End:   oldToks[h.OldEnd-1].End,
			}
			oldSpans = appendMergedSpan(oldSpans, span)
		}
		if h.NewStart < h.NewEnd {
			span := InlineSpan{
				Start: newToks[h.NewStart].Start,
				End:   newToks[h.NewEnd-1].End,
			}
			newSpans = appendMergedSpan(newSpans, span)
		}
	}
	return oldSpans, newSpans
}

func appendMergedSpan(dst []InlineSpan, s InlineSpan) []InlineSpan {
	if s.Start >= s.End {
		return dst
	}
	if len(dst) > 0 && dst[len(dst)-1].End >= s.Start {
		if s.End > dst[len(dst)-1].End {
			dst[len(dst)-1].End = s.End
		}
		return dst
	}
	return append(dst, s)
}

func splitWordTokens(s string) []InlineSpan {
	if s == "" {
		return nil
	}
	var out []InlineSpan
	i := 0
	for i < len(s) {
		start := i
		r := rune(s[i])
		if r < 128 {
			switch {
			case isASCIIWord(s[i]):
				for i < len(s) && s[i] < 128 && isASCIIWord(s[i]) {
					i++
				}
			case s[i] == ' ' || s[i] == '\t':
				for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
					i++
				}
			default:
				i++
			}
		} else {
			// Group consecutive non-ASCII word runes or single punctuation runes.
			var sz int
			for i < len(s) && s[i] >= 128 {
				_, sz = decodeRuneAt(s, i)
				i += sz
				break
			}
		}
		out = append(out, InlineSpan{Start: start, End: i})
	}
	return out
}

func isASCIIWord(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func decodeRuneAt(s string, i int) (rune, int) {
	for _, r := range s[i:] {
		if r == unicode.ReplacementChar {
			return r, 1
		}
		return r, len(string(r))
	}
	return 0, 1
}

// DiffChars computes rune-level inline diff spans between two single lines.
// Returned spans are byte ranges in oldLine and newLine respectively.
func DiffChars(oldLine, newLine string) (oldSpans, newSpans []InlineSpan) {
	if oldLine == newLine {
		return nil, nil
	}
	splitRunes := func(s string) ([]string, []InlineSpan) {
		var strs []string
		var spans []InlineSpan
		for i := 0; i < len(s); {
			_, sz := decodeRuneAt(s, i)
			if sz <= 0 {
				sz = 1
			}
			strs = append(strs, s[i:i+sz])
			spans = append(spans, InlineSpan{Start: i, End: i + sz})
			i += sz
		}
		return strs, spans
	}
	a, oldToks := splitRunes(oldLine)
	b, newToks := splitRunes(newLine)
	hunks := DiffLines(a, b, Options{})
	for _, h := range hunks {
		if h.OldStart < h.OldEnd {
			oldSpans = appendMergedSpan(oldSpans, InlineSpan{
				Start: oldToks[h.OldStart].Start,
				End:   oldToks[h.OldEnd-1].End,
			})
		}
		if h.NewStart < h.NewEnd {
			newSpans = appendMergedSpan(newSpans, InlineSpan{
				Start: newToks[h.NewStart].Start,
				End:   newToks[h.NewEnd-1].End,
			})
		}
	}
	return oldSpans, newSpans
}

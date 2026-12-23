package syntax

import (
	"cmp"
	"slices"
	"unicode"
	"unicode/utf8"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/limn"
)

// SemanticToken is an explicit 0-based line-local byte range [Start, End)
// (e.g., decoded from LSP textDocument/semanticTokens) to overlay atop Limn's
// lexical tokens.
type SemanticToken struct {
	Start int
	End   int
	Kind  TokenKind
}

// MergeTokens overlays semantic tokens onto a Limn base token stream for a line
// of byte length lineLen. Overlay tokens replace base token kinds within their
// [Start, End) spans while preserving base tokens everywhere else, returning a
// canonical sorted non-overlapping []Token slice with line-local offsets.
func MergeTokens(base []Token, overlay []SemanticToken, lineLen int, dst []Token) []Token {
	if lineLen <= 0 {
		return dst[:0]
	}
	if len(overlay) == 0 {
		return append(dst[:0], base...)
	}

	ov := make([]SemanticToken, 0, len(overlay))
	for _, s := range overlay {
		a := max(s.Start, 0)
		b := min(s.End, lineLen)
		if b > a {
			ov = append(ov, SemanticToken{Start: a, End: b, Kind: s.Kind})
		}
	}
	if len(ov) == 0 {
		return append(dst[:0], base...)
	}
	slices.SortFunc(ov, func(a, b SemanticToken) int {
		if a.Start != b.Start {
			return cmp.Compare(a.Start, b.Start)
		}
		return cmp.Compare(a.End, b.End)
	})

	// Normalize base spans covering [0, lineLen).
	baseSpans := make([]Token, 0, len(base)+1)
	cursor := 0
	for _, t := range base {
		s := max(int(t.Start), cursor)
		e := min(int(t.End), lineLen)
		if s > cursor {
			baseSpans = append(baseSpans, Token{Start: uint32(cursor), End: uint32(s), Kind: limn.Plain})
		}
		if e > s {
			baseSpans = append(baseSpans, Token{Start: uint32(s), End: uint32(e), Kind: t.Kind})
			cursor = e
		}
	}
	if cursor < lineLen {
		baseSpans = append(baseSpans, Token{Start: uint32(cursor), End: uint32(lineLen), Kind: limn.Plain})
	}

	out := dst[:0]
	emit := func(start, end int, kind TokenKind) {
		if end <= start {
			return
		}
		if len(out) > 0 && int(out[len(out)-1].End) == start && out[len(out)-1].Kind == kind {
			out[len(out)-1].End = uint32(end)
			return
		}
		out = append(out, Token{Start: uint32(start), End: uint32(end), Kind: kind})
	}

	pos := 0
	bi := 0
	oi := 0
	for pos < lineLen {
		for bi < len(baseSpans) && int(baseSpans[bi].End) <= pos {
			bi++
		}
		for oi < len(ov) && ov[oi].End <= pos {
			oi++
		}
		if oi < len(ov) && ov[oi].Start <= pos {
			nextEnd := ov[oi].End
			emit(pos, nextEnd, ov[oi].Kind)
			pos = nextEnd
			continue
		}
		nextEnd := lineLen
		kind := limn.Plain
		if bi < len(baseSpans) {
			nextEnd = min(nextEnd, int(baseSpans[bi].End))
			kind = baseSpans[bi].Kind
		}
		if oi < len(ov) && ov[oi].Start < nextEnd {
			nextEnd = ov[oi].Start
		}
		if nextEnd <= pos {
			break
		}
		emit(pos, nextEnd, kind)
		pos = nextEnd
	}
	return out
}

// BracketSelector is a default SyntaxSelector that progressively expands a
// selection through word -> quoted string -> enclosing bracket interior ->
// enclosing bracket pair -> full line -> full document.
type BracketSelector struct {
	Pairs []BracketPair
}

// Expand grows sel to the next larger structural range in snap.
func (s BracketSelector) Expand(snap buffer.Snapshot, sel buffer.Range) (buffer.Range, bool) {
	sel = sel.Normalized()
	n := snap.Len()
	if n == 0 {
		return sel, false
	}
	if sel.Start == 0 && sel.End == n {
		return sel, false
	}

	pos := snap.ByteToPos(sel.Start)
	lineStart := snap.LineStart(pos.Line)
	line := snap.Line(pos.Line)
	if sel.End <= lineStart+len(line) {
		ws, we := wordSpanInLine(line, sel.Start-lineStart)
		if ws < we {
			wr := buffer.Range{Start: lineStart + ws, End: lineStart + we}
			if wr.Start <= sel.Start && wr.End >= sel.End && (wr.Start < sel.Start || wr.End > sel.End) {
				return wr, true
			}
		}
		if qs, qe, ok := enclosingQuoteInLine(line, sel.Start-lineStart, sel.End-lineStart); ok {
			inner := buffer.Range{Start: lineStart + qs + 1, End: lineStart + qe}
			outer := buffer.Range{Start: lineStart + qs, End: lineStart + qe + 1}
			if inner.Start < inner.End && inner.Start <= sel.Start && inner.End >= sel.End && (inner.Start < sel.Start || inner.End > sel.End) {
				return inner, true
			}
			if outer.Start <= sel.Start && outer.End >= sel.End && (outer.Start < sel.Start || outer.End > sel.End) {
				return outer, true
			}
		}
	}

	pairs := s.Pairs
	if len(pairs) == 0 {
		pairs = DefaultBrackets()
	}
	if bs, be, ok := enclosingBracketPair(snap, sel, pairs); ok {
		inner := buffer.Range{Start: bs + 1, End: be}
		outer := buffer.Range{Start: bs, End: be + 1}
		if inner.Start < inner.End && inner.Start <= sel.Start && inner.End >= sel.End && (inner.Start < sel.Start || inner.End > sel.End) {
			return inner, true
		}
		if outer.Start <= sel.Start && outer.End >= sel.End && (outer.Start < sel.Start || outer.End > sel.End) {
			return outer, true
		}
	}

	lineEnd := lineStart + len(line)
	if sel.Start >= lineStart && sel.End <= lineEnd && (sel.Start > lineStart || sel.End < lineEnd) {
		return buffer.Range{Start: lineStart, End: lineEnd}, true
	}
	if lineEnd < n && sel.Start == lineStart && sel.End == lineEnd {
		return buffer.Range{Start: lineStart, End: lineEnd + 1}, true
	}

	return buffer.Range{Start: 0, End: n}, true
}

func wordSpanInLine(line string, col int) (int, int) {
	if line == "" {
		return 0, 0
	}
	if col > len(line) {
		col = len(line)
	}
	isWord := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	probe := col
	if probe == len(line) && probe > 0 {
		_, sz := utf8.DecodeLastRuneInString(line)
		probe -= sz
	}
	r, sz := utf8.DecodeRuneInString(line[probe:])
	if !isWord(r) && probe > 0 {
		pr, psz := utf8.DecodeLastRuneInString(line[:probe])
		if isWord(pr) {
			probe -= psz
			r, sz = pr, psz
		}
	}
	if !isWord(r) {
		return col, col
	}
	s := probe
	for s > 0 {
		pr, psz := utf8.DecodeLastRuneInString(line[:s])
		if !isWord(pr) {
			break
		}
		s -= psz
	}
	e := probe + sz
	for e < len(line) {
		nr, nsz := utf8.DecodeRuneInString(line[e:])
		if !isWord(nr) {
			break
		}
		e += nsz
	}
	return s, e
}

func enclosingQuoteInLine(line string, startCol, endCol int) (int, int, bool) {
	for _, q := range []byte{'"', '\'', '`'} {
		inQ := false
		openIdx := -1
		for i := 0; i < len(line); i++ {
			if line[i] == '\\' && inQ && q != '`' {
				i++
				continue
			}
			if line[i] == q {
				if !inQ {
					inQ = true
					openIdx = i
				} else {
					if openIdx <= startCol && endCol <= i+1 {
						return openIdx, i, true
					}
					inQ = false
				}
			}
		}
	}
	return 0, 0, false
}

func enclosingBracketPair(snap buffer.Snapshot, sel buffer.Range, pairs []BracketPair) (int, int, bool) {
	openOf := map[byte]byte{}
	closeOf := map[byte]byte{}
	for _, p := range pairs {
		if len(p.Open) == 1 && len(p.Close) == 1 && p.Open != p.Close {
			openOf[p.Open[0]] = p.Close[0]
			closeOf[p.Close[0]] = p.Open[0]
		}
	}

	const maxScan = 64 * 1024
	lo := max(sel.Start-maxScan, 0)
	hi := min(sel.End+maxScan, snap.Len())
	text := snap.Slice(lo, hi)
	relStart := sel.Start - lo
	relEnd := sel.End - lo

	var stack []byte
	for i := relStart - 1; i >= 0; i-- {
		ch := text[i]
		if opener, isClose := closeOf[ch]; isClose {
			stack = append(stack, opener)
			continue
		}
		if closer, isOpen := openOf[ch]; isOpen {
			if len(stack) > 0 && stack[len(stack)-1] == ch {
				stack = stack[:len(stack)-1]
				continue
			}
			depth := 0
			for j := i + 1; j < len(text); j++ {
				cj := text[j]
				if cj == ch {
					depth++
				} else if cj == closer {
					if depth == 0 {
						if j+1 >= relEnd {
							return lo + i, lo + j, true
						}
						break
					}
					depth--
				}
			}
		}
	}
	return 0, 0, false
}

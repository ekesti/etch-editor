package syntax

import (
	"slices"
	"strings"

	"ekesti.dev/etch-editor/buffer"
)

// DefaultBrackets returns standard code delimiter pairs.
func DefaultBrackets() []BracketPair {
	notStrComment := []TokenKind{TokenString, TokenComment, TokenRegexp}
	return []BracketPair{
		{Open: "(", Close: ")", NotIn: notStrComment},
		{Open: "[", Close: "]", NotIn: notStrComment},
		{Open: "{", Close: "}", NotIn: notStrComment},
		{Open: `"`, Close: `"`, NotIn: []TokenKind{TokenString, TokenComment}},
		{Open: "'", Close: "'", NotIn: []TokenKind{TokenString, TokenComment}},
		{Open: "`", Close: "`", NotIn: []TokenKind{TokenString, TokenComment}},
	}
}

// MatchBracket finds the matching bracket pair for a bracket immediately at or
// before offset. It skips tokens matching BracketPair.NotIn when tokenFn is
// provided, and caps scanning to maxScanLines lines so huge files stay responsive.
func MatchBracket(
	snap buffer.Snapshot,
	offset int,
	pairs []BracketPair,
	tokenFn func(line int) []Token,
	maxScanLines int,
) (openRange, closeRange buffer.Range, ok bool) {
	if snap.Len() == 0 || len(pairs) == 0 {
		return buffer.Range{}, buffer.Range{}, false
	}
	if maxScanLines <= 0 {
		maxScanLines = 4000
	}
	// Check character at offset first, then offset-1 (standard IDE caret behavior).
	for _, cand := range []int{offset, offset - 1} {
		if cand < 0 || cand >= snap.Len() {
			continue
		}
		b := snap.ByteAt(cand)
		for _, p := range pairs {
			if len(p.Open) != 1 || len(p.Close) != 1 || p.Open == p.Close {
				continue
			}
			if b == p.Open[0] {
				if isIgnoredAt(snap, cand, p.NotIn, tokenFn) {
					continue
				}
				if match, found := scanBracketForward(snap, cand, p, tokenFn, maxScanLines); found {
					return buffer.Range{Start: cand, End: cand + 1}, buffer.Range{Start: match, End: match + 1}, true
				}
			} else if b == p.Close[0] {
				if isIgnoredAt(snap, cand, p.NotIn, tokenFn) {
					continue
				}
				if match, found := scanBracketBackward(snap, cand, p, tokenFn, maxScanLines); found {
					return buffer.Range{Start: match, End: match + 1}, buffer.Range{Start: cand, End: cand + 1}, true
				}
			}
		}
	}
	return buffer.Range{}, buffer.Range{}, false
}

func tokenKindAtCol(tokens []Token, col int) TokenKind {
	prev := 0
	for _, tk := range tokens {
		if col >= prev && col < tk.End {
			return tk.Kind
		}
		prev = tk.End
	}
	return TokenText
}

func isIgnoredAt(snap buffer.Snapshot, off int, notIn []TokenKind, tokenFn func(line int) []Token) bool {
	if len(notIn) == 0 || tokenFn == nil {
		return false
	}
	pos := snap.ByteToPos(off)
	kind := tokenKindAtCol(tokenFn(pos.Line), pos.Col)
	return slices.Contains(notIn, kind)
}

func scanBracketForward(snap buffer.Snapshot, startOff int, p BracketPair, tokenFn func(int) []Token, maxLines int) (int, bool) {
	pos := snap.ByteToPos(startOff)
	depth := 1
	endLine := min(snap.LineCount()-1, pos.Line+maxLines)
	openB, closeB := p.Open[0], p.Close[0]
	for ln := pos.Line; ln <= endLine; ln++ {
		lineText := snap.Line(ln)
		lineStart := snap.LineStart(ln)
		var toks []Token
		if tokenFn != nil && len(p.NotIn) > 0 {
			toks = tokenFn(ln)
		}
		c0 := 0
		if ln == pos.Line {
			c0 = pos.Col + 1
		}
		for col := c0; col < len(lineText); col++ {
			ch := lineText[col]
			if ch != openB && ch != closeB {
				continue
			}
			if len(toks) > 0 && slices.Contains(p.NotIn, tokenKindAtCol(toks, col)) {
				continue
			}
			if ch == openB {
				depth++
			} else {
				depth--
				if depth == 0 {
					return lineStart + col, true
				}
			}
		}
	}
	return 0, false
}

func scanBracketBackward(snap buffer.Snapshot, startOff int, p BracketPair, tokenFn func(int) []Token, maxLines int) (int, bool) {
	pos := snap.ByteToPos(startOff)
	depth := 1
	startLine := max(0, pos.Line-maxLines)
	openB, closeB := p.Open[0], p.Close[0]
	for ln := pos.Line; ln >= startLine; ln-- {
		lineText := snap.Line(ln)
		lineStart := snap.LineStart(ln)
		var toks []Token
		if tokenFn != nil && len(p.NotIn) > 0 {
			toks = tokenFn(ln)
		}
		c1 := len(lineText) - 1
		if ln == pos.Line {
			c1 = pos.Col - 1
		}
		for col := c1; col >= 0; col-- {
			ch := lineText[col]
			if ch != openB && ch != closeB {
				continue
			}
			if len(toks) > 0 && slices.Contains(p.NotIn, tokenKindAtCol(toks, col)) {
				continue
			}
			if ch == closeB {
				depth++
			} else {
				depth--
				if depth == 0 {
					return lineStart + col, true
				}
			}
		}
	}
	return 0, false
}

// IndentFolder computes fold ranges from leading indentation (works for Python,
// YAML, Markdown, and any indented language).
type IndentFolder struct {
	TabSize int
}

func (f IndentFolder) FoldRanges(snap buffer.Snapshot) []FoldRange {
	tabSize := f.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	lc := snap.LineCount()
	type entry struct {
		line   int
		indent int
	}
	var stack []entry
	var out []FoldRange
	lastNonBlank := -1

	for ln := 0; ln < lc; ln++ {
		text := snap.Line(ln)
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		ind := visualIndent(text, tabSize)
		for len(stack) > 0 && ind <= stack[len(stack)-1].indent {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if lastNonBlank > top.line {
				out = append(out, FoldRange{StartLine: top.line, EndLine: lastNonBlank, Kind: FoldRegion})
			}
		}
		stack = append(stack, entry{line: ln, indent: ind})
		lastNonBlank = ln
	}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if lastNonBlank > top.line {
			out = append(out, FoldRange{StartLine: top.line, EndLine: lastNonBlank, Kind: FoldRegion})
		}
	}
	slices.SortFunc(out, func(a, b FoldRange) int {
		if a.StartLine != b.StartLine {
			return a.StartLine - b.StartLine
		}
		return b.EndLine - a.EndLine
	})
	return out
}

// BraceFolder computes fold ranges for brace/paren-delimited languages (Go, JS,
// TS, Rust, C, JSON) and classifies import blocks and multi-line comments.
type BraceFolder struct {
	ImportPrefix string // e.g. "import"
}

func (f BraceFolder) FoldRanges(snap buffer.Snapshot) []FoldRange {
	lc := snap.LineCount()
	type openBrace struct {
		line int
		ch   byte
		kind FoldKind
	}
	var stack []openBrace
	var out []FoldRange

	inBlockComment := false
	commentStart := -1
	importRunStart := -1
	importRunEnd := -1

	flushImportRun := func() {
		if importRunStart >= 0 && importRunEnd > importRunStart {
			out = append(out, FoldRange{StartLine: importRunStart, EndLine: importRunEnd, Kind: FoldImports})
		}
		importRunStart, importRunEnd = -1, -1
	}

	for ln := 0; ln < lc; ln++ {
		line := snap.Line(ln)
		trimmed := strings.TrimSpace(line)

		if f.ImportPrefix != "" && !inBlockComment {
			if strings.HasPrefix(trimmed, f.ImportPrefix+" ") || strings.HasPrefix(trimmed, f.ImportPrefix+"\t") {
				if importRunStart < 0 {
					importRunStart = ln
				}
				importRunEnd = ln
			} else if trimmed != "" {
				flushImportRun()
			}
		}

		inStr := byte(0)
		esc := false
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inBlockComment {
				if c == '*' && i+1 < len(line) && line[i+1] == '/' {
					inBlockComment = false
					if commentStart >= 0 && ln > commentStart {
						out = append(out, FoldRange{StartLine: commentStart, EndLine: ln, Kind: FoldComment})
					}
					commentStart = -1
					i++
				}
				continue
			}
			if inStr != 0 {
				if esc {
					esc = false
				} else if c == '\\' && inStr != '`' {
					esc = true
				} else if c == inStr {
					inStr = 0
				}
				continue
			}
			if c == '/' && i+1 < len(line) {
				if line[i+1] == '/' {
					break
				}
				if line[i+1] == '*' {
					inBlockComment = true
					commentStart = ln
					i++
					continue
				}
			}
			if c == '"' || c == '\'' || c == '`' {
				inStr = c
				continue
			}
			if c == '{' || c == '(' || c == '[' {
				kind := FoldRegion
				if c == '(' && f.ImportPrefix != "" && strings.HasPrefix(trimmed, f.ImportPrefix) {
					kind = FoldImports
				}
				stack = append(stack, openBrace{line: ln, ch: c, kind: kind})
			} else if c == '}' || c == ')' || c == ']' {
				want := byte('{')
				if c == ')' {
					want = '('
				} else if c == ']' {
					want = '['
				}
				for j := len(stack) - 1; j >= 0; j-- {
					if stack[j].ch == want {
						op := stack[j]
						stack = stack[:j]
						if ln > op.line {
							out = append(out, FoldRange{StartLine: op.line, EndLine: ln, Kind: op.kind})
						}
						break
					}
				}
			}
		}
	}
	flushImportRun()
	slices.SortFunc(out, func(a, b FoldRange) int {
		if a.StartLine != b.StartLine {
			return a.StartLine - b.StartLine
		}
		return b.EndLine - a.EndLine
	})
	return out
}

// BraceIndenter preserves line indentation and adds one indent level after
// lines ending in '{', '(', '[', or ':'.
type BraceIndenter struct{}

func (BraceIndenter) IndentForNewline(snap buffer.Snapshot, line int, tabSize int, useTabs bool) string {
	if line < 0 || line >= snap.LineCount() {
		return ""
	}
	text := snap.Line(line)
	lead := leadingWhitespace(text)
	trimmed := strings.TrimSpace(text)
	if len(trimmed) > 0 {
		last := trimmed[len(trimmed)-1]
		if last == '{' || last == '(' || last == '[' || last == ':' {
			if useTabs {
				return lead + "\t"
			}
			if tabSize <= 0 {
				tabSize = 4
			}
			return lead + strings.Repeat(" ", tabSize)
		}
	}
	return lead
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func visualIndent(s string, tabSize int) int {
	col := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			col++
		} else if s[i] == '\t' {
			col += tabSize - (col % tabSize)
		} else {
			break
		}
	}
	return col
}

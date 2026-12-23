package syntax

import (
	"slices"
	"strings"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/limn"
)

// DefaultBrackets returns the standard (), [], {}, "", ”, “ delimiter pairs
// skipping string literals, comments, and escapes.
func DefaultBrackets() []BracketPair {
	skip := []TokenKind{limn.String, limn.Comment, limn.Escape}
	return []BracketPair{
		{Open: "(", Close: ")", NotIn: skip},
		{Open: "[", Close: "]", NotIn: skip},
		{Open: "{", Close: "}", NotIn: skip},
		{Open: `"`, Close: `"`, NotIn: skip},
		{Open: "'", Close: "'", NotIn: skip},
		{Open: "`", Close: "`", NotIn: skip},
	}
}

// MatchBracket searches for the matching bracket for the character at or
// immediately preceding offset in snap, skipping brackets inside NotIn tokens.
// maxScanBytes bounds search distance (default 32 KiB if <= 0).
func MatchBracket(
	snap buffer.Snapshot,
	offset int,
	pairs []BracketPair,
	lineTokens func(line int) []Token,
	maxScanBytes int,
) (openRange, closeRange buffer.Range, ok bool) {
	if len(pairs) == 0 || snap.Len() == 0 {
		return buffer.Range{}, buffer.Range{}, false
	}
	if maxScanBytes <= 0 {
		maxScanBytes = 32 * 1024
	}

	tokenCache := map[int][]Token{}
	tokenAt := func(line, col int) TokenKind {
		if lineTokens == nil {
			return limn.Plain
		}
		toks, cached := tokenCache[line]
		if !cached {
			toks = lineTokens(line)
			tokenCache[line] = toks
		}
		for _, t := range toks {
			if col >= int(t.Start) && col < int(t.End) {
				return t.Kind
			}
		}
		return limn.Plain
	}

	matchPairAt := func(posOff int) (BracketPair, bool, bool) {
		if posOff < 0 || posOff >= snap.Len() {
			return BracketPair{}, false, false
		}
		p := snap.ByteToPos(posOff)
		tk := tokenAt(p.Line, p.Col)
		b := snap.ByteAt(posOff)
		for _, pair := range pairs {
			if len(pair.Open) != 1 || len(pair.Close) != 1 || pair.Open == pair.Close {
				continue
			}
			if slices.Contains(pair.NotIn, tk) {
				continue
			}
			if b == pair.Open[0] {
				return pair, true, true
			}
			if b == pair.Close[0] {
				return pair, false, true
			}
		}
		return BracketPair{}, false, false
	}

	probeOff := offset
	pair, isOpen, found := matchPairAt(probeOff)
	if !found && offset > 0 {
		probeOff = offset - 1
		pair, isOpen, found = matchPairAt(probeOff)
	}
	if !found {
		return buffer.Range{}, buffer.Range{}, false
	}

	openByte := pair.Open[0]
	closeByte := pair.Close[0]

	if isOpen {
		depth := 1
		limit := min(snap.Len(), probeOff+maxScanBytes)
		p := snap.ByteToPos(probeOff)
		curLine := p.Line
		lineStart := snap.LineStart(curLine)
		lineText := snap.Line(curLine)
		for off := probeOff + 1; off < limit; off++ {
			col := off - lineStart
			if col > len(lineText) {
				curLine++
				lineStart = snap.LineStart(curLine)
				lineText = snap.Line(curLine)
				col = off - lineStart
			}
			if col == len(lineText) {
				continue // newline byte
			}
			b := lineText[col]
			if b != openByte && b != closeByte {
				continue
			}
			if slices.Contains(pair.NotIn, tokenAt(curLine, col)) {
				continue
			}
			if b == openByte {
				depth++
			} else {
				depth--
				if depth == 0 {
					return buffer.Range{Start: probeOff, End: probeOff + 1},
						buffer.Range{Start: off, End: off + 1}, true
				}
			}
		}
		return buffer.Range{}, buffer.Range{}, false
	}

	// Scan backward for matching opener.
	depth := 1
	limit := max(0, probeOff-maxScanBytes)
	p := snap.ByteToPos(probeOff)
	curLine := p.Line
	lineStart := snap.LineStart(curLine)
	lineText := snap.Line(curLine)
	for off := probeOff - 1; off >= limit; off-- {
		if off < lineStart {
			curLine--
			lineStart = snap.LineStart(curLine)
			lineText = snap.Line(curLine)
		}
		col := off - lineStart
		if col >= len(lineText) {
			continue
		}
		b := lineText[col]
		if b != openByte && b != closeByte {
			continue
		}
		if slices.Contains(pair.NotIn, tokenAt(curLine, col)) {
			continue
		}
		if b == closeByte {
			depth++
		} else {
			depth--
			if depth == 0 {
				return buffer.Range{Start: off, End: off + 1},
					buffer.Range{Start: probeOff, End: probeOff + 1}, true
			}
		}
	}
	return buffer.Range{}, buffer.Range{}, false
}

// IndentFolder computes fold ranges from indentation levels (works for Python,
// YAML, Markdown, and any language without explicit braces).
type IndentFolder struct {
	TabSize int
}

// FoldRanges returns collapsible indentation blocks.
func (f IndentFolder) FoldRanges(snap buffer.Snapshot) []FoldRange {
	tab := f.TabSize
	if tab <= 0 {
		tab = 4
	}
	lc := snap.LineCount()
	if lc < 2 {
		return nil
	}
	indents := make([]int, lc)
	blank := make([]bool, lc)
	for i := 0; i < lc; i++ {
		line := snap.Line(i)
		col := 0
		isBlank := true
		for j := 0; j < len(line); j++ {
			switch line[j] {
			case ' ':
				col++
			case '\t':
				col += tab - (col % tab)
			default:
				isBlank = false
			}
			if !isBlank {
				break
			}
		}
		indents[i] = col
		blank[i] = isBlank
	}

	var out []FoldRange
	for i := 0; i < lc-1; i++ {
		if blank[i] {
			continue
		}
		base := indents[i]
		lastNonBlank := i
		foundDeeper := false
		for j := i + 1; j < lc; j++ {
			if blank[j] {
				continue
			}
			if indents[j] > base {
				foundDeeper = true
				lastNonBlank = j
			} else {
				break
			}
		}
		if foundDeeper && lastNonBlank > i {
			out = append(out, FoldRange{StartLine: i, EndLine: lastNonBlank, Kind: FoldRegion})
		}
	}
	return out
}

// BraceFolder computes fold ranges from `{ ... }` blocks, multi-line `/* ... */`
// comments, and contiguous import blocks (e.g., Go/JS/TS/Rust/C).
type BraceFolder struct {
	ImportPrefix string // e.g., "import" or "use"
}

// FoldRanges returns brace regions, comment blocks, and import groups.
func (f BraceFolder) FoldRanges(snap buffer.Snapshot) []FoldRange {
	lc := snap.LineCount()
	if lc < 2 {
		return nil
	}
	var out []FoldRange
	var braceStack []int
	inBlockComment := false
	commentStart := -1
	importStart := -1
	importEnd := -1
	inParenImport := false

	flushImport := func() {
		if importStart >= 0 && importEnd > importStart {
			out = append(out, FoldRange{StartLine: importStart, EndLine: importEnd, Kind: FoldImports})
		}
		importStart, importEnd = -1, -1
	}

	for ln := 0; ln < lc; ln++ {
		line := snap.Line(ln)
		trimmed := strings.TrimSpace(line)

		if f.ImportPrefix != "" && !inBlockComment {
			if inParenImport {
				importEnd = ln
				if strings.HasPrefix(trimmed, ")") {
					inParenImport = false
					flushImport()
				}
			} else if strings.HasPrefix(trimmed, f.ImportPrefix+" ") || strings.HasPrefix(trimmed, f.ImportPrefix+"(") || trimmed == f.ImportPrefix {
				if importStart < 0 {
					importStart = ln
				}
				importEnd = ln
				if strings.Contains(trimmed, "(") && !strings.Contains(trimmed, ")") {
					inParenImport = true
				}
			} else if trimmed != "" {
				flushImport()
			}
		}

		inStr := byte(0)
		for i := 0; i < len(line); i++ {
			c := line[i]
			if inBlockComment {
				if c == '*' && i+1 < len(line) && line[i+1] == '/' {
					inBlockComment = false
					if ln > commentStart && commentStart >= 0 {
						out = append(out, FoldRange{StartLine: commentStart, EndLine: ln, Kind: FoldComment})
					}
					commentStart = -1
					i++
				}
				continue
			}
			if inStr != 0 {
				if c == '\\' && inStr != '`' {
					i++
					continue
				}
				if c == inStr {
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
			if c == '{' {
				braceStack = append(braceStack, ln)
			} else if c == '}' && len(braceStack) > 0 {
				start := braceStack[len(braceStack)-1]
				braceStack = braceStack[:len(braceStack)-1]
				if ln > start {
					out = append(out, FoldRange{StartLine: start, EndLine: ln, Kind: FoldRegion})
				}
			}
		}
	}
	flushImport()
	slices.SortFunc(out, func(a, b FoldRange) int {
		if a.StartLine != b.StartLine {
			return a.StartLine - b.StartLine
		}
		return a.EndLine - b.EndLine
	})
	return out
}

// BraceIndenter preserves leading indentation and adds one indent level after
// lines ending with '{', '(', '[', or ':'.
type BraceIndenter struct{}

// IndentForNewline returns the indentation string for the line created after line.
func (BraceIndenter) IndentForNewline(snap buffer.Snapshot, line int, tabSize int, useTabs bool) string {
	if line < 0 || line >= snap.LineCount() {
		return ""
	}
	text := snap.Line(line)
	leadEnd := 0
	for leadEnd < len(text) && (text[leadEnd] == ' ' || text[leadEnd] == '\t') {
		leadEnd++
	}
	base := text[:leadEnd]
	trimmed := strings.TrimSpace(text)
	if len(trimmed) == 0 {
		return base
	}
	last := trimmed[len(trimmed)-1]
	if last == '{' || last == '(' || last == '[' || last == ':' {
		if useTabs {
			return base + "\t"
		}
		if tabSize <= 0 {
			tabSize = 4
		}
		return base + strings.Repeat(" ", tabSize)
	}
	return base
}

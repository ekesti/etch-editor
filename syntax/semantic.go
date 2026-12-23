package syntax

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ekesti.dev/etch-editor/buffer"
)

// HighlighterFunc adapts a stateless line-tokenizing function into a Highlighter.
type HighlighterFunc func(snap buffer.Snapshot, line int, dst []Token) []Token

// Sync is a no-op for stateless HighlighterFuncs.
func (f HighlighterFunc) Sync(_ buffer.Snapshot, _ []buffer.Change) {}

// LineTokens delegates directly to f.
func (f HighlighterFunc) LineTokens(snap buffer.Snapshot, line int, dst []Token) []Token {
	if f == nil {
		return dst
	}
	return f(snap, line, dst)
}

// SemanticToken is an explicit byte range [Start, End) on a line (e.g., decoded
// from LSP textDocument/semanticTokens) to overlay atop lexical syntax tokens.
type SemanticToken struct {
	Start int
	End   int
	Kind  TokenKind
}

// MergeTokens overlays semantic tokens onto a contiguous end-offset base token
// stream for a line of byte length lineLen. Overlay tokens replace base token
// kinds within their [Start, End) spans while preserving base tokens everywhere
// else, returning a canonical non-overlapping contiguous Token slice.
func MergeTokens(base []Token, overlay []SemanticToken, lineLen int, dst []Token) []Token {
	if lineLen <= 0 {
		return dst[:0]
	}
	if len(overlay) == 0 {
		return append(dst[:0], base...)
	}

	// Normalize & sort overlay spans without mutating caller slice.
	ov := make([]SemanticToken, 0, len(overlay))
	for _, s := range overlay {
		if s.Kind == TokenInvalid {
			continue
		}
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

	// Build normalized base spans [start, end) covering [0, lineLen).
	type span struct {
		start int
		end   int
		kind  TokenKind
	}
	baseSpans := make([]span, 0, len(base)+1)
	prev := 0
	for _, t := range base {
		end := min(t.End, lineLen)
		if end > prev {
			baseSpans = append(baseSpans, span{start: prev, end: end, kind: t.Kind})
			prev = end
		}
	}
	if prev < lineLen {
		baseSpans = append(baseSpans, span{start: prev, end: lineLen, kind: TokenText})
	}

	out := dst[:0]
	emit := func(end int, kind TokenKind) {
		if end <= 0 {
			return
		}
		if len(out) > 0 && out[len(out)-1].End == end {
			return
		}
		if len(out) > 0 && out[len(out)-1].Kind == kind {
			out[len(out)-1].End = end
			return
		}
		out = append(out, Token{End: end, Kind: kind})
	}

	// Sweep line [0, lineLen) choosing overlay when active, otherwise base.
	pos := 0
	bi := 0
	oi := 0
	for pos < lineLen {
		for bi < len(baseSpans) && baseSpans[bi].end <= pos {
			bi++
		}
		for oi < len(ov) && ov[oi].End <= pos {
			oi++
		}
		if oi < len(ov) && ov[oi].Start <= pos {
			nextEnd := ov[oi].End
			emit(nextEnd, ov[oi].Kind)
			pos = nextEnd
			continue
		}
		nextEnd := lineLen
		kind := TokenText
		if bi < len(baseSpans) {
			nextEnd = min(nextEnd, baseSpans[bi].end)
			kind = baseSpans[bi].kind
		}
		if oi < len(ov) && ov[oi].Start < nextEnd {
			nextEnd = ov[oi].Start
		}
		if nextEnd <= pos {
			break
		}
		emit(nextEnd, kind)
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

	// 1. Word expansion when caret or strict sub-word.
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
		// 2. Quoted string literal on same line (interior, then inclusive).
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

	// 3. Enclosing bracket pair across document (interior, then inclusive).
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

	// 4. Full line (without newline, then with newline).
	lineEnd := lineStart + len(line)
	if sel.Start >= lineStart && sel.End <= lineEnd && (sel.Start > lineStart || sel.End < lineEnd) {
		return buffer.Range{Start: lineStart, End: lineEnd}, true
	}
	if lineEnd < n && sel.Start == lineStart && sel.End == lineEnd {
		return buffer.Range{Start: lineStart, End: lineEnd + 1}, true
	}

	// 5. Whole document.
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
	// Scan backward from sel.Start for the innermost unmatched opener whose
	// matching closer lies at or after sel.End.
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
			// Found unmatched opener at i; scan forward from i+1 for its closer.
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

// ForText infers a registered Language from document content (shebang lines,
// XML/HTML doctypes, JSON braces), falling back to PlainLanguage.
func ForText(text string) *Language {
	firstLine := text
	if idx := strings.IndexByte(text, '\n'); idx >= 0 {
		firstLine = text[:idx]
	}
	firstLine = strings.TrimSpace(strings.TrimSuffix(firstLine, "\r"))

	if strings.HasPrefix(firstLine, "#!") {
		lower := strings.ToLower(firstLine)
		switch {
		case strings.Contains(lower, "python"):
			if l := Named("python"); l != nil {
				return l
			}
		case strings.Contains(lower, "node"), strings.Contains(lower, "deno"), strings.Contains(lower, "bun"):
			if l := Named("javascript"); l != nil {
				return l
			}
		case strings.Contains(lower, "bash"), strings.Contains(lower, "zsh"), strings.Contains(lower, "/sh"), strings.HasSuffix(lower, " sh"):
			if l := Named("shell"); l != nil {
				return l
			}
		}
	}
	if strings.HasPrefix(strings.ToLower(firstLine), "<!doctype html") || strings.HasPrefix(strings.ToLower(firstLine), "<html") {
		if l := Named("html"); l != nil {
			return l
		}
	}
	return PlainLanguage()
}

// RustLanguage returns a built-in Rust language definition.
func RustLanguage() *Language {
	return &Language{
		Name:         "rust",
		Extensions:   []string{".rs"},
		LineComment:  "//",
		BlockComment: [2]string{"/*", "*/"},
		Brackets:     DefaultBrackets(),
		TabSize:      4,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"as", "async", "await", "break", "const", "continue", "crate", "dyn", "else",
				"enum", "extern", "fn", "for", "if", "impl", "in", "let", "loop", "match", "mod",
				"move", "mut", "pub", "ref", "return", "self", "Self", "static", "struct",
				"super", "trait", "type", "unsafe", "use", "where", "while",
			),
			types: wordSet(
				"bool", "char", "f32", "f64", "i8", "i16", "i32", "i64", "i128", "isize",
				"str", "u8", "u16", "u32", "u64", "u128", "usize", "Option", "Result", "String", "Vec",
			),
			constants:    wordSet("true", "false", "Some", "None", "Ok", "Err"),
			lineComment:  "//",
			blockComment: true,
		},
		Folder:   BraceFolder{ImportPrefix: "use"},
		Indenter: BraceIndenter{},
		Selector: BracketSelector{},
	}
}

// CSSLanguage returns a built-in CSS/SCSS language definition.
func CSSLanguage() *Language {
	return &Language{
		Name:         "css",
		Extensions:   []string{".css", ".scss"},
		LineComment:  "//",
		BlockComment: [2]string{"/*", "*/"},
		Brackets:     DefaultBrackets(),
		TabSize:      2,
		Tokenizer: &cLikeTokenizer{
			keywords:     wordSet("import", "media", "keyframes", "supports", "layer", "from", "to", "important"),
			constants:    wordSet("none", "auto", "inherit", "initial", "unset", "block", "flex", "grid", "inline"),
			lineComment:  "//",
			blockComment: true,
		},
		Folder:   BraceFolder{},
		Indenter: BraceIndenter{},
		Selector: BracketSelector{},
	}
}

// ShellLanguage returns a built-in POSIX/Bash/Zsh shell language definition.
func ShellLanguage() *Language {
	return &Language{
		Name:        "shell",
		Extensions:  []string{".sh", ".bash", ".zsh"},
		Filenames:   []string{".bashrc", ".zshrc", ".profile"},
		LineComment: "#",
		Brackets:    DefaultBrackets(),
		TabSize:     2,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"if", "then", "else", "elif", "fi", "for", "in", "do", "done", "while", "until",
				"case", "esac", "function", "return", "local", "export", "readonly", "set", "unset",
			),
			constants:   wordSet("true", "false"),
			lineComment: "#",
		},
		Folder:   IndentFolder{TabSize: 2},
		Indenter: BraceIndenter{},
		Selector: BracketSelector{},
	}
}

// YAMLLanguage returns a built-in YAML language definition.
func YAMLLanguage() *Language {
	return &Language{
		Name:        "yaml",
		Extensions:  []string{".yaml", ".yml"},
		LineComment: "#",
		Brackets:    DefaultBrackets(),
		TabSize:     2,
		Tokenizer: &cLikeTokenizer{
			constants:   wordSet("true", "false", "null", "yes", "no", "on", "off"),
			lineComment: "#",
		},
		Folder:   IndentFolder{TabSize: 2},
		Indenter: BraceIndenter{},
		Selector: BracketSelector{},
	}
}

// CLanguage returns a built-in C/C++ language definition.
func CLanguage() *Language {
	return &Language{
		Name:         "c",
		Extensions:   []string{".c", ".h", ".cc", ".cpp", ".cxx", ".hpp"},
		LineComment:  "//",
		BlockComment: [2]string{"/*", "*/"},
		Brackets:     DefaultBrackets(),
		TabSize:      4,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"auto", "break", "case", "class", "const", "constexpr", "continue", "default",
				"do", "else", "enum", "extern", "for", "goto", "if", "inline", "namespace",
				"private", "protected", "public", "return", "sizeof", "static", "struct",
				"switch", "template", "typedef", "typename", "union", "using", "virtual", "while",
			),
			types: wordSet(
				"bool", "char", "double", "float", "int", "long", "short", "signed",
				"size_t", "uint8_t", "uint16_t", "uint32_t", "uint64_t", "int32_t", "int64_t", "unsigned", "void",
			),
			constants:    wordSet("true", "false", "NULL", "nullptr"),
			lineComment:  "//",
			blockComment: true,
		},
		Folder:   BraceFolder{ImportPrefix: "#include"},
		Indenter: BraceIndenter{},
		Selector: BracketSelector{},
	}
}

package syntax

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func init() {
	Register(PlainLanguage())
	Register(GoLanguage())
	Register(JSONLanguage())
	Register(JSLanguage())
	Register(TSLanguage())
	Register(PythonLanguage())
	Register(MarkdownLanguage())
	Register(RustLanguage())
	Register(CSSLanguage())
	Register(ShellLanguage())
	Register(YAMLLanguage())
	Register(CLanguage())
}

// PlainLanguage is the fallback language with no syntax coloring.
func PlainLanguage() *Language {
	return &Language{
		Name:     "plain",
		Brackets: DefaultBrackets(),
		TabSize:  4,
		Folder:   IndentFolder{TabSize: 4},
		Indenter: BraceIndenter{},
	}
}

// GoLanguage returns the built-in Go language definition.
func GoLanguage() *Language {
	return &Language{
		Name:         "go",
		Extensions:   []string{".go"},
		LineComment:  "//",
		BlockComment: [2]string{"/*", "*/"},
		Brackets:     DefaultBrackets(),
		TabSize:      4,
		UseTabs:      true,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"break", "case", "chan", "const", "continue", "default", "defer", "else",
				"fallthrough", "for", "func", "go", "goto", "if", "import", "interface",
				"map", "package", "range", "return", "select", "struct", "switch", "type", "var",
			),
			types: wordSet(
				"any", "bool", "byte", "comparable", "complex64", "complex128", "error",
				"float32", "float64", "int", "int8", "int16", "int32", "int64", "rune",
				"string", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			),
			constants:    wordSet("true", "false", "iota", "nil"),
			lineComment:  "//",
			blockComment: true,
			rawBacktick:  true,
		},
		Folder:   BraceFolder{ImportPrefix: "import"},
		Indenter: BraceIndenter{},
	}
}

// JSLanguage returns the built-in JavaScript language definition.
func JSLanguage() *Language {
	return &Language{
		Name:         "javascript",
		Extensions:   []string{".js", ".mjs", ".cjs", ".jsx"},
		LineComment:  "//",
		BlockComment: [2]string{"/*", "*/"},
		Brackets:     DefaultBrackets(),
		TabSize:      2,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"async", "await", "break", "case", "catch", "class", "const", "continue",
				"debugger", "default", "delete", "do", "else", "export", "extends", "finally",
				"for", "from", "function", "if", "import", "in", "instanceof", "let", "new",
				"of", "return", "static", "super", "switch", "this", "throw", "try", "typeof",
				"var", "void", "while", "with", "yield",
			),
			constants:    wordSet("true", "false", "null", "undefined", "NaN", "Infinity"),
			lineComment:  "//",
			blockComment: true,
			rawBacktick:  true,
		},
		Folder:   BraceFolder{ImportPrefix: "import"},
		Indenter: BraceIndenter{},
	}
}

// TSLanguage returns the built-in TypeScript language definition.
func TSLanguage() *Language {
	return &Language{
		Name:         "typescript",
		Extensions:   []string{".ts", ".mts", ".cts", ".tsx"},
		LineComment:  "//",
		BlockComment: [2]string{"/*", "*/"},
		Brackets:     DefaultBrackets(),
		TabSize:      2,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"abstract", "as", "async", "await", "break", "case", "catch", "class", "const",
				"continue", "declare", "default", "delete", "do", "else", "enum", "export",
				"extends", "finally", "for", "from", "function", "if", "implements", "import",
				"in", "infer", "instanceof", "interface", "is", "keyof", "let", "namespace",
				"new", "of", "override", "private", "protected", "public", "readonly", "return",
				"satisfies", "static", "super", "switch", "this", "throw", "try", "type",
				"typeof", "var", "void", "while", "yield",
			),
			types:        wordSet("any", "bigint", "boolean", "never", "number", "object", "string", "symbol", "unknown", "void"),
			constants:    wordSet("true", "false", "null", "undefined", "NaN", "Infinity"),
			lineComment:  "//",
			blockComment: true,
			rawBacktick:  true,
		},
		Folder:   BraceFolder{ImportPrefix: "import"},
		Indenter: BraceIndenter{},
	}
}

// PythonLanguage returns the built-in Python language definition.
func PythonLanguage() *Language {
	return &Language{
		Name:        "python",
		Extensions:  []string{".py", ".pyi"},
		LineComment: "#",
		Brackets:    DefaultBrackets(),
		TabSize:     4,
		Tokenizer: &cLikeTokenizer{
			keywords: wordSet(
				"and", "as", "assert", "async", "await", "break", "class", "continue", "def",
				"del", "elif", "else", "except", "finally", "for", "from", "global", "if",
				"import", "in", "is", "lambda", "match", "nonlocal", "not", "or", "pass",
				"raise", "return", "try", "while", "with", "yield",
			),
			types:       wordSet("bool", "bytes", "dict", "float", "int", "list", "object", "set", "str", "tuple"),
			constants:   wordSet("True", "False", "None"),
			lineComment: "#",
		},
		Folder:   IndentFolder{TabSize: 4},
		Indenter: BraceIndenter{},
	}
}

// JSONLanguage returns the built-in JSON language definition.
func JSONLanguage() *Language {
	return &Language{
		Name:       "json",
		Extensions: []string{".json", ".jsonc"},
		Brackets:   DefaultBrackets(),
		TabSize:    2,
		Tokenizer:  TokenizerFunc(tokenizeJSON),
		Folder:     BraceFolder{},
		Indenter:   BraceIndenter{},
	}
}

// MarkdownLanguage returns the built-in Markdown language definition.
func MarkdownLanguage() *Language {
	return &Language{
		Name:       "markdown",
		Extensions: []string{".md", ".markdown", ".mdx"},
		Brackets:   DefaultBrackets(),
		TabSize:    2,
		Tokenizer:  TokenizerFunc(tokenizeMarkdown),
		Folder:     IndentFolder{TabSize: 2},
		Indenter:   BraceIndenter{},
	}
}

func wordSet(words ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(words))
	for _, w := range words {
		m[w] = struct{}{}
	}
	return m
}

const (
	lexStateNormal       uint64 = 0
	lexStateBlockComment uint64 = 1
	lexStateRawString    uint64 = 2
	lexStateCodeFence    uint64 = 3
)

type cLikeTokenizer struct {
	keywords     map[string]struct{}
	types        map[string]struct{}
	constants    map[string]struct{}
	lineComment  string
	blockComment bool
	rawBacktick  bool
}

func emitToken(dst []Token, end int, kind TokenKind) []Token {
	if end <= 0 {
		return dst
	}
	if n := len(dst); n > 0 {
		if dst[n-1].End >= end {
			return dst
		}
		if dst[n-1].Kind == kind {
			dst[n-1].End = end
			return dst
		}
	}
	return append(dst, Token{End: end, Kind: kind})
}

func (t *cLikeTokenizer) Tokenize(line string, state uint64, dst []Token) ([]Token, uint64) {
	i := 0
	n := len(line)
	for i < n {
		switch state {
		case lexStateBlockComment:
			idx := strings.Index(line[i:], "*/")
			if idx < 0 {
				return emitToken(dst, n, TokenComment), lexStateBlockComment
			}
			i += idx + 2
			dst = emitToken(dst, i, TokenComment)
			state = lexStateNormal
			continue
		case lexStateRawString:
			idx := strings.IndexByte(line[i:], '`')
			if idx < 0 {
				return emitToken(dst, n, TokenString), lexStateRawString
			}
			i += idx + 1
			dst = emitToken(dst, i, TokenString)
			state = lexStateNormal
			continue
		}

		c := line[i]
		// Whitespace
		if c == ' ' || c == '\t' {
			i++
			for i < n && (line[i] == ' ' || line[i] == '\t') {
				i++
			}
			dst = emitToken(dst, i, TokenText)
			continue
		}
		// Line comment
		if t.lineComment != "" && strings.HasPrefix(line[i:], t.lineComment) {
			return emitToken(dst, n, TokenComment), lexStateNormal
		}
		// Block comment
		if t.blockComment && c == '/' && i+1 < n && line[i+1] == '*' {
			idx := strings.Index(line[i+2:], "*/")
			if idx < 0 {
				return emitToken(dst, n, TokenComment), lexStateBlockComment
			}
			i += 2 + idx + 2
			dst = emitToken(dst, i, TokenComment)
			continue
		}
		// Raw backtick string
		if t.rawBacktick && c == '`' {
			idx := strings.IndexByte(line[i+1:], '`')
			if idx < 0 {
				return emitToken(dst, n, TokenString), lexStateRawString
			}
			i += 1 + idx + 1
			dst = emitToken(dst, i, TokenString)
			continue
		}
		// Quoted string / rune literal
		if c == '"' || c == '\'' {
			q := c
			i++
			for i < n {
				if line[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == q {
					i++
					break
				}
				i++
			}
			dst = emitToken(dst, i, TokenString)
			continue
		}
		// Number
		if c >= '0' && c <= '9' {
			i++
			for i < n && (isASCIIWord(line[i]) || line[i] == '.') {
				i++
			}
			dst = emitToken(dst, i, TokenNumber)
			continue
		}
		// Identifier / keyword / type / function
		if isIdentStart(line[i:]) {
			start := i
			_, sz := utf8.DecodeRuneInString(line[i:])
			i += sz
			for i < n && isIdentPart(line[i:]) {
				_, rsz := utf8.DecodeRuneInString(line[i:])
				i += rsz
			}
			word := line[start:i]
			kind := TokenVariable
			if _, ok := t.keywords[word]; ok {
				kind = TokenKeyword
			} else if _, ok := t.constants[word]; ok {
				kind = TokenConstant
			} else if _, ok := t.types[word]; ok {
				kind = TokenType
			} else if i < n && line[i] == '(' {
				kind = TokenFunction
			} else if start > 0 && line[start-1] == '.' {
				kind = TokenProperty
			}
			dst = emitToken(dst, i, kind)
			continue
		}
		// Operators & punctuation
		if strings.ContainsRune("+-*/%&|^!<>=~:?@", rune(c)) {
			i++
			dst = emitToken(dst, i, TokenOperator)
			continue
		}
		if strings.ContainsRune("()[]{}.,;", rune(c)) {
			i++
			dst = emitToken(dst, i, TokenPunctuation)
			continue
		}
		_, sz := utf8.DecodeRuneInString(line[i:])
		i += sz
		dst = emitToken(dst, i, TokenText)
	}
	return dst, state
}

func tokenizeJSON(line string, state uint64, dst []Token) ([]Token, uint64) {
	i, n := 0, len(line)
	for i < n {
		c := line[i]
		if c == ' ' || c == '\t' {
			i++
			dst = emitToken(dst, i, TokenText)
			continue
		}
		if c == '/' && i+1 < n && line[i+1] == '/' {
			return emitToken(dst, n, TokenComment), 0
		}
		if c == '"' {
			start := i
			i++
			for i < n {
				if line[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == '"' {
					i++
					break
				}
				i++
			}
			// Peek past spaces for ':' to distinguish object key property vs string value.
			j := i
			for j < n && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			kind := TokenString
			if j < n && line[j] == ':' {
				kind = TokenProperty
			}
			_ = start
			dst = emitToken(dst, i, kind)
			continue
		}
		if (c >= '0' && c <= '9') || (c == '-' && i+1 < n && line[i+1] >= '0' && line[i+1] <= '9') {
			i++
			for i < n && strings.ContainsRune("0123456789.eE+-", rune(line[i])) {
				i++
			}
			dst = emitToken(dst, i, TokenNumber)
			continue
		}
		if strings.HasPrefix(line[i:], "true") {
			i += 4
			dst = emitToken(dst, i, TokenConstant)
			continue
		}
		if strings.HasPrefix(line[i:], "false") {
			i += 5
			dst = emitToken(dst, i, TokenConstant)
			continue
		}
		if strings.HasPrefix(line[i:], "null") {
			i += 4
			dst = emitToken(dst, i, TokenConstant)
			continue
		}
		i++
		dst = emitToken(dst, i, TokenPunctuation)
	}
	return dst, 0
}

func tokenizeMarkdown(line string, state uint64, dst []Token) ([]Token, uint64) {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
		if state == lexStateCodeFence {
			return emitToken(dst, len(line), TokenCode), lexStateNormal
		}
		return emitToken(dst, len(line), TokenCode), lexStateCodeFence
	}
	if state == lexStateCodeFence {
		return emitToken(dst, len(line), TokenCode), lexStateCodeFence
	}
	if strings.HasPrefix(trimmed, "#") {
		return emitToken(dst, len(line), TokenHeading), lexStateNormal
	}
	if strings.HasPrefix(trimmed, ">") {
		return emitToken(dst, len(line), TokenComment), lexStateNormal
	}
	// Inline code spans.
	i, n := 0, len(line)
	for i < n {
		if line[i] == '`' {
			end := strings.IndexByte(line[i+1:], '`')
			if end >= 0 {
				i += end + 2
				dst = emitToken(dst, i, TokenCode)
				continue
			}
		}
		i++
		dst = emitToken(dst, i, TokenText)
	}
	return dst, lexStateNormal
}

func isASCIIWord(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isIdentStart(s string) bool {
	if s[0] < utf8.RuneSelf {
		b := s[0]
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r)
}

func isIdentPart(s string) bool {
	if s[0] < utf8.RuneSelf {
		return isASCIIWord(s[0])
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

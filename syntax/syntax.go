// Package syntax defines pluggable, UI-independent language contracts for
// tokenization, incremental syntax highlighting, bracket matching, folding,
// indentation, and structural selection.
//
// Package syntax imports only stdlib and ekesti.dev/etch-editor/buffer.
package syntax

import (
	"path/filepath"
	"strings"
	"sync"

	"ekesti.dev/etch-editor/buffer"
)

// TokenKind identifies the semantic category of a highlighted span.
// Core syntax produces semantic kinds only; visual colors are mapped by themes in view/.
type TokenKind uint8

const (
	TokenText TokenKind = iota
	TokenKeyword
	TokenType
	TokenFunction
	TokenVariable
	TokenProperty
	TokenConstant
	TokenNumber
	TokenString
	TokenEscape
	TokenRegexp
	TokenComment
	TokenOperator
	TokenPunctuation
	TokenTag
	TokenAttribute
	TokenMeta
	TokenHeading
	TokenEmphasis
	TokenStrong
	TokenLink
	TokenCode
	TokenInserted
	TokenDeleted
	TokenInvalid
	TokenKindCount
)

// Token is a contiguous byte span within a single line ending at End (exclusive),
// starting from the previous Token.End (or 0 for the first token).
type Token struct {
	End  int
	Kind TokenKind
}

// Tokenizer splits a single newline-free line into semantic tokens, carrying an
// opaque uint64 lexer state into the next line (0 at start of document).
type Tokenizer interface {
	Tokenize(line string, state uint64, dst []Token) ([]Token, uint64)
}

// TokenizerFunc adapts a function into a Tokenizer.
type TokenizerFunc func(line string, state uint64, dst []Token) ([]Token, uint64)

func (f TokenizerFunc) Tokenize(line string, state uint64, dst []Token) ([]Token, uint64) {
	return f(line, state, dst)
}

// Highlighter supplies syntax tokens for a whole document and updates
// incrementally across edits (usable by line-state tokenizers, Tree-sitter
// parsers, or LSP semantic token overlays).
type Highlighter interface {
	// Sync updates internal caches to match snap and optional incremental changes.
	Sync(snap buffer.Snapshot, changes []buffer.Change)
	// LineTokens appends tokens for 0-based line into dst and returns the slice.
	LineTokens(snap buffer.Snapshot, line int, dst []Token) []Token
}

// BracketPair defines a matching open/close delimiter pair.
type BracketPair struct {
	Open  string
	Close string
	// NotIn lists TokenKinds in which auto-closing / matching ignores this pair.
	NotIn []TokenKind
}

// FoldKind categorizes a foldable range (used for FoldImports, FoldComments, etc.).
type FoldKind uint8

const (
	FoldRegion FoldKind = iota
	FoldComment
	FoldImports
)

// FoldRange is a collapsible inclusive line range [StartLine, EndLine] where
// StartLine stays visible and lines (StartLine+1)..EndLine collapse.
type FoldRange struct {
	StartLine int
	EndLine   int
	Kind      FoldKind
}

// Folder computes structural fold ranges for a document snapshot.
type Folder interface {
	FoldRanges(snap buffer.Snapshot) []FoldRange
}

// Indenter computes the indentation string to insert after pressing Enter on line.
type Indenter interface {
	IndentForNewline(snap buffer.Snapshot, line int, tabSize int, useTabs bool) string
}

// SyntaxSelector expands or shrinks a selection structurally (AST or brackets).
type SyntaxSelector interface {
	Expand(snap buffer.Snapshot, sel buffer.Range) (buffer.Range, bool)
}

// Language bundles lexical and structural rules for a programming or markup language.
type Language struct {
	Name         string
	Extensions   []string // lowercase with leading dot, e.g. ".go"
	Filenames    []string // exact filenames, e.g. "Dockerfile"
	LineComment  string
	BlockComment [2]string
	Brackets     []BracketPair
	TabSize      int
	UseTabs      bool
	Tokenizer    Tokenizer
	NewHighlight func() Highlighter
	Folder       Folder
	Indenter     Indenter
	Selector     SyntaxSelector
}

// HighlighterInstance creates a fresh per-document Highlighter for l.
func (l *Language) HighlighterInstance() Highlighter {
	if l == nil {
		return nil
	}
	if l.NewHighlight != nil {
		return l.NewHighlight()
	}
	if l.Tokenizer != nil {
		return NewLineHighlighter(l.Tokenizer)
	}
	return nil
}

// LineHighlighter wraps any line-state Tokenizer with an incremental per-line
// state cache. On edits it re-scans only from the earliest changed line until
// end-of-line lexer states converge, and lazily computes states up to requested
// visible lines so opening a 1M-line file is O(visible lines).
type LineHighlighter struct {
	tok         Tokenizer
	version     uint64
	synced      bool
	endStates   []uint64 // endStates[i] = lexer state at end of line i
	validUpTo   int      // number of prefix lines with valid endStates
	restartMask map[int]struct{}
}

// NewLineHighlighter constructs an incremental line-state Highlighter.
func NewLineHighlighter(tok Tokenizer) *LineHighlighter {
	return &LineHighlighter{tok: tok}
}

// SetRestarts marks lines that force lexer state 0 at line start (useful for
// partial diff hunks where preceding lines are absent).
func (h *LineHighlighter) SetRestarts(lines []int) {
	if len(lines) == 0 {
		h.restartMask = nil
		return
	}
	h.restartMask = make(map[int]struct{}, len(lines))
	for _, ln := range lines {
		h.restartMask[ln] = struct{}{}
	}
	h.validUpTo = 0
}

// Sync updates cached line states incrementally from snap and changes.
func (h *LineHighlighter) Sync(snap buffer.Snapshot, changes []buffer.Change) {
	if h == nil || h.tok == nil {
		return
	}
	lc := snap.LineCount()
	if !h.synced || len(changes) == 0 {
		if !h.synced || snap.Version() != h.version {
			h.endStates = h.endStates[:0]
			h.validUpTo = 0
			h.version = snap.Version()
			h.synced = true
		}
		return
	}
	if snap.Version() == h.version {
		return
	}
	earliest := lc
	lineDelta := 0
	for _, ch := range changes {
		if ch.EndingsOnly {
			continue
		}
		if ch.NewLine < earliest {
			earliest = ch.NewLine
		}
		lineDelta += (ch.NewEndLine - ch.NewLine) - (ch.OldEndLine - ch.OldLine)
	}
	if earliest < h.validUpTo {
		// Keep valid prefix strictly before earliest changed line.
		if lineDelta == 0 && earliest < len(h.endStates) {
			// In-place line edit: try early convergence!
			h.validUpTo = earliest
			h.version = snap.Version()
			h.rescanUntilConverged(snap, earliest, min(lc, earliest+64))
			return
		}
		h.validUpTo = earliest
		if len(h.endStates) > earliest {
			h.endStates = h.endStates[:earliest]
		}
	}
	if len(h.endStates) > lc {
		h.endStates = h.endStates[:lc]
		if h.validUpTo > lc {
			h.validUpTo = lc
		}
	}
	h.version = snap.Version()
}

func (h *LineHighlighter) rescanUntilConverged(snap buffer.Snapshot, startLine, maxLine int) {
	var scratch []Token
	for ln := startLine; ln < maxLine && ln < len(h.endStates); ln++ {
		st := h.startState(ln)
		_, next := h.tok.Tokenize(snap.Line(ln), st, scratch[:0])
		if next == h.endStates[ln] && ln > startLine {
			// State converged! All subsequent cached endStates remain valid.
			h.validUpTo = len(h.endStates)
			return
		}
		h.endStates[ln] = next
		h.validUpTo = ln + 1
	}
}

func (h *LineHighlighter) startState(line int) uint64 {
	if line <= 0 {
		return 0
	}
	if h.restartMask != nil {
		if _, ok := h.restartMask[line]; ok {
			return 0
		}
	}
	if line-1 < len(h.endStates) {
		return h.endStates[line-1]
	}
	return 0
}

func (h *LineHighlighter) ensureStateBefore(snap buffer.Snapshot, line int) uint64 {
	if line <= 0 {
		return 0
	}
	if h.restartMask != nil {
		if _, ok := h.restartMask[line]; ok {
			return 0
		}
	}
	if !h.synced || h.version != snap.Version() {
		h.endStates = h.endStates[:0]
		h.validUpTo = 0
		h.version = snap.Version()
		h.synced = true
	}
	if line <= h.validUpTo && line-1 < len(h.endStates) {
		return h.endStates[line-1]
	}
	if cap(h.endStates) < line {
		grown := make([]uint64, len(h.endStates), max(line, cap(h.endStates)*2))
		copy(grown, h.endStates)
		h.endStates = grown
	}
	if len(h.endStates) < line {
		h.endStates = h.endStates[:line]
	}
	var scratch []Token
	for i := h.validUpTo; i < line; i++ {
		st := h.startState(i)
		_, next := h.tok.Tokenize(snap.Line(i), st, scratch[:0])
		h.endStates[i] = next
	}
	h.validUpTo = line
	return h.endStates[line-1]
}

// LineTokens tokenizes 0-based line using the cached start state and appends to dst.
func (h *LineHighlighter) LineTokens(snap buffer.Snapshot, line int, dst []Token) []Token {
	if h == nil || h.tok == nil || line < 0 || line >= snap.LineCount() {
		return dst
	}
	st := h.ensureStateBefore(snap, line)
	toks, next := h.tok.Tokenize(snap.Line(line), st, dst)
	if line == h.validUpTo {
		if line < len(h.endStates) {
			h.endStates[line] = next
		} else {
			h.endStates = append(h.endStates, next)
		}
		h.validUpTo = line + 1
	}
	return toks
}

// Registry stores known languages by name, extension, and filename.
var (
	regMu    sync.RWMutex
	byName   = map[string]*Language{}
	byExt    = map[string]*Language{}
	byFile   = map[string]*Language{}
	allLangs []*Language
)

// Register adds or updates a Language in the global registry.
func Register(l *Language) {
	if l == nil || l.Name == "" {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	key := strings.ToLower(l.Name)
	if _, exists := byName[key]; !exists {
		allLangs = append(allLangs, l)
	}
	byName[key] = l
	for _, ext := range l.Extensions {
		byExt[strings.ToLower(ext)] = l
	}
	for _, fn := range l.Filenames {
		byFile[strings.ToLower(fn)] = l
	}
}

// Named looks up a registered Language by case-insensitive name.
func Named(name string) *Language {
	regMu.RLock()
	defer regMu.RUnlock()
	return byName[strings.ToLower(name)]
}

// ForPath looks up a registered Language by filename or extension.
func ForPath(path string) *Language {
	base := strings.ToLower(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(base))
	regMu.RLock()
	defer regMu.RUnlock()
	if l, ok := byFile[base]; ok {
		return l
	}
	if l, ok := byExt[ext]; ok {
		return l
	}
	return byName["plain"]
}

// Languages returns a copy of all registered languages.
func Languages() []*Language {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]*Language, len(allLangs))
	copy(out, allLangs)
	return out
}

// Package syntax integrates ekesti.dev/limn's 184-language lexical scanner with
// incremental checkpoint caching, dual-budget sliding-window highlighting for
// large files, LSP semantic-token overlay merging, bracket matching, folding,
// indentation, and structural selection.
//
// Package syntax imports only stdlib, ekesti.dev/limn, and ekesti.dev/etch-editor/buffer.
package syntax

import (
	"path/filepath"
	"strings"
	"sync"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/limn"
	"ekesti.dev/limn/lang"
)

// TokenKind is Limn's canonical semantic token classification.
type TokenKind = limn.TokenKind

// Token is Limn's 12-byte pointer-free UTF-8 byte span [Start, End) + Kind.
// When returned from Highlighter.LineTokens, Start and End are 0-based byte
// offsets within that line.
type Token = limn.Token

// Highlighter supplies syntax tokens for a document snapshot and updates
// incrementally across edits. The default implementation is LimnHighlighter,
// and callers may substitute Tree-sitter or custom highlighters via Language.NewHighlight.
type Highlighter interface {
	// Sync updates internal caches to match snap and optional incremental changes.
	Sync(snap buffer.Snapshot, changes []buffer.Change)
	// LineTokens appends 0-based line-local tokens for 0-based line into dst.
	LineTokens(snap buffer.Snapshot, line int, dst []Token) []Token
}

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

// SyntaxSelector expands a selection structurally (AST or brackets).
type SyntaxSelector interface {
	Expand(snap buffer.Snapshot, sel buffer.Range) (buffer.Range, bool)
}

// Language pairs a Limn grammar/registry with editor-level structural rules
// (comments, brackets, folding, indentation, structural selection).
type Language struct {
	Name         string
	Grammar      *limn.Grammar
	Registry     *limn.Registry
	LineComment  string
	BlockComment [2]string
	Brackets     []BracketPair
	TabSize      int
	UseTabs      bool
	Folder       Folder
	Indenter     Indenter
	Selector     SyntaxSelector
	// NewHighlight optionally overrides LimnHighlighter (e.g., for Tree-sitter).
	NewHighlight func() Highlighter
}

// HighlighterInstance creates a fresh per-document Highlighter for l.
func (l *Language) HighlighterInstance() Highlighter {
	if l == nil {
		return nil
	}
	if l.NewHighlight != nil {
		return l.NewHighlight()
	}
	if l.Grammar == nil {
		return nil
	}
	reg := l.Registry
	if reg == nil {
		reg = lang.All()
	}
	return NewLimnHighlighter(l.Grammar, reg)
}

const (
	// DefaultExactLimit bounds full-prefix checkpoint caching before switching to
	// bounded lookback+viewport sliding windows for multi-MB files.
	DefaultExactLimit = 512 << 10
	// DefaultLookbackLines is how many preceding lines a sliding window scans to
	// synchronize lexical state before the requested line on huge files.
	DefaultLookbackLines = 128
	defaultWindowAhead   = 64
	defaultMaxWindows    = 8
)

type tokenWindow struct {
	startLine int
	endLine   int // exclusive
	lines     [][]Token
	tick      uint64
}

// LimnHighlighter wraps a limn.Grammar with dual-budget incremental scanning:
//   - Documents <= ExactLimit use exact per-line limn.Checkpoint caching with
//     lazy prefix advancement and early convergence on edits.
//   - Documents > ExactLimit use bounded O(1) lookback+viewport sliding windows
//     so jumping to line 500,000 in a multi-MB file remains instantaneous.
type LimnHighlighter struct {
	grammar       *limn.Grammar
	reg           *limn.Registry
	ExactLimit    int
	LookbackLines int

	version uint64
	synced  bool

	// Exact-mode per-line checkpoint cache:
	// lineCP[i] is the limn.Checkpoint at the start of line i (valid when lineHasCP[i] is true).
	lineCP      []limn.Checkpoint
	lineHasCP   []bool
	validUpTo   int // all lines in [0, validUpTo) have been scanned at current version
	restartMask map[int]struct{}

	// Sliding-window cache for huge files (> ExactLimit).
	winTick uint64
	windows []tokenWindow
}

// NewLimnHighlighter constructs a dual-budget incremental Highlighter backed by limn.
func NewLimnHighlighter(g *limn.Grammar, reg *limn.Registry) *LimnHighlighter {
	if reg == nil {
		reg = lang.All()
	}
	return &LimnHighlighter{
		grammar:       g,
		reg:           reg,
		ExactLimit:    DefaultExactLimit,
		LookbackLines: DefaultLookbackLines,
	}
}

// SetRestarts marks 0-based line indices that force a fresh initial limn.Checkpoint
// at line start (useful for partial diff hunks where preceding lines are absent).
func (h *LimnHighlighter) SetRestarts(lines []int) {
	if len(lines) == 0 {
		h.restartMask = nil
	} else {
		h.restartMask = make(map[int]struct{}, len(lines))
		for _, ln := range lines {
			h.restartMask[ln] = struct{}{}
		}
	}
	h.validUpTo = 0
	h.windows = h.windows[:0]
}

// Sync updates cached checkpoints incrementally from snap and changes.
func (h *LimnHighlighter) Sync(snap buffer.Snapshot, changes []buffer.Change) {
	if h == nil || h.grammar == nil {
		return
	}
	if h.synced && snap.Version() == h.version {
		return
	}
	h.windows = h.windows[:0]

	if snap.Len() > h.exactLimit() {
		// Huge-file sliding-window mode: drop exact-mode prefix cache.
		h.lineCP = h.lineCP[:0]
		h.lineHasCP = h.lineHasCP[:0]
		h.validUpTo = 0
		h.version = snap.Version()
		h.synced = true
		return
	}

	lc := snap.LineCount()
	if !h.synced || len(changes) == 0 {
		h.resetExact(lc, snap.Version())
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
	if earliest >= lc {
		h.version = snap.Version()
		return
	}

	if earliest < h.validUpTo {
		if lineDelta == 0 && len(h.lineHasCP) >= lc {
			// In-place line edit: try early checkpoint convergence!
			h.version = snap.Version()
			if h.rescanUntilConverged(snap, earliest, min(lc, earliest+64)) {
				return
			}
		}
		// Keep valid prefix strictly up to earliest (inclusive of its start-of-line checkpoint).
		keep := earliest + 1
		if keep > len(h.lineHasCP) {
			keep = len(h.lineHasCP)
		}
		h.validUpTo = min(h.validUpTo, keep)
		for i := keep; i < len(h.lineHasCP); i++ {
			h.lineHasCP[i] = false
		}
	}
	if len(h.lineHasCP) > lc {
		h.lineCP = h.lineCP[:lc]
		h.lineHasCP = h.lineHasCP[:lc]
		h.validUpTo = min(h.validUpTo, lc)
	}
	h.version = snap.Version()
}

func (h *LimnHighlighter) exactLimit() int {
	if h.ExactLimit <= 0 {
		return DefaultExactLimit
	}
	return h.ExactLimit
}

func (h *LimnHighlighter) lookbackLines() int {
	if h.LookbackLines <= 0 {
		return DefaultLookbackLines
	}
	return h.LookbackLines
}

func (h *LimnHighlighter) resetExact(lc int, ver uint64) {
	h.lineCP = h.lineCP[:0]
	h.lineHasCP = h.lineHasCP[:0]
	if lc > 0 {
		h.ensureLineCap(lc)
		h.lineCP[0] = limn.Checkpoint{}
		h.lineHasCP[0] = true
		h.validUpTo = 1
	} else {
		h.validUpTo = 0
	}
	h.version = ver
	h.synced = true
}

func (h *LimnHighlighter) ensureLineCap(n int) {
	if len(h.lineCP) >= n {
		return
	}
	if cap(h.lineCP) < n {
		newCap := max(n, cap(h.lineCP)*2)
		cp := make([]limn.Checkpoint, n, newCap)
		copy(cp, h.lineCP)
		h.lineCP = cp
		has := make([]bool, n, newCap)
		copy(has, h.lineHasCP)
		h.lineHasCP = has
	} else {
		oldLen := len(h.lineCP)
		h.lineCP = h.lineCP[:n]
		h.lineHasCP = h.lineHasCP[:n]
		for i := oldLen; i < n; i++ {
			h.lineCP[i] = limn.Checkpoint{}
			h.lineHasCP[i] = false
		}
	}
}

func (h *LimnHighlighter) nearestCheckpoint(line int) (anchor int, cp limn.Checkpoint) {
	if h.restartMask != nil {
		if _, ok := h.restartMask[line]; ok {
			return line, limn.Checkpoint{}
		}
	}
	for ln := min(line, len(h.lineHasCP)-1); ln >= 0; ln-- {
		if h.restartMask != nil {
			if _, ok := h.restartMask[ln]; ok {
				return ln, limn.Checkpoint{}
			}
		}
		if h.lineHasCP[ln] {
			return ln, h.lineCP[ln]
		}
	}
	return 0, limn.Checkpoint{}
}

func (h *LimnHighlighter) rescanUntilConverged(snap buffer.Snapshot, startLine, maxLine int) bool {
	anchor, cp := h.nearestCheckpoint(startLine)
	baseOff := snap.LineStart(anchor)
	endOff := snap.Len()
	if maxLine < snap.LineCount() {
		endOff = snap.LineStart(maxLine)
	}
	if baseOff >= endOff {
		return false
	}
	chunk := snap.Slice(baseOff, endOff)
	converged := false
	limn.ScanFrom(chunk, baseOff, cp, h.grammar, h.reg, nil, func(off int, nextCP limn.Checkpoint) bool {
		ln := snap.ByteToPos(off).Line
		if ln >= len(h.lineHasCP) {
			return false
		}
		if ln > startLine && h.lineHasCP[ln] && h.lineCP[ln] == nextCP {
			converged = true
			return false
		}
		h.lineCP[ln] = nextCP
		h.lineHasCP[ln] = true
		if ln+1 > h.validUpTo {
			h.validUpTo = ln + 1
		}
		return true
	})
	return converged
}

// LineTokens returns 0-based line-local Limn tokens for 0-based line.
func (h *LimnHighlighter) LineTokens(snap buffer.Snapshot, line int, dst []Token) []Token {
	dst = dst[:0]
	if h == nil || h.grammar == nil || line < 0 || line >= snap.LineCount() {
		return dst
	}
	if !h.synced || snap.Version() != h.version {
		h.Sync(snap, nil)
	}
	if snap.Len() > h.exactLimit() {
		return h.windowLineTokens(snap, line, dst)
	}

	lc := snap.LineCount()
	h.ensureLineCap(lc)
	if !h.lineHasCP[0] {
		h.lineCP[0] = limn.Checkpoint{}
		h.lineHasCP[0] = true
	}

	// Lazily advance prefix checkpoints up to line so sequential lines are O(1).
	if line >= h.validUpTo {
		anchor, cp := h.nearestCheckpoint(max(h.validUpTo-1, 0))
		// Respect any restart boundary between anchor and line.
		if h.restartMask != nil {
			for ln := line; ln > anchor; ln-- {
				if _, ok := h.restartMask[ln]; ok {
					anchor = ln
					cp = limn.Checkpoint{}
					break
				}
			}
		}
		baseOff := snap.LineStart(anchor)
		endOff := snap.LineStart(line)
		if endOff > baseOff {
			chunk := snap.Slice(baseOff, endOff)
			limn.ScanFrom(chunk, baseOff, cp, h.grammar, h.reg, nil, func(off int, nextCP limn.Checkpoint) bool {
				ln := snap.ByteToPos(off).Line
				if ln < lc {
					h.lineCP[ln] = nextCP
					h.lineHasCP[ln] = true
				}
				return true
			})
		}
		h.validUpTo = max(h.validUpTo, line+1)
	}

	lineStart, lineEnd := snap.LineRange(line)
	if lineEnd <= lineStart {
		return dst
	}
	anchor, cp := h.nearestCheckpoint(line)
	baseOff := snap.LineStart(anchor)
	scanEnd := lineEnd
	if scanEnd < snap.Len() {
		scanEnd++ // include trailing '\n' so Limn emits checkpoint for line+1
	}
	chunk := snap.Slice(baseOff, scanEnd)
	limn.ScanFrom(chunk, baseOff, cp, h.grammar, h.reg, func(tok limn.Token) {
		s := max(int(tok.Start), lineStart)
		e := min(int(tok.End), lineEnd)
		if e > s {
			dst = append(dst, Token{
				Start: uint32(s - lineStart),
				End:   uint32(e - lineStart),
				Kind:  tok.Kind,
			})
		}
	}, func(off int, nextCP limn.Checkpoint) bool {
		ln := snap.ByteToPos(off).Line
		if ln < lc {
			h.lineCP[ln] = nextCP
			h.lineHasCP[ln] = true
			if ln+1 > h.validUpTo {
				h.validUpTo = ln + 1
			}
		}
		return off <= lineEnd
	})
	return dst
}

func (h *LimnHighlighter) windowLineTokens(snap buffer.Snapshot, line int, dst []Token) []Token {
	for i := range h.windows {
		w := &h.windows[i]
		if line >= w.startLine && line < w.endLine {
			h.winTick++
			w.tick = h.winTick
			return append(dst[:0], w.lines[line-w.startLine]...)
		}
	}

	lc := snap.LineCount()
	lookback := h.lookbackLines()
	winStart := max(line-lookback, 0)
	winEnd := min(line+defaultWindowAhead, lc)
	baseOff := snap.LineStart(winStart)
	endOff := snap.Len()
	if winEnd < lc {
		endOff = snap.LineStart(winEnd)
	}
	chunk := snap.Slice(baseOff, endOff)
	allToks := limn.Tokenize(chunk, h.grammar, h.reg)
	split := limn.SplitLines(chunk, allToks)

	nLines := winEnd - winStart
	lines := make([][]Token, nLines)
	for i := 0; i < nLines && i < len(split); i++ {
		lineRelStart := snap.LineStart(winStart+i) - baseOff
		src := split[i]
		if len(src) == 0 {
			continue
		}
		out := make([]Token, len(src))
		for j, tk := range src {
			out[j] = Token{
				Start: tk.Start - uint32(lineRelStart),
				End:   tk.End - uint32(lineRelStart),
				Kind:  tk.Kind,
			}
		}
		lines[i] = out
	}

	h.winTick++
	win := tokenWindow{
		startLine: winStart,
		endLine:   winEnd,
		lines:     lines,
		tick:      h.winTick,
	}
	if len(h.windows) < defaultMaxWindows {
		h.windows = append(h.windows, win)
	} else {
		oldest := 0
		for i := 1; i < len(h.windows); i++ {
			if h.windows[i].tick < h.windows[oldest].tick {
				oldest = i
			}
		}
		h.windows[oldest] = win
	}
	return append(dst[:0], lines[line-winStart]...)
}

// LanguageMeta supplies optional editor-only structural rules for a canonical
// Limn grammar name (comments, tab size, indent-vs-brace folding).
type LanguageMeta struct {
	LineComment  string
	BlockComment [2]string
	TabSize      int
	UseTabs      bool
	IndentFold   bool
	ImportPrefix string
}

var (
	metaMu       sync.RWMutex
	langMeta     = defaultLanguageMeta()
	customByName = map[string]*Language{}
)

func defaultLanguageMeta() map[string]LanguageMeta {
	return map[string]LanguageMeta{
		"go":         {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, UseTabs: true, ImportPrefix: "import"},
		"js":         {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2, ImportPrefix: "import"},
		"jsx":        {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2, ImportPrefix: "import"},
		"ts":         {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2, ImportPrefix: "import"},
		"tsx":        {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2, ImportPrefix: "import"},
		"py":         {LineComment: "#", TabSize: 4, IndentFold: true, ImportPrefix: "import"},
		"rs":         {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "use"},
		"c":          {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "#include"},
		"cpp":        {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "#include"},
		"cs":         {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "using"},
		"java":       {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "import"},
		"kt":         {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "import"},
		"swift":      {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4, ImportPrefix: "import"},
		"zig":        {LineComment: "//", TabSize: 4},
		"json":       {TabSize: 2},
		"css":        {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2},
		"scss":       {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2},
		"html":       {BlockComment: [2]string{"<!--", "-->"}, TabSize: 2},
		"xml":        {BlockComment: [2]string{"<!--", "-->"}, TabSize: 2},
		"svelte":     {BlockComment: [2]string{"<!--", "-->"}, TabSize: 2},
		"vue":        {BlockComment: [2]string{"<!--", "-->"}, TabSize: 2},
		"bash":       {LineComment: "#", TabSize: 2, IndentFold: true},
		"fish":       {LineComment: "#", TabSize: 2, IndentFold: true},
		"yaml":       {LineComment: "#", TabSize: 2, IndentFold: true},
		"toml":       {LineComment: "#", TabSize: 2, IndentFold: true},
		"ini":        {LineComment: "#", TabSize: 2, IndentFold: true},
		"sql":        {LineComment: "--", BlockComment: [2]string{"/*", "*/"}, TabSize: 2},
		"rb":         {LineComment: "#", TabSize: 2, IndentFold: true},
		"lua":        {LineComment: "--", BlockComment: [2]string{"--[[", "]]"}, TabSize: 2, IndentFold: true},
		"php":        {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 4},
		"md":         {BlockComment: [2]string{"<!--", "-->"}, TabSize: 2, IndentFold: true},
		"docker":     {LineComment: "#", TabSize: 2, IndentFold: true},
		"make":       {LineComment: "#", TabSize: 4, UseTabs: true, IndentFold: true},
		"nix":        {LineComment: "#", BlockComment: [2]string{"/*", "*/"}, TabSize: 2},
		"hcl":        {LineComment: "#", BlockComment: [2]string{"/*", "*/"}, TabSize: 2},
		"proto":      {LineComment: "//", BlockComment: [2]string{"/*", "*/"}, TabSize: 2},
		"graphql":    {LineComment: "#", TabSize: 2},
		"powershell": {LineComment: "#", TabSize: 4},
	}
}

// Register registers a custom Language override by case-insensitive name.
func Register(l *Language) {
	if l == nil || l.Name == "" {
		return
	}
	metaMu.Lock()
	customByName[strings.ToLower(l.Name)] = l
	metaMu.Unlock()
}

// RegisterMeta registers or overrides editor metadata for a canonical Limn grammar name.
func RegisterMeta(name string, m LanguageMeta) {
	if name == "" {
		return
	}
	metaMu.Lock()
	langMeta[strings.ToLower(name)] = m
	metaMu.Unlock()
}

// PlainLanguage returns the plain-text fallback Language with no highlighting.
func PlainLanguage() *Language {
	return &Language{
		Name:     "plain",
		Brackets: DefaultBrackets(),
		TabSize:  4,
		Folder:   IndentFolder{TabSize: 4},
		Indenter: BraceIndenter{},
		Selector: BracketSelector{},
	}
}

// ForGrammar wraps a Limn Grammar and Registry with editor metadata into a Language.
func ForGrammar(g *limn.Grammar, reg *limn.Registry) *Language {
	if g == nil {
		return PlainLanguage()
	}
	if reg == nil {
		reg = lang.All()
	}
	name := g.Name()
	metaMu.RLock()
	m, ok := langMeta[name]
	metaMu.RUnlock()
	if !ok {
		m = LanguageMeta{TabSize: 4}
	}
	tabSize := m.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	var folder Folder
	if m.IndentFold {
		folder = IndentFolder{TabSize: tabSize}
	} else {
		folder = BraceFolder{ImportPrefix: m.ImportPrefix}
	}
	return &Language{
		Name:         name,
		Grammar:      g,
		Registry:     reg,
		LineComment:  m.LineComment,
		BlockComment: m.BlockComment,
		Brackets:     DefaultBrackets(),
		TabSize:      tabSize,
		UseTabs:      m.UseTabs,
		Folder:       folder,
		Indenter:     BraceIndenter{},
		Selector:     BracketSelector{},
	}
}

// Named looks up a Language by any of Limn's 184 canonical names or aliases
// (e.g., "go", "rust", "ts", "tsx", "python", "svelte", "dockerfile"), or a
// custom language registered via Register.
func Named(name string) *Language {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" || key == "plain" || key == "text" || key == "txt" {
		return PlainLanguage()
	}
	metaMu.RLock()
	custom := customByName[key]
	metaMu.RUnlock()
	if custom != nil {
		return custom
	}
	reg := lang.All()
	if g := reg.Lookup(key); g != nil {
		return ForGrammar(g, reg)
	}
	return PlainLanguage()
}

// ForPath resolves a Language from a filename or extension using Limn's full
// 184-language registry (including filenames like Dockerfile, Makefile, .gitignore).
func ForPath(path string) *Language {
	base := strings.ToLower(filepath.Base(path))
	reg := lang.All()

	// Exact filename lookup (with and without leading dot, e.g. "Dockerfile", ".gitignore").
	if g := reg.Lookup(base); g != nil {
		return ForGrammar(g, reg)
	}
	if trimmed := strings.TrimPrefix(base, "."); trimmed != base {
		if g := reg.Lookup(trimmed); g != nil {
			return ForGrammar(g, reg)
		}
	}
	// Extension lookup (e.g. ".go" -> "go", ".rs" -> "rs", ".tsx" -> "tsx").
	if ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(base)), "."); ext != "" {
		if g := reg.Lookup(ext); g != nil {
			return ForGrammar(g, reg)
		}
	}
	return PlainLanguage()
}

// ForText infers a Language directly from source text using Limn's built-in
// offline language detector (shebangs, syntax fingerprints, 184 languages).
func ForText(src string) *Language {
	reg := lang.All()
	name := limn.DetectIn(src, reg)
	if name == "" {
		return PlainLanguage()
	}
	return Named(name)
}

// Languages returns the sorted list of all canonical language names available
// in Limn's built-in registry.
func Languages() []string {
	return lang.All().Names()
}

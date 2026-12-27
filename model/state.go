package model

import (
	"slices"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
)

// LineNumbersMode controls gutter line number presentation.
type LineNumbersMode uint8

const (
	LineNumbersAbsolute LineNumbersMode = iota
	LineNumbersRelative
	LineNumbersOff
)

// WrapIndentMode controls indentation of continuation rows when SoftWrap is enabled.
type WrapIndentMode uint8

const (
	WrapIndentSame WrapIndentMode = iota
	WrapIndentNone
	WrapIndentDeeper
)

// CursorShape controls the visual shape of carets (e.g., for Vim modal modes).
type CursorShape uint8

const (
	CursorBar CursorShape = iota
	CursorBlock
	CursorUnderline
)

// WhitespaceMode controls invisible space/tab rendering.
type WhitespaceMode uint8

const (
	WhitespaceNone WhitespaceMode = iota
	WhitespaceSelection
	WhitespaceTrailing
	WhitespaceAll
)

// Options configures a headless editor State. Zero values match standard IDE defaults.
type Options struct {
	ReadOnly                    bool
	TabSize                     int
	UseTabs                     bool
	IndentDetect                bool
	SoftWrap                    bool
	WrapColumn                  int
	WrapIndent                  WrapIndentMode
	WrapGuides                  []int
	LineNumbers                 LineNumbersMode
	CursorShape                 CursorShape
	Whitespace                  WhitespaceMode
	NoInputMethod               bool
	ScrollMargin                int
	DisableScrollBeyondLastLine bool
	NoFolding                   bool
	AutoCloseBrackets           bool
	HighlightActiveLine         bool
	Label                       string
}

// State is the complete headless controller for a code editor view.
// Multiple States can share a single *buffer.Buffer (e.g., split panes or diff
// views); each State maintains its own selections, folds, scroll target, and
// overlay controllers while synchronizing incrementally via Buffer.ChangesSince.
type State struct {
	Buffer  *buffer.Buffer
	Options Options

	lang        *syntax.Language
	highlighter syntax.Highlighter

	syncedVer      uint64
	syncedResetCnt uint64
	sels           []Selection
	selStack       []Selection
	primary        int
	rev            uint64

	semanticVer    uint64
	semanticTokens map[int][]syntax.SemanticToken

	// Fold state (sorted, non-overlapping collapsed ranges).
	folds           []syntax.FoldRange
	manualFolds     []syntax.FoldRange
	availFolds      []syntax.FoldRange
	availFoldsVer   uint64
	availFoldsLang  *syntax.Language
	availFoldsTab   int
	availFoldsValid bool
	hiddenRanges    []LineRange // hidden ranges (e.g., collapsed diff context)
	inlays          []Inlay
	replacements    []Replacement
	blocks          []Block
	display         *DisplayMap
	displayDirty    bool

	// Annotations & decorations (semantic, styleless).
	Diagnostics     []Diagnostic
	LineBackgrounds []LineBackground
	TextBackgrounds []TextBackground
	GutterMarks     []GutterMark
	DocumentLinks   []DocumentLink
	TrailingTexts   []TrailingText
	ScrollMarks     []ScrollMark

	// Controllers.
	Find       FindState
	GoToLine   GoToLineState
	Completion CompletionState
	Hover      HoverState
	Snippet    *SnippetSession

	// IME preedit composition state (byte range in buffer when active).
	markedRange buffer.Range
	hasMarked   bool

	// Clipboard & external hooks (headless: supplied by view/host or tests).
	ReadClipboard  func() string
	WriteClipboard func(string)
	OnInput        func(InputEvent) bool
	OnChange       func(uint64)
	OnScrollReveal func(buffer.Pos)
	Keymap         *Keymap
}

// NewState constructs a headless editor State bound to buf (creating an empty
// Buffer when buf == nil) and optional Options.
func NewState(buf *buffer.Buffer, opts ...Options) *State {
	if buf == nil {
		buf = buffer.New("")
	}
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	} else {
		o = Options{
			TabSize:             4,
			IndentDetect:        true,
			ScrollMargin:        3,
			AutoCloseBrackets:   true,
			HighlightActiveLine: true,
		}
	}
	if o.TabSize <= 0 {
		o.TabSize = 4
	}
	if o.ScrollMargin <= 0 {
		o.ScrollMargin = 3
	}
	st := &State{
		Buffer:         buf,
		Options:        o,
		lang:           syntax.PlainLanguage(),
		syncedVer:      buf.Version(),
		syncedResetCnt: buf.ResetCount(),
		sels:           []Selection{Caret(0)},
		displayDirty:   true,
	}
	st.detectIndentIfEnabled(buf.Snapshot())
	return st
}

// Rev returns a monotonic revision counter bumped whenever State changes
// (edits, selections, folds, annotations, overlays) so UI layers know when to
// repaint or rebuild isolated scopes.
func (st *State) Rev() uint64 { return st.rev }

func (st *State) bumpRev() { st.rev++ }

// Language returns the active syntax.Language (never nil).
func (st *State) Language() *syntax.Language {
	if st.lang == nil {
		return syntax.PlainLanguage()
	}
	return st.lang
}

// SetLanguage attaches lang (and instantiates its Highlighter), applying the
// language's default indentation when IndentDetect is off.
func (st *State) SetLanguage(lang *syntax.Language) {
	if lang == nil {
		lang = syntax.PlainLanguage()
	}
	st.lang = lang
	st.highlighter = lang.HighlighterInstance()
	if st.highlighter != nil {
		st.highlighter.Sync(st.Buffer.Snapshot(), nil)
	}
	if !st.Options.IndentDetect {
		if lang.TabSize > 0 {
			st.Options.TabSize = lang.TabSize
		}
		st.Options.UseTabs = lang.UseTabs
	}
	st.bumpRev()
}

// SetHighlighter overrides the active syntax.Highlighter directly (for example,
// with a Tree-sitter or LSP semantic token highlighter).
func (st *State) SetHighlighter(h syntax.Highlighter) {
	st.highlighter = h
	if h != nil {
		h.Sync(st.Buffer.Snapshot(), nil)
	}
	st.bumpRev()
}

// Highlighter returns the active syntax.Highlighter (may be nil for plain text).
func (st *State) Highlighter() syntax.Highlighter { return st.highlighter }

// Snapshot syncs incremental buffer changes into this State and returns the
// latest immutable buffer.Snapshot.
func (st *State) Snapshot() buffer.Snapshot {
	st.Sync()
	return st.Buffer.Snapshot()
}

// Sync catches this State up to any Buffer edits made externally or by another
// editor sharing the same Buffer, shifting selections, folds, snippets, and
// highlighter state incrementally.
func (st *State) Sync() {
	if st.Buffer == nil {
		return
	}
	curVer := st.Buffer.Version()
	curReset := st.Buffer.ResetCount()
	if curVer == st.syncedVer && curReset == st.syncedResetCnt {
		return
	}
	snap := st.Buffer.Snapshot()
	if curReset != st.syncedResetCnt {
		st.syncedResetCnt = curReset
		st.syncedVer = snap.Version()
		st.sels = []Selection{Caret(0)}
		st.primary = 0
		st.folds = nil
		st.Snippet = nil
		st.hasMarked = false
		st.displayDirty = true
		st.detectIndentIfEnabled(snap)
		if st.highlighter != nil {
			st.highlighter.Sync(snap, nil)
		}
		st.bumpRev()
		return
	}
	changes, ok := st.Buffer.ChangesSince(st.syncedVer)
	st.syncedVer = snap.Version()
	if ok && len(changes) > 0 {
		for i := range st.sels {
			st.sels[i].Anchor = buffer.TranslateOffset(st.sels[i].Anchor, changes, true)
			st.sels[i].Head = buffer.TranslateOffset(st.sels[i].Head, changes, true)
			st.sels[i].GoalCol = -1
		}
		st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
		st.shiftFolds(changes)
		if st.Snippet != nil {
			st.Snippet.Translate(changes)
		}
		if st.highlighter != nil {
			st.highlighter.Sync(snap, changes)
		}
	} else if !ok {
		st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
		st.folds = nil
		st.Snippet = nil
		if st.highlighter != nil {
			st.highlighter.Sync(snap, nil)
		}
	}
	st.displayDirty = true
	st.bumpRev()
}

func (st *State) detectIndentIfEnabled(snap buffer.Snapshot) {
	if !st.Options.IndentDetect {
		return
	}
	defTab := st.Options.TabSize
	if st.lang != nil && st.lang.TabSize > 0 {
		defTab = st.lang.TabSize
	}
	useTabs, sz := snap.DetectIndent(defTab)
	if snap.Len() == 0 && st.lang != nil {
		st.Options.UseTabs = st.lang.UseTabs
		if st.lang.TabSize > 0 {
			st.Options.TabSize = st.lang.TabSize
		}
		return
	}
	st.Options.UseTabs = useTabs
	st.Options.TabSize = sz
}

// Selections returns a copy of all active selections (always >= 1).
func (st *State) Selections() []Selection {
	st.Sync()
	return slices.Clone(st.sels)
}

// PrimarySelection returns the primary selection/caret.
func (st *State) PrimarySelection() Selection {
	st.Sync()
	return st.sels[st.primary]
}

// CursorPos returns the 0-based (Line, Col) of the primary caret.
func (st *State) CursorPos() buffer.Pos {
	snap := st.Snapshot()
	return snap.ByteToPos(st.sels[st.primary].Head)
}

// SetSelections replaces all selections with normalized sels (primary defaults to last).
func (st *State) SetSelections(sels ...Selection) {
	snap := st.Snapshot()
	st.sels, st.primary = normalizeSelections(snap, sels, len(sels)-1)
	st.unfoldContainingCarets(snap)
	st.bumpRev()
}

// GoTo moves the single caret to pos, unfolding any collapsed fold covering pos.
func (st *State) GoTo(pos buffer.Pos) {
	snap := st.Snapshot()
	off := snap.PosToByte(pos)
	st.sels = []Selection{Caret(off)}
	st.primary = 0
	st.unfoldContainingCarets(snap)
	st.bumpRev()
	if st.OnScrollReveal != nil {
		st.OnScrollReveal(snap.ByteToPos(off))
	}
}

// SetSemanticTokens installs an LSP semantic token overlay for buffer version
// ver. Tokens are merged atop lexical tokens in LineTokens while snap.Version()
// matches ver; edits automatically fall back cleanly to lexical tokens until
// the next semantic token response arrives.
func (st *State) SetSemanticTokens(ver uint64, byLine map[int][]syntax.SemanticToken) {
	st.semanticVer = ver
	st.semanticTokens = byLine
	st.bumpRev()
}

// ClearSemanticTokens removes any installed LSP semantic token overlay.
func (st *State) ClearSemanticTokens() {
	st.semanticTokens = nil
	st.semanticVer = 0
	st.bumpRev()
}

// LineTokens appends syntax tokens for 0-based buffer line into dst, merging
// any active LSP SemanticTokens for snap.Version().
func (st *State) LineTokens(snap buffer.Snapshot, line int, dst []syntax.Token) []syntax.Token {
	if st.highlighter != nil {
		dst = st.highlighter.LineTokens(snap, line, dst)
	}
	if len(st.semanticTokens) > 0 && st.semanticVer == snap.Version() {
		if ov := st.semanticTokens[line]; len(ov) > 0 {
			lineLen := len(snap.Line(line))
			base := append([]syntax.Token(nil), dst...)
			dst = syntax.MergeTokens(base, ov, lineLen, dst[:0])
		}
	}
	return dst
}

// MatchedBrackets returns the matching bracket pair around the primary caret (if any).
func (st *State) MatchedBrackets(snap buffer.Snapshot) (openRange, closeRange buffer.Range, ok bool) {
	pairs := st.Language().Brackets
	if len(pairs) == 0 {
		pairs = syntax.DefaultBrackets()
	}
	var tokenFn func(int) []syntax.Token
	if st.highlighter != nil {
		tokenFn = func(ln int) []syntax.Token {
			return st.highlighter.LineTokens(snap, ln, nil)
		}
	}
	return syntax.MatchBracket(snap, st.sels[st.primary].Head, pairs, tokenFn, 4000)
}

// MarkedRange returns the active IME preedit composition byte range (if any).
func (st *State) MarkedRange() (buffer.Range, bool) {
	return st.markedRange, st.hasMarked
}

// SetMarkedRange sets or clears the active IME preedit range.
func (st *State) SetMarkedRange(r buffer.Range, active bool) {
	st.markedRange = r
	st.hasMarked = active
	st.bumpRev()
}

func (st *State) shiftFolds(changes []buffer.Change) {
	if len(st.folds) == 0 {
		return
	}
	out := st.folds[:0]
	for _, f := range st.folds {
		valid := true
		for _, ch := range changes {
			if ch.EndingsOnly {
				continue
			}
			delta := (ch.NewEndLine - ch.NewLine) - (ch.OldEndLine - ch.OldLine)
			if ch.OldEndLine < f.StartLine {
				f.StartLine += delta
				f.EndLine += delta
			} else if ch.OldLine > f.EndLine {
				// After fold: untouched.
			} else if ch.OldLine >= f.StartLine && ch.OldEndLine <= f.EndLine {
				f.EndLine += delta
			} else {
				// Edit straddles fold boundary -> unfold cleanly.
				valid = false
				break
			}
		}
		if valid && f.EndLine > f.StartLine {
			out = append(out, f)
		}
	}
	st.folds = out
	st.displayDirty = true
}

func (st *State) unfoldContainingCarets(snap buffer.Snapshot) {
	if len(st.folds) == 0 {
		return
	}
	changed := false
	out := st.folds[:0]
	for _, f := range st.folds {
		hit := false
		for _, s := range st.sels {
			ln := snap.ByteToPos(s.Head).Line
			if ln > f.StartLine && ln <= f.EndLine {
				hit = true
				break
			}
		}
		if hit {
			changed = true
			continue
		}
		out = append(out, f)
	}
	st.folds = out
	if changed {
		st.displayDirty = true
	}
}

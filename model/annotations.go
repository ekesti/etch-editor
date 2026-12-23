package model

import (
	"strconv"
	"strings"

	"ekesti.dev/etch-editor/buffer"
)

// StyleRole names a semantic visual role mapped to concrete colors by view/ themes.
// Keeping model annotations role-driven (with optional 0xRRGGBBAA RGBA override)
// keeps package model 100% styleless and UI-independent.
type StyleRole uint8

const (
	RoleDefault StyleRole = iota
	RoleAccent
	RoleError
	RoleWarning
	RoleInfo
	RoleHint
	RoleAdded
	RoleModified
	RoleDeleted
	RoleMatch
	RoleActiveMatch
	RoleBookmark
	RoleMuted
)

// Severity classifies a diagnostic span.
type Severity uint8

const (
	SeverityError Severity = iota + 1
	SeverityWarning
	SeverityInfo
	SeverityHint
)

// Diagnostic marks a byte span with a severity squiggle/underline and message.
type Diagnostic struct {
	Start    int
	End      int
	Severity Severity
	Message  string
	Source   string
	Code     string
}

// LineBackground highlights an inclusive line span [First, Last].
type LineBackground struct {
	First int
	Last  int
	Role  StyleRole
	RGBA  uint32 // optional explicit 0xRRGGBBAA override when non-zero
}

// TextBackground highlights a byte range [Start, End) (e.g., LSP read/write
// symbol highlights or search matches).
type TextBackground struct {
	Start int
	End   int
	Role  StyleRole
	RGBA  uint32 // optional explicit 0xRRGGBBAA override when non-zero
}

// GutterMarkKind classifies marks displayed in the editor gutter.
type GutterMarkKind uint8

const (
	GutterMarkDot             GutterMarkKind = iota
	GutterMarkBar                            // e.g., git diff added/modified bar
	GutterMarkDeletedTriangle                // e.g., git diff deleted lines marker
	GutterMarkDiagnostic
	GutterMarkBookmark
)

// GutterMark places an indicator on 0-based Line in the gutter.
type GutterMark struct {
	Line    int
	Kind    GutterMarkKind
	Role    StyleRole
	RGBA    uint32
	Tooltip string
	Data    any
}

// DocumentLink marks a Cmd/Ctrl-clickable byte range (e.g., URL or LSP link).
type DocumentLink struct {
	Start   int
	End     int
	Target  string
	Tooltip string
	Data    any
}

// TrailingText renders virtual ghost text at the end of Line (e.g., inline git
// blame or inline diagnostic summary).
type TrailingText struct {
	Line int
	Text string
	Role StyleRole
	RGBA uint32
	Data any
}

// ScrollMark places a tick mark on the scrollbar overview track.
type ScrollMark struct {
	Line     int
	Role     StyleRole
	RGBA     uint32
	Priority uint8
}

// Canonical completion item kinds matching LSP CompletionItemKind names.
const (
	CompletionKindText     = "text"
	CompletionKindFunction = "function"
	CompletionKindMethod   = "method"
	CompletionKindField    = "field"
	CompletionKindVariable = "variable"
	CompletionKindType     = "type"
	CompletionKindConstant = "constant"
	CompletionKindKeyword  = "keyword"
	CompletionKindModule   = "module"
	CompletionKindSnippet  = "snippet"
)

// CompletionItem describes one autocomplete candidate supplied by an LSP or app.
type CompletionItem struct {
	Label           string
	InsertText      string
	IsSnippet       bool
	Kind            string
	Detail          string
	Documentation   string
	FilterText      string
	ReplaceRange    *buffer.Range
	AdditionalEdits []buffer.Edit
	Data            any
}

// CompletionState is the headless autocomplete popup controller.
type CompletionState struct {
	Open         bool
	Requested    bool
	Items        []CompletionItem
	Selected     int
	Prefix       string
	AnchorOffset int
	ReplaceRange buffer.Range
}

// Show opens the completion controller with items anchored at anchorOffset.
func (c *CompletionState) Show(anchorOffset int, replaceRange buffer.Range, prefix string, items []CompletionItem) {
	c.Requested = false
	c.Items = items
	c.Prefix = prefix
	c.AnchorOffset = anchorOffset
	c.ReplaceRange = replaceRange
	c.Selected = 0
	c.Open = len(items) > 0
}

// Dismiss closes the completion popup.
func (c *CompletionState) Dismiss() {
	c.Open = false
	c.Requested = false
	c.Items = nil
	c.Selected = 0
}

// Move moves the highlighted completion index by delta (wrapping around).
func (c *CompletionState) Move(delta int) {
	if !c.Open || len(c.Items) == 0 {
		return
	}
	n := len(c.Items)
	c.Selected = ((c.Selected+delta)%n + n) % n
}

// AcceptCompletion applies the selected completion item to st (expanding
// snippets and applying AdditionalEdits atomically) and closes the popup.
func (st *State) AcceptCompletion() bool {
	if !st.Completion.Open || len(st.Completion.Items) == 0 || st.Options.ReadOnly {
		return false
	}
	idx := max(0, min(st.Completion.Selected, len(st.Completion.Items)-1))
	item := st.Completion.Items[idx]
	rep := st.Completion.ReplaceRange
	if item.ReplaceRange != nil {
		rep = *item.ReplaceRange
	}
	text := item.InsertText
	if text == "" {
		text = item.Label
	}
	st.Completion.Dismiss()

	st.Buffer.Transact("Accept Completion", func() {
		if len(item.AdditionalEdits) > 0 {
			st.applyBufferEdit(item.AdditionalEdits, st.selectionRanges(), nil)
		}
		st.SetSelections(Selection{Anchor: rep.Start, Head: rep.End, GoalCol: -1})
		if item.IsSnippet {
			st.InsertSnippet(text)
		} else {
			st.InsertText(text)
		}
	})
	return true
}

// HoverState is the headless hover card controller.
type HoverState struct {
	Open      bool
	Requested bool
	Offset    int
	Range     buffer.Range
	Content   string
	Data      any
}

// Show displays hover content for byte range r.
func (h *HoverState) Show(offset int, r buffer.Range, content string, data any) {
	h.Requested = false
	h.Offset = offset
	h.Range = r
	h.Content = content
	h.Data = data
	h.Open = content != "" || data != nil
}

// Dismiss closes the hover card.
func (h *HoverState) Dismiss() {
	h.Open = false
	h.Requested = false
	h.Content = ""
	h.Data = nil
}

// GoToLineState is the headless "Go to Line[:Col]" bar controller.
type GoToLineState struct {
	Open  bool
	Input string
}

// Parse parses 1-based "line" or "line:col" into 0-based (line, col, ok).
func (g GoToLineState) Parse() (line, col int, ok bool) {
	s := strings.TrimSpace(g.Input)
	s = strings.TrimPrefix(s, ":")
	if s == "" {
		return 0, 0, false
	}
	parts := strings.SplitN(s, ":", 2)
	ln, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || ln < 1 {
		return 0, 0, false
	}
	c := 0
	if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		cv, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || cv < 1 {
			return 0, 0, false
		}
		c = cv - 1
	}
	return ln - 1, c, true
}

// SubmitGoToLine jumps st to the parsed GoToLine position and closes the bar.
func (st *State) SubmitGoToLine() bool {
	ln, col, ok := st.GoToLine.Parse()
	if !ok {
		return false
	}
	st.GoToLine.Open = false
	st.GoTo(buffer.Pos{Line: ln, Col: col})
	return true
}

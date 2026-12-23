package model

import (
	"strings"
	"testing"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
)

func TestMultiCursorEditingNextOccurrenceAndPaste(t *testing.T) {
	t.Parallel()
	b := buffer.New("foo = 1\nbar = foo\nbaz = foo")
	st := NewState(b)
	st.SetLanguage(syntax.GoLanguage())

	// Caret on first "foo": CmdSelectNextOccurrence selects "foo", twice more adds both other occurrences.
	if !st.Run(CmdSelectNextOccurrence) {
		t.Fatal("first SelectNextOccurrence failed")
	}
	if !st.Run(CmdSelectNextOccurrence) || !st.Run(CmdSelectNextOccurrence) {
		t.Fatal("subsequent SelectNextOccurrence failed")
	}
	if len(st.Selections()) != 3 {
		t.Fatalf("Selections count = %d, want 3", len(st.Selections()))
	}

	// Type "qux" -> replaces all 3 occurrences atomically.
	st.InsertText("qux")
	if got := b.String(); got != "qux = 1\nbar = qux\nbaz = qux" {
		t.Fatalf("after multi-cursor insert = %q", got)
	}

	// Paste matching 3 lines distributes 1 line per cursor!
	st.ReadClipboard = func() string { return "A\nB\nC" }
	st.Run(CmdPaste)
	if got := b.String(); got != "quxA = 1\nbar = quxB\nbaz = quxC" {
		t.Fatalf("after multi-cursor paste = %q", got)
	}

	// Escape collapses back to single primary cursor.
	if !st.Run(CmdCancel) || len(st.Selections()) != 1 {
		t.Fatalf("after Cancel selections = %d, want 1", len(st.Selections()))
	}

	// Undo reverts the multi-cursor paste cleanly.
	st.Run(CmdUndo)
	if got := b.String(); got != "qux = 1\nbar = qux\nbaz = qux" {
		t.Fatalf("after Undo = %q", got)
	}
}

func TestAutoCloseBracketsIndentCommentMoveAndDuplicateLines(t *testing.T) {
	t.Parallel()
	b := buffer.New("func f() {\n\ta := 1\n\tb := 2\n}")
	st := NewState(b)
	st.SetLanguage(syntax.GoLanguage())

	// Toggle comment on lines 1..2.
	s1 := b.Snapshot().PosToByte(buffer.Pos{Line: 1, Col: 0})
	e2 := b.Snapshot().PosToByte(buffer.Pos{Line: 2, Col: 4})
	st.SetSelections(Selection{Anchor: s1, Head: e2})
	st.Run(CmdToggleLineComment)
	if got := b.String(); got != "func f() {\n\t// a := 1\n\t// b := 2\n}" {
		t.Fatalf("after comment = %q", got)
	}
	st.Run(CmdToggleLineComment)
	if got := b.String(); got != "func f() {\n\ta := 1\n\tb := 2\n}" {
		t.Fatalf("after uncomment = %q", got)
	}

	// Move line 2 up above line 1.
	st.GoTo(buffer.Pos{Line: 2, Col: 1})
	st.Run(CmdMoveLinesUp)
	if got := b.String(); got != "func f() {\n\tb := 2\n\ta := 1\n}" {
		t.Fatalf("after MoveLinesUp = %q", got)
	}

	// Duplicate line 1 down.
	st.Run(CmdDuplicateLineDown)
	if got := b.String(); got != "func f() {\n\tb := 2\n\tb := 2\n\ta := 1\n}" {
		t.Fatalf("after DuplicateLineDown = %q", got)
	}

	// Auto-close brackets + overtype closing bracket.
	b2 := buffer.New("")
	st2 := NewState(b2)
	st2.InsertText("(")
	if b2.String() != "()" || st2.PrimarySelection().Head != 1 {
		t.Fatalf("auto-close got %q head=%d", b2.String(), st2.PrimarySelection().Head)
	}
	st2.InsertText("x")
	st2.InsertText(")") // overtypes existing ')'
	if b2.String() != "(x)" || st2.PrimarySelection().Head != 3 {
		t.Fatalf("overtype got %q head=%d", b2.String(), st2.PrimarySelection().Head)
	}

	// Wrap selection in quotes.
	st2.SetSelections(Selection{Anchor: 1, Head: 2})
	st2.InsertText(`"`)
	if b2.String() != `("x")` {
		t.Fatalf("wrap selection got %q", b2.String())
	}
}

func TestSharedBufferTwoStatesSync(t *testing.T) {
	t.Parallel()
	b := buffer.New("line 0\nline 1\nline 2\n")
	st1 := NewState(b)
	st2 := NewState(b)

	// Place st2 caret at start of line 2.
	st2.GoTo(buffer.Pos{Line: 2, Col: 0})
	// Insert a new line at the very top via st1.
	st1.GoTo(buffer.Pos{Line: 0, Col: 0})
	st1.InsertText("inserted\n")

	// st2 syncs automatically and its caret moves down to line 3!
	if got := st2.CursorPos(); got != (buffer.Pos{Line: 3, Col: 0}) {
		t.Fatalf("st2 CursorPos after st1 insert = %+v, want {3 0}", got)
	}
}

func TestDisplayMapFoldsWrapBlocksHiddenAndStickyHeaders(t *testing.T) {
	t.Parallel()
	src := strings.Join([]string{
		"package main",
		"import (",
		`	"fmt"`,
		`	"os"`,
		")",
		"func main() {",
		"	if true {",
		"		fmt.Println(os.Args)",
		"	}",
		"}",
	}, "\n")
	b := buffer.New(src)
	st := NewState(b)
	st.SetLanguage(syntax.GoLanguage())

	// Fold imports (lines 1..4 -> hides 2, 3, 4 = 3 lines removed).
	if !st.FoldImports() {
		t.Fatal("FoldImports returned false")
	}
	// Add an inter-line block below line 5 (40 DIPs tall).
	st.SetBlocks([]Block{{AfterLine: 5, Height: 40, Key: "peek"}})

	dm := st.Display(20, 0)
	// 10 lines - 3 folded + 1 block = 8 display rows.
	if dm.RowCount() != 8 {
		t.Fatalf("RowCount = %d, want 8", dm.RowCount())
	}
	wantH := float32(7*20 + 40)
	if dm.TotalHeight() != wantH {
		t.Fatalf("TotalHeight = %v, want %v", dm.TotalHeight(), wantH)
	}
	// Row 1 should be buffer line 1 with FoldedEnd=4.
	if r := dm.Row(1); r.BufferLine != 1 || r.FoldedEnd != 4 {
		t.Fatalf("row 1 = %+v, want BufferLine=1 FoldedEnd=4", r)
	}
	// Row 3 should be the inter-line block after line 5.
	if r := dm.Row(3); r.Kind != RowBlock || r.Height != 40 {
		t.Fatalf("row 3 = %+v, want RowBlock height 40", r)
	}
	// Sticky headers at line 7 should report func main (line 5) and if true (line 6).
	sticky := st.StickyHeaders(7, 3)
	if len(sticky) != 2 || sticky[0] != 5 || sticky[1] != 6 {
		t.Fatalf("StickyHeaders(7) = %v, want [5 6]", sticky)
	}

	// Test soft wrap on a long line.
	bWrap := buffer.New("    hello world this is a fairly long line for wrapping")
	stWrap := NewState(bWrap, Options{SoftWrap: true, WrapColumn: 20, WrapIndent: WrapIndentSame})
	dmWrap := stWrap.Display(20, 20)
	if dmWrap.RowCount() < 3 {
		t.Fatalf("expected >= 3 wrapped rows, got %d", dmWrap.RowCount())
	}
	if dmWrap.Row(1).WrapIndent != 4 {
		t.Fatalf("continuation WrapIndent = %d, want 4", dmWrap.Row(1).WrapIndent)
	}
}

func TestFindReplaceRegexAndAtomicUndo(t *testing.T) {
	t.Parallel()
	b := buffer.New("foo1 bar foo2 foo10")
	st := NewState(b)
	st.SetFindOpts(FindOpts{
		Query:       `foo(\d+)`,
		Replacement: `item_$1`,
		Regex:       true,
	})
	if len(st.Find.Matches) != 3 {
		t.Fatalf("Matches = %d, want 3", len(st.Find.Matches))
	}
	n := st.ReplaceAll()
	if n != 3 || b.String() != "item_1 bar item_2 item_10" {
		t.Fatalf("ReplaceAll n=%d str=%q", n, b.String())
	}
	// Single atomic undo reverts all 3 replacements.
	st.Run(CmdUndo)
	if b.String() != "foo1 bar foo2 foo10" {
		t.Fatalf("after Undo ReplaceAll = %q", b.String())
	}
}

func TestSnippetMirroredTabstopsAndCompletion(t *testing.T) {
	t.Parallel()
	b := buffer.New("func main() {\n\tfor\n}")
	st := NewState(b)

	// Place completion replacing "for" on line 1.
	forStart := strings.Index(b.String(), "for")
	st.Completion.Show(forStart+3, buffer.Range{Start: forStart, End: forStart + 3}, "for", []CompletionItem{
		{
			Label:      "fori",
			InsertText: "for ${1:i} := 0; $1 < ${2:n}; $1++ {\n\t$0\n}",
			IsSnippet:  true,
		},
	})
	if !st.AcceptCompletion() {
		t.Fatal("AcceptCompletion failed")
	}
	if st.Snippet == nil {
		t.Fatal("expected active SnippetSession")
	}
	// Mirrored $1 should have 3 cursors!
	if len(st.Selections()) != 3 {
		t.Fatalf("mirrored $1 selections = %d, want 3", len(st.Selections()))
	}
	// Typing "idx" renames all 3 occurrences of "i" simultaneously!
	st.InsertText("idx")
	if !strings.Contains(b.String(), "for idx := 0; idx < n; idx++") {
		t.Fatalf("after mirrored snippet edit = %q", b.String())
	}
	// Tab jumps to $2 ("n").
	if !st.HandleInput(InputEvent{Kind: InputKeyDown, Key: "Tab"}, true) {
		t.Fatal("Tab to $2 failed")
	}
	if st.SelectedText() != "n" {
		t.Fatalf("selected at $2 = %q, want %q", st.SelectedText(), "n")
	}
	st.InsertText("count")
	// Tab jumps to $0 and ends snippet session.
	st.HandleInput(InputEvent{Kind: InputKeyDown, Key: "Tab"}, true)
	if st.Snippet != nil {
		t.Fatal("expected SnippetSession to end at $0")
	}
	if !strings.Contains(b.String(), "for idx := 0; idx < count; idx++") {
		t.Fatalf("final snippet text = %q", b.String())
	}
}

func TestGoToLineAndModalOnInputInterception(t *testing.T) {
	t.Parallel()
	b := buffer.New("one\ntwo\nthree four\n")
	st := NewState(b)

	st.GoToLine.Open = true
	st.GoToLine.Input = "3:7"
	if !st.SubmitGoToLine() {
		t.Fatal("SubmitGoToLine failed")
	}
	if got := st.CursorPos(); got != (buffer.Pos{Line: 2, Col: 6}) {
		t.Fatalf("CursorPos after GoToLine 3:7 = %+v, want {2 6}", got)
	}

	// Simulate Vim normal-mode OnInput interceptor swallowing 'j' as CmdMoveDown.
	intercepted := 0
	st.OnInput = func(ev InputEvent) bool {
		if ev.Kind == InputText && ev.Text == "j" {
			intercepted++
			st.Run(CmdMoveUp)
			return true
		}
		return false
	}
	st.HandleInput(InputEvent{Kind: InputText, Text: "j"}, true)
	if intercepted != 1 || st.CursorPos().Line != 1 {
		t.Fatalf("modal interception failed: count=%d pos=%+v", intercepted, st.CursorPos())
	}
	if strings.Contains(b.String(), "j") {
		t.Fatal("intercepted 'j' should not have been inserted into buffer")
	}
}

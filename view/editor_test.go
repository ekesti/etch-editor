package view_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch-editor/view"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
	"ekesti.dev/etch/ui/uitest"
	"ekesti.dev/limn"
	limntheme "ekesti.dev/limn/theme"
)

func TestEditorTypingSelectionAndNoDevWarnings(t *testing.T) {
	t.Parallel()

	buf := buffer.New("package main\n\nfunc main() {\n}\n")
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("go"))

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				TestID:     "code-editor",
				CaretGlide: true,
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   800,
		Height:  600,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	tv.ClickTestID(t, "code-editor")
	st.GoTo(buffer.Pos{Line: 3, Col: 0})
	tv.StepFrame(16 * time.Millisecond)

	tv.TypeText("\tfmt.Println(\"hello\")")
	tv.PressKey(input.KeyEnter)
	tv.StepFrame(16 * time.Millisecond)

	got := buf.String()
	if !strings.Contains(got, `fmt.Println("hello")`) {
		t.Fatalf("buffer after typing = %q, expected fmt.Println(\"hello\")", got)
	}

	// Step through 2 full caret blink cycles (2.4s) and verify zero DevWarnings!
	for i := 0; i < 150; i++ {
		tv.StepFrame(16 * time.Millisecond)
	}
	tv.AssertNoDevWarnings(t)
}

func TestEditorL1CaretBlinkZeroParentRebuilds(t *testing.T) {
	t.Parallel()

	buf := buffer.New("hello world\nsecond line\n")
	st := model.NewState(buf)

	parentBuilds := 0
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		parentBuilds++
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				TestID: "blink-ed",
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   640,
		Height:  400,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	tv.FocusTestID(t, "blink-ed")
	tv.Settle(10)
	buildsAfterFocus := parentBuilds

	// Advance 2.5 seconds of virtual time across multiple 530ms blink flips.
	for i := 0; i < 60; i++ {
		tv.StepFrame(50 * time.Millisecond)
	}

	if parentBuilds != buildsAfterFocus {
		t.Fatalf("caret blink caused %d unexpected parent L2 rebuilds (before=%d, after=%d)",
			parentBuilds-buildsAfterFocus, buildsAfterFocus, parentBuilds)
	}
	tv.AssertNoDevWarnings(t)
}

func TestEditor100KLinesScrollAndMinimap(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	sb.Grow(100000 * 32)
	for i := 0; i < 100000; i++ {
		fmt.Fprintf(&sb, "func line_%06d() int { return %d }\n", i, i)
	}
	buf := buffer.New(sb.String())
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("go"))

	var scroll ui.ScrollState
	parentBuilds := 0
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		parentBuilds++
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				TestID:        "big-ed",
				Scroll:        &scroll,
				ShowMinimap:   true,
				StickyHeaders: 3,
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   800,
		Height:  600,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	buildsInitial := parentBuilds

	// Scroll to middle and near bottom of 100K-line document via L1 ScrollState.
	scroll.ScrollTo(0, 50000*20)
	tv.StepFrame(16 * time.Millisecond)
	scroll.ScrollTo(0, 99950*20)
	tv.StepFrame(16 * time.Millisecond)

	// Scroll wheel gestures should not rebuild parent scope either.
	for i := 0; i < 10; i++ {
		tv.Scroll(300, 300, 0, -40)
	}

	if parentBuilds != buildsInitial {
		t.Fatalf("scrolling 100K lines caused %d unexpected parent L2 rebuilds", parentBuilds-buildsInitial)
	}
	tv.AssertNoDevWarnings(t)
}

func TestEditorIMECompositionAndUTF16(t *testing.T) {
	t.Parallel()

	// Include a 4-byte emoji (2 UTF-16 code units) before caret to test exact UTF-16 math!
	buf := buffer.New("Hi 😀 ")
	st := model.NewState(buf)
	st.SetSelections(model.Caret(buf.Len()))

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{TestID: "ime-ed"}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   640,
		Height:  400,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	tv.FocusTestID(t, "ime-ed")
	tv.StepFrame(16 * time.Millisecond)

	ti := tv.Harness().TextInputState()
	if !ti.Active || ti.Client == nil {
		t.Fatalf("expected active TextInputClient when focused, got %+v", ti)
	}
	// "Hi 😀 " is 3 + 2 + 1 = 6 UTF-16 code units.
	sel := ti.Client.Selection()
	if sel.Range.Start != 6 || sel.Range.End != 6 {
		t.Fatalf("UTF-16 selection = %+v, want {6, 6}", sel.Range)
	}

	// Start IME composition with CJK preedit.
	ti.Client.SetMarkedText(nil, "にほん", input.TextRange{Start: 3, End: 3})
	tv.StepFrame(16 * time.Millisecond)
	mr, ok := ti.Client.MarkedRange()
	if !ok || mr.Start != 6 || mr.End != 9 {
		t.Fatalf("MarkedRange = (%+v, %v), want ({6,9}, true)", mr, ok)
	}
	rect, _, okBounds := ti.Client.BoundsForRange(mr)
	if !okBounds || rect.H <= 0 {
		t.Fatalf("BoundsForRange failed: rect=%+v ok=%v", rect, okBounds)
	}

	// Commit final text replacing marked range.
	ti.Client.ReplaceText(nil, "日本")
	tv.StepFrame(16 * time.Millisecond)
	if _, stillMarked := ti.Client.MarkedRange(); stillMarked {
		t.Fatal("expected marked range cleared after commit")
	}
	if got := buf.String(); got != "Hi 😀 日本" {
		t.Fatalf("buffer after IME commit = %q, want %q", got, "Hi 😀 日本")
	}
	tv.AssertNoDevWarnings(t)
}

func TestEditorAccessibilityVirtualLines(t *testing.T) {
	t.Parallel()

	buf := buffer.New("alpha\nbeta\ngamma\n")
	st := model.NewState(buf)

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{TestID: "a11y-ed"}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   640,
		Height:  400,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.SetAccessibility(true)
	tv.StepFrame(16 * time.Millisecond)

	tree := tv.AccessTree()
	if tree == nil || len(tree.Nodes) == 0 {
		t.Fatal("expected non-empty accessibility tree")
	}
	foundAlpha, foundBeta := false, false
	for _, n := range tree.Nodes {
		if n.Label == "Line 1" && n.Value == "alpha" {
			foundAlpha = true
		}
		if n.Label == "Line 2" && n.Value == "beta" {
			foundBeta = true
		}
	}
	if !foundAlpha || !foundBeta {
		t.Fatalf("missing virtual line boxes in AccessTree: alpha=%v beta=%v nodes=%d", foundAlpha, foundBeta, len(tree.Nodes))
	}
	tv.AssertNoDevWarnings(t)
}

func TestEditorMountedBlocksReplacementsAndOverlays(t *testing.T) {
	t.Parallel()

	buf := buffer.New("const accent = \"#61AFEF\"\nconst bg = \"#16181D\"\n")
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("go"))
	st.Diagnostics = []model.Diagnostic{
		{Start: 6, End: 12, Severity: model.SeverityWarning, Message: "unused const"},
	}
	st.GutterMarks = []model.GutterMark{
		{Line: 0, Kind: model.GutterMarkBar, Role: model.RoleAdded},
	}
	st.TrailingTexts = []model.TrailingText{
		{Line: 0, Text: "alice · 2h ago", Role: model.RoleMuted},
	}
	st.ScrollMarks = []model.ScrollMark{
		{Line: 0, Role: model.RoleWarning},
	}
	st.SetInlays([]model.Inlay{
		{Offset: 12, Text: ": string"},
	})
	st.SetBlocks([]model.Block{
		{AfterLine: 1, Height: 36, Key: "diag-card", Data: "Inline diagnostic details"},
	})
	st.SetReplacements([]model.Replacement{
		{Start: 16, End: 23, Width: 16, Key: "swatch-0", Data: "#61AFEF"},
	})
	st.OpenFind(false)
	st.SetFindOpts(model.FindOpts{Query: "const"})
	st.Hover.Show(6, buffer.Range{Start: 6, End: 12}, "const accent string", nil)

	blockClicked := false
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				TestID:          "rich-ed",
				DefaultOverlays: true,
				ShowWhitespace:  true,
				RenderBlock: func(c *ui.Ctx, b model.Block) {
					ui.Box(c).TestID("mounted-block").Fill().OnClick(func(ev *ui.InputEvent) {
						blockClicked = true
						ev.StopPropagation()
					}).Body(func() {
						ui.Text(c, fmt.Sprint(b.Data))
					})
				},
				RenderReplacement: func(c *ui.Ctx, r model.Replacement) {
					ui.Box(c).TestID("mounted-swatch").Fill().Bg(ui.Hex(0x61AFEF))
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   800,
		Height:  600,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)

	// Verify both mounted Block and mounted inline Replacement are live Etch nodes!
	tv.ClickTestID(t, "mounted-block")
	if !blockClicked {
		t.Fatal("expected mounted Block OnClick to fire")
	}
	_ = tv.MustFindByTestID(t, "mounted-swatch")
	tv.AssertNoDevWarnings(t)
}

func TestEditorControllerCursorShapesReplacementShiftAndContextMenu(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	sb.WriteString("color: #61AFEF;\n")
	for i := 1; i < 60; i++ {
		fmt.Fprintf(&sb, "line %02d   \n", i)
	}
	buf := buffer.New(sb.String())
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("css"))
	st.Options.CursorShape = model.CursorBlock
	st.Options.NoInputMethod = true
	st.Options.Whitespace = model.WhitespaceTrailing
	st.Options.WrapGuides = []int{40, 80}

	// Zero-width color swatch inserted directly before "#61AFEF" (byte offset 7).
	st.SetReplacements([]model.Replacement{
		{Start: 7, End: 7, Width: 16, Key: "color-0", Data: "#61AFEF"},
	})

	var edCtrl view.EditorController
	ctxMenuLine := -1
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				TestID:     "ctrl-ed",
				Controller: &edCtrl,
				OnContextMenu: func(_ int, pos buffer.Pos, _, _ float32) {
					ctxMenuLine = pos.Line
				},
				RenderReplacement: func(c *ui.Ctx, r model.Replacement) {
					ui.Box(c).TestID("swatch-btn").Fill().Bg(ui.Hex(0x61AFEF))
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   720,
		Height:  300,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)

	// Verify NoInputMethod is respected when focused (for Vim Normal mode).
	edCtrl.Focus()
	tv.StepFrame(16 * time.Millisecond)
	if ti := tv.Harness().TextInputState(); !ti.NoInputMethod {
		t.Fatalf("expected NoInputMethod=true for Vim normal mode, got %+v", ti)
	}

	// Verify TextRect for '#' (offset 7) sits strictly to the right of the 16px swatch!
	hashRect, ok := edCtrl.TextRect(buffer.Range{Start: 7, End: 8})
	swatchNode := tv.MustFindByTestID(t, "swatch-btn")
	if !ok {
		t.Fatal("TextRect(7..8) failed")
	}
	if hashRect.X < swatchNode.Bounds.X+swatchNode.Bounds.W-1 {
		t.Fatalf("literal '#' at X=%.1f overlaps swatch [%.1f..%.1f]",
			hashRect.X, swatchNode.Bounds.X, swatchNode.Bounds.X+swatchNode.Bounds.W)
	}

	// Verify EditorController scrolling & VisibleLines.
	edCtrl.RevealLine(40, view.RevealTop)
	tv.StepFrame(16 * time.Millisecond)
	first, last := edCtrl.VisibleLines()
	if first < 38 || first > 42 || last <= first {
		t.Fatalf("VisibleLines after RevealLine(40, Top) = (%d, %d)", first, last)
	}
	if edCtrl.ViewportHeight() < 250 {
		t.Fatalf("ViewportHeight = %.1f", edCtrl.ViewportHeight())
	}

	// Verify right-click OnContextMenu fires.
	tv.RightClickAt(200, 40)
	if ctxMenuLine < 0 {
		t.Fatal("expected OnContextMenu to fire on secondary click")
	}

	// Switch to CursorUnderline and verify software render & zero DevWarnings.
	st.Options.CursorShape = model.CursorUnderline
	edCtrl.Refresh()
	tv.StepFrame(16 * time.Millisecond)
	tv.AssertNoDevWarnings(t)
}

func TestThemeFromLimnPalette(t *testing.T) {
	t.Parallel()

	lt, ok := limntheme.ByName("tokyo-night")
	if !ok {
		t.Fatal("limn tokyo-night theme not found")
	}
	th := view.ThemeFromLimn(lt)
	if th.Background.IsZero() || th.TokenColor(limn.Keyword).IsZero() || th.TokenColor(limn.String).IsZero() {
		t.Fatalf("ThemeFromLimn produced zero colors: bg=%+v kwd=%+v str=%+v",
			th.Background, th.TokenColor(limn.Keyword), th.TokenColor(limn.String))
	}
}

func TestEditorScrollBeyondLastLineAndPixelAlignedWrapGuide(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	for i := range 25 {
		fmt.Fprintf(&sb, "line %02d\n", i)
	}
	buf := buffer.New(sb.String())
	st := model.NewState(buf)
	st.Options.WrapGuides = []int{10}

	var edCtrl view.EditorController
	th := view.DefaultLightTheme()
	th.Background = ui.RGBA(1, 1, 1, 1)
	th.IndentGuide = ui.RGBA(0, 0, 0, 0.5)

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				TestID:     "guide-ed",
				Controller: &edCtrl,
				Theme:      th,
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   640,
		Height:  700,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)

	// Short 25-line file in a 700px viewport must scroll beyond last line by default.
	targetY := edCtrl.LineTop(15)
	edCtrl.SetScrollY(targetY)
	tv.StepFrame(16 * time.Millisecond)
	if got := edCtrl.ScrollY(); got < targetY-1 {
		t.Fatalf("ScrollY() = %.1f after SetScrollY(%.1f), want scroll beyond last line", got, targetY)
	}

	// Verify 1px wrap guide renders crisply on a single pixel column at full IndentGuide alpha (~128 on white).
	w, h, px := tv.Readback()
	if w != 640 || h != 700 {
		t.Fatalf("Readback size = %dx%d, want 640x700", w, h)
	}
	y := 550 // below all 25 lines (scrolled past), strictly clean background + wrap guide
	var darkCols []int
	for x := 60; x < 300; x++ {
		off := (y*w + x) * 4
		r, g, b := px[off], px[off+1], px[off+2]
		if r < 240 && g < 240 && b < 240 {
			darkCols = append(darkCols, x)
		}
	}
	if len(darkCols) != 1 {
		t.Fatalf("expected crisp 1px wrap guide column, got %d columns: %v", len(darkCols), darkCols)
	}
	guideOff := (y*w + darkCols[0]) * 4
	if r := px[guideOff]; r < 115 || r > 140 {
		t.Fatalf("wrap guide pixel R=%d at x=%d, want ~128 (full 0.5 alpha on white)", r, darkCols[0])
	}

	// Disabling ScrollBeyondLastLine clamps short file scroll back to 0.
	st.Options.DisableScrollBeyondLastLine = true
	edCtrl.Refresh()
	tv.StepFrame(16 * time.Millisecond)
	if got := edCtrl.ScrollY(); got != 0 {
		t.Fatalf("ScrollY() = %.1f with DisableScrollBeyondLastLine=true, want 0", got)
	}
	tv.AssertNoDevWarnings(t)
}

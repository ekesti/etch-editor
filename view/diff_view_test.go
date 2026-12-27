package view_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/diff"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch-editor/view"
	"ekesti.dev/etch/ui"
	"ekesti.dev/etch/ui/uitest"
)

func TestDiffViewSplitUnifiedExpandAndRevert(t *testing.T) {
	t.Parallel()

	var oldLines, newLines []string
	for i := 0; i < 30; i++ {
		s := fmt.Sprintf("func step_%02d() { return }", i)
		oldLines = append(oldLines, s)
		if i == 15 {
			newLines = append(newLines, "func step_15() { println(\"changed\") }")
			newLines = append(newLines, "func extra_15() {}")
		} else {
			newLines = append(newLines, s)
		}
	}
	oldBuf := buffer.New(strings.Join(oldLines, "\n") + "\n")
	newBuf := buffer.New(strings.Join(newLines, "\n") + "\n")
	ds := diff.New(oldBuf, newBuf, syntax.Named("go"))
	ds.SetEditable(true, false)

	var scroll ui.ScrollState
	parentBuilds := 0
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		parentBuilds++
		ui.Box(c).Fill().Body(func() {
			view.DiffView(c, ds, view.DiffViewOpts{
				TestID:          "diff-viewer",
				Scroll:          &scroll,
				ShowHunkActions: true,
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   960,
		Height:  600,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	buildsInitial := parentBuilds

	// Scroll should not rebuild parent scope!
	tv.Scroll(400, 300, 0, -60)
	if parentBuilds != buildsInitial {
		t.Fatalf("diff scroll rebuilt parent %d times", parentBuilds-buildsInitial)
	}

	// Click "expand all" on separator 0!
	rowsBefore := len(ds.Rows())
	tv.ClickTestID(t, "diff-sep-all-0")
	tv.StepFrame(16 * time.Millisecond)
	if len(ds.Rows()) <= rowsBefore {
		t.Fatalf("expected more rows after expanding separator (before=%d, after=%d)", rowsBefore, len(ds.Rows()))
	}

	// Switch to unified mode and software-render.
	ds.SetMode(diff.ModeUnified)
	tv.StepFrame(16 * time.Millisecond)

	// Switch back to split and revert hunk 0 via mounted Revert button!
	ds.SetMode(diff.ModeSplit)
	tv.StepFrame(16 * time.Millisecond)
	scroll.ScrollTo(0, 0)
	tv.StepFrame(16 * time.Millisecond)
	tv.ClickTestID(t, "diff-revert-0")
	tv.StepFrame(16 * time.Millisecond)

	if len(ds.Hunks()) != 0 {
		t.Fatalf("expected 0 hunks after Revert button click, got %d", len(ds.Hunks()))
	}
	tv.AssertNoDevWarnings(t)
}

func TestDiffViewPatchAndReviewBlocks(t *testing.T) {
	t.Parallel()

	rawPatch := `diff --git a/app.go b/app.go
--- a/app.go
+++ b/app.go
@@ -1,4 +1,5 @@ package app
 package app
-var version = 1
+var version = 2
+var debug = true
 func init() {}
`
	patches := diff.ParseUnifiedDiff(rawPatch)
	if len(patches) != 1 {
		t.Fatalf("patches = %d", len(patches))
	}
	ds := diff.NewFromPatch(patches[0], syntax.Named("go"))
	ds.SetBlocks([]diff.ReviewBlock{
		{ID: "rev-1", Side: diff.SideNew, Line: 1, Height: 40, Data: "Should debug default to false?"},
	})

	blockClicked := false
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.DiffView(c, ds, view.DiffViewOpts{
				TestID: "patch-viewer",
				RenderBlock: func(c *ui.Ctx, b diff.ReviewBlock) {
					ui.Box(c).TestID("review-card").Fill().OnClick(func(ev *ui.InputEvent) {
						blockClicked = true
						ev.StopPropagation()
					}).Body(func() {
						ui.Text(c, fmt.Sprint(b.Data))
					})
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   800,
		Height:  480,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)
	tv.ClickTestID(t, "review-card")
	if !blockClicked {
		t.Fatal("expected mounted review block click to fire")
	}
	tv.AssertNoDevWarnings(t)
}

func TestDiffViewControllerOverviewMarksAndGutterRangeSelect(t *testing.T) {
	t.Parallel()

	var oldLines, newLines []string
	for i := 0; i < 60; i++ {
		s := fmt.Sprintf("func longLineNumber_%02d(arg string) string { return arg + %q }", i, strings.Repeat("x", 60))
		oldLines = append(oldLines, s)
		if i == 5 || i == 45 {
			newLines = append(newLines, s+" // updated")
		} else {
			newLines = append(newLines, s)
		}
	}
	ds := diff.New(buffer.New(strings.Join(oldLines, "\n")+"\n"), buffer.New(strings.Join(newLines, "\n")+"\n"), syntax.Named("go"))
	ds.SetExpandUnchanged(true)
	ds.SetFlags([]diff.Flag{{Side: diff.SideNew, Line: 5, Label: "needs review"}})

	var dc view.DiffController
	var gotRange diff.LineRange
	rangeSelected := false

	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.DiffView(c, ds, view.DiffViewOpts{
				TestID:           "diff-ctrl-view",
				Controller:       &dc,
				ShowGutterButton: true,
				OnSelectRange: func(r diff.LineRange) {
					gotRange = r
					rangeSelected = true
				},
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   900,
		Height:  320,
		Backend: uitest.BackendSoftware,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()

	tv.StepFrame(16 * time.Millisecond)

	// Navigate to hunk 1 and hunk 2 via DiffController.
	if !dc.NextHunk() {
		t.Fatal("NextHunk 1 failed")
	}
	tv.StepFrame(16 * time.Millisecond)
	y1 := dc.ScrollY()
	if !dc.NextHunk() {
		t.Fatal("NextHunk 2 failed")
	}
	tv.StepFrame(16 * time.Millisecond)
	if dc.ScrollY() <= y1 {
		t.Fatalf("expected second hunk further down: y1=%.1f y2=%.1f", y1, dc.ScrollY())
	}
	if !dc.PrevHunk() {
		t.Fatal("PrevHunk failed")
	}
	tv.StepFrame(16 * time.Millisecond)

	// Drag across left-pane gutter lines to select a multi-line review range!
	dc.SetScrollY(0)
	tv.StepFrame(16 * time.Millisecond)
	tv.Drag(20, 10, 20, 70)
	tv.StepFrame(16 * time.Millisecond)

	if !rangeSelected {
		t.Fatal("expected gutter drag to select a DiffLineRange")
	}
	if gotRange.Side != diff.SideOld || gotRange.End <= gotRange.Start {
		t.Fatalf("unexpected selected range = %+v", gotRange)
	}
	// Verify mounted '+' gutter button is present!
	_ = tv.MustFindByTestID(t, "diff-gutter-add")
	tv.AssertNoDevWarnings(t)
}

func TestDiffControllerActiveSide(t *testing.T) {
	t.Parallel()

	var unbound view.DiffController
	if got := unbound.ActiveSide(); got != diff.SideNew {
		t.Fatalf("unbound ActiveSide() = %v, want SideNew", got)
	}
	var nilCtrl *view.DiffController
	if got := nilCtrl.ActiveSide(); got != diff.SideNew {
		t.Fatalf("nil ActiveSide() = %v, want SideNew", got)
	}

	ds := diff.New(buffer.New("alpha\nbeta\n"), buffer.New("alpha\nBETA\n"), nil)
	ds.SetExpandUnchanged(true)
	var dc view.DiffController
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.DiffView(c, ds, view.DiffViewOpts{
				TestID:     "side-diff",
				Controller: &dc,
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   800,
		Height:  300,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		t.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()
	tv.StepFrame(16 * time.Millisecond)

	if got := dc.ActiveSide(); got != diff.SideNew {
		t.Fatalf("initial ActiveSide() = %v, want SideNew", got)
	}
	// Click left (old) split pane -> SideOld.
	tv.ClickAt(150, 20)
	if got := dc.ActiveSide(); got != diff.SideOld {
		t.Fatalf("after clicking left pane ActiveSide() = %v, want SideOld", got)
	}
	// Click right (new) split pane -> SideNew.
	tv.ClickAt(600, 20)
	if got := dc.ActiveSide(); got != diff.SideNew {
		t.Fatalf("after clicking right pane ActiveSide() = %v, want SideNew", got)
	}
	tv.AssertNoDevWarnings(t)
}

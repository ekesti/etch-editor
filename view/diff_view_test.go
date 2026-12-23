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

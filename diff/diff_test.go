package diff_test

import (
	"fmt"
	"strings"
	"testing"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/diff"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
)

func TestDiffLinesBasic(t *testing.T) {
	t.Parallel()

	oldLines := []string{"a", "b", "c", "d", "e"}
	newLines := []string{"a", "B", "c", "x", "y", "e"}

	hunks := diff.DiffLines(oldLines, newLines, diff.Options{})
	if len(hunks) != 2 {
		t.Fatalf("hunks = %+v, want 2", hunks)
	}
	if hunks[0] != (diff.Hunk{OldStart: 1, OldEnd: 2, NewStart: 1, NewEnd: 2}) {
		t.Fatalf("hunk[0] = %+v", hunks[0])
	}
	if hunks[1] != (diff.Hunk{OldStart: 3, OldEnd: 4, NewStart: 3, NewEnd: 5}) {
		t.Fatalf("hunk[1] = %+v", hunks[1])
	}
}

func TestDiffLinesIgnoreWhitespace(t *testing.T) {
	t.Parallel()

	oldLines := []string{"func main() {", "  x := 1", "}"}
	newLines := []string{"func main() {", "\tx  :=  1", "}"}

	if h := diff.DiffLines(oldLines, newLines, diff.Options{}); len(h) != 1 {
		t.Fatalf("strict diff hunks = %d, want 1", len(h))
	}
	if h := diff.DiffLines(oldLines, newLines, diff.Options{IgnoreWhitespace: true}); len(h) != 0 {
		t.Fatalf("ignore-whitespace diff hunks = %+v, want 0", h)
	}
}

func TestDiffWordsInlineSpans(t *testing.T) {
	t.Parallel()

	oldLine := "const maxRetries = 3"
	newLine := "const maxRetries = 10"
	oldSpans, newSpans := diff.DiffWords(oldLine, newLine)
	if len(oldSpans) != 1 || oldLine[oldSpans[0].Start:oldSpans[0].End] != "3" {
		t.Fatalf("oldSpans = %+v", oldSpans)
	}
	if len(newSpans) != 1 || newLine[newSpans[0].Start:newSpans[0].End] != "10" {
		t.Fatalf("newSpans = %+v", newSpans)
	}
}

func TestParseUnifiedDiffAndSetPatch(t *testing.T) {
	t.Parallel()

	raw := `diff --git a/main.go b/main.go
--- a/main.go
+++ b/main.go
@@ -10,5 +10,6 @@ func run() {
 	a := 1
-	b := 2
+	b := 20
+	c := 30
 	return
`
	patches := diff.ParseUnifiedDiff(raw)
	if len(patches) != 1 {
		t.Fatalf("patches = %d, want 1", len(patches))
	}
	fp := patches[0]
	if fp.OldPath != "main.go" || fp.NewPath != "main.go" {
		t.Fatalf("paths = %q -> %q", fp.OldPath, fp.NewPath)
	}
	added, deleted := fp.Stats()
	if added != 2 || deleted != 1 {
		t.Fatalf("stats = +%d -%d, want +2 -1", added, deleted)
	}

	ds := diff.NewFromPatch(fp, syntax.Named("go"))
	rows := ds.Rows()
	if len(rows) == 0 {
		t.Fatal("expected rows from patch")
	}
	// First row should be the @@ header separator.
	if rows[0].Kind != diff.RowSeparator || rows[0].Separator == nil || !strings.HasPrefix(rows[0].Separator.Header, "@@ -10,5 +10,6 @@") {
		t.Fatalf("row[0] = %+v, want patch header separator", rows[0])
	}
	// Context line should preserve 1-based line number 10.
	if rows[1].Kind != diff.RowUnchanged || rows[1].OldLineNum != 10 || rows[1].NewLineNum != 10 {
		t.Fatalf("row[1] = %+v, want unchanged line 10", rows[1])
	}
}

func TestDiffStateSplitUnifiedCollapseAndExpand(t *testing.T) {
	t.Parallel()

	var oldLines, newLines []string
	for i := 0; i < 40; i++ {
		line := fmt.Sprintf("line %02d", i)
		oldLines = append(oldLines, line)
		if i == 20 {
			newLines = append(newLines, "line 20 MODIFIED")
			newLines = append(newLines, "line 20 EXTRA")
		} else {
			newLines = append(newLines, line)
		}
	}

	oldBuf := buffer.New(strings.Join(oldLines, "\n"))
	newBuf := buffer.New(strings.Join(newLines, "\n"))
	ds := diff.New(oldBuf, newBuf, nil)
	ds.ContextLines = 2
	ds.ExpansionLines = 5
	ds.SetExpandUnchanged(false)
	// Force rebuild with new ContextLines.
	ds.SetMode(diff.ModeUnified)
	ds.SetMode(diff.ModeSplit)

	added, deleted := ds.Stats()
	if added != 2 || deleted != 1 {
		t.Fatalf("stats = +%d -%d, want +2 -1", added, deleted)
	}

	rows := ds.Rows()
	var seps []*diff.SeparatorInfo
	for _, r := range rows {
		if r.Kind == diff.RowSeparator && r.Separator != nil {
			seps = append(seps, r.Separator)
		}
	}
	if len(seps) != 2 {
		t.Fatalf("expected 2 collapsed separators (before & after hunk), got %d", len(seps))
	}
	if !seps[0].First || !seps[1].Last {
		t.Fatalf("separator flags: first=%v last=%v", seps[0].First, seps[1].Last)
	}

	// Expand first separator partially, then completely.
	hiddenBefore := seps[0].Hidden
	ds.ExpandSeparator(seps[0].OldStart, -1, false)
	rowsAfter := ds.Rows()
	if rowsAfter[0].Separator.Hidden != hiddenBefore-5 {
		t.Fatalf("hidden after partial expand = %d, want %d", rowsAfter[0].Separator.Hidden, hiddenBefore-5)
	}
	ds.ExpandSeparator(seps[0].OldStart, -1, true)
	if ds.Rows()[0].Kind != diff.RowUnchanged {
		t.Fatalf("expected first row unchanged after ExpandAll, got %+v", ds.Rows()[0])
	}

	// Switch to unified mode and verify delete comes before adds.
	ds.SetMode(diff.ModeUnified)
	urows := ds.Rows()
	foundDel, foundAdd := -1, -1
	for i, r := range urows {
		if r.Kind == diff.RowDeleted && foundDel < 0 {
			foundDel = i
		}
		if r.Kind == diff.RowAdded && foundAdd < 0 {
			foundAdd = i
		}
	}
	if foundDel < 0 || foundAdd < 0 || foundDel >= foundAdd {
		t.Fatalf("unified order broken: del=%d add=%d", foundDel, foundAdd)
	}
}

func TestDiffStateLiveEditRevertAndAccept(t *testing.T) {
	t.Parallel()

	oldBuf := buffer.New("one\ntwo\nthree\n")
	newBuf := buffer.New("one\nTWO\nthree\n")
	ds := diff.New(oldBuf, newBuf, nil)
	ds.SetEditable(true, true)

	if len(ds.Hunks()) != 1 {
		t.Fatalf("hunks = %d, want 1", len(ds.Hunks()))
	}

	// Revert hunk 0 -> New should match Old again!
	if !ds.RevertHunk(0) {
		t.Fatal("RevertHunk failed")
	}
	if newBuf.String() != oldBuf.String() {
		t.Fatalf("after revert: new=%q, old=%q", newBuf.String(), oldBuf.String())
	}
	if len(ds.Hunks()) != 0 {
		t.Fatalf("hunks after revert = %d, want 0", len(ds.Hunks()))
	}

	// Undo revert -> hunk comes back, then AcceptHunk updates Old!
	newBuf.Undo()
	if len(ds.Hunks()) != 1 {
		t.Fatalf("hunks after undo = %d, want 1", len(ds.Hunks()))
	}
	if !ds.AcceptHunk(0) {
		t.Fatal("AcceptHunk failed")
	}
	if oldBuf.String() != newBuf.String() {
		t.Fatalf("after accept: old=%q, new=%q", oldBuf.String(), newBuf.String())
	}
	if len(ds.Hunks()) != 0 {
		t.Fatalf("hunks after accept = %d, want 0", len(ds.Hunks()))
	}
}

func TestDiffStateReviewBlocksAndNavigation(t *testing.T) {
	t.Parallel()

	oldBuf := buffer.New("a\nb\nc\nd\ne\nf\ng\nh\n")
	newBuf := buffer.New("a\nB\nc\nd\ne\nf\nG\nh\n")
	ds := diff.New(oldBuf, newBuf, nil)
	ds.SetExpandUnchanged(true)
	ds.SetBlocks([]diff.ReviewBlock{
		{ID: "c1", Side: diff.SideNew, Line: 1, Height: 48, Data: "Looks good?"},
	})

	rows := ds.Rows()
	foundBlock := false
	for _, r := range rows {
		if r.Kind == diff.RowBlock && r.Block != nil && r.Block.ID == "c1" {
			foundBlock = true
		}
	}
	if !foundBlock {
		t.Fatal("expected ReviewBlock row to be interleaved")
	}

	first := ds.NextHunkRow(-1)
	second := ds.NextHunkRow(first)
	wrap := ds.NextHunkRow(second)
	if first < 0 || second <= first || wrap != first {
		t.Fatalf("NextHunkRow sequence invalid: first=%d second=%d wrap=%d", first, second, wrap)
	}
	back := ds.PrevHunkRow(second)
	if back != first {
		t.Fatalf("PrevHunkRow(%d) = %d, want %d", second, back, first)
	}
}

func TestGutterDiff(t *testing.T) {
	t.Parallel()

	base := buffer.New("line0\nline1\nline2\nline3\n")
	cur := buffer.New("line0\nLINE1\nline2\ninserted\n")
	gd := diff.NewGutterDiff(base, cur)
	marks := gd.GutterMarks()
	if len(marks) == 0 {
		t.Fatal("expected gutter marks")
	}
	foundMod := false
	for _, m := range marks {
		if m.Line == 1 && m.Role == model.RoleModified && m.Kind == model.GutterMarkBar {
			foundMod = true
		}
	}
	if !foundMod {
		t.Fatalf("expected modified bar on line 1, got %+v", marks)
	}
}

func BenchmarkDiffLines5000(b *testing.B) {
	oldLines := make([]string, 5000)
	newLines := make([]string, 5000)
	for i := 0; i < 5000; i++ {
		s := fmt.Sprintf("func line_%05d(x int) int { return x + %d }", i, i)
		oldLines[i] = s
		if i%250 == 0 {
			newLines[i] = s + " // changed"
		} else {
			newLines[i] = s
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h := diff.DiffLines(oldLines, newLines, diff.Options{})
		if len(h) != 20 {
			b.Fatalf("hunks = %d", len(h))
		}
	}
}

func TestDiffCharsInlineModeAndFormatRoundTrip(t *testing.T) {
	t.Parallel()

	oldSpans, newSpans := diff.DiffChars("foobar", "foobaz")
	if len(oldSpans) != 1 || "foobar"[oldSpans[0].Start:oldSpans[0].End] != "r" {
		t.Fatalf("oldSpans = %+v", oldSpans)
	}
	if len(newSpans) != 1 || "foobaz"[newSpans[0].Start:newSpans[0].End] != "z" {
		t.Fatalf("newSpans = %+v", newSpans)
	}

	oldLines := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	newLines := []string{"a", "B", "c", "d", "e", "f", "g", "h", "I", "j"}
	raw := diff.FormatUnifiedDiff("demo.txt", "demo.txt", oldLines, newLines, 1)
	patches := diff.ParseUnifiedDiff(raw)
	if len(patches) != 1 || len(patches[0].Hunks) != 2 {
		t.Fatalf("round-trip parsed patches = %+v\nraw:\n%s", patches, raw)
	}

	ds := diff.New(buffer.New(strings.Join(oldLines, "\n")), buffer.New(strings.Join(newLines, "\n")), nil)
	ds.SetInlineMode(diff.InlineNone)
	for _, r := range ds.Rows() {
		if len(r.OldSpans) > 0 || len(r.NewSpans) > 0 {
			t.Fatalf("expected no inline spans under InlineNone, got %+v", r)
		}
	}
	ds.SetInlineMode(diff.InlineChar)
	if marks := ds.ScrollMarks(); len(marks) != 2 {
		t.Fatalf("ScrollMarks = %d, want 2", len(marks))
	}
	hunk0Patch := ds.FormatHunkPatch("demo.txt", "demo.txt", 0)
	hp := diff.ParseUnifiedDiff(hunk0Patch)
	if len(hp) != 1 || len(hp[0].Hunks) != 1 {
		t.Fatalf("FormatHunkPatch failed round-trip:\n%s", hunk0Patch)
	}
}

func TestDiffStateRevertAndAcceptEOFNewlineMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		old  string
		new  string
	}{
		{"eof_insert_unterminated", "a", "a\nb"},
		{"eof_insert_multi_unterminated", "a", "a\nb\nc"},
		{"eof_insert_trailing_nl_from_unterminated", "a", "a\nb\n"},
		{"eof_insert_only_trailing_nl", "a", "a\n"},
		{"eof_insert_terminated", "a\n", "a\nb\n"},
		{"eof_insert_drop_trailing_nl", "a\n", "a\nb"},
		{"eof_delete_unterminated", "a\nb", "a"},
		{"eof_delete_multi_unterminated", "a\nb\nc", "a"},
		{"eof_delete_trailing_nl_to_unterminated", "a\nb\n", "a"},
		{"eof_delete_only_trailing_nl", "a\n", "a"},
		{"eof_delete_terminated", "a\nb\n", "a\n"},
		{"eof_modify_add_trailing_nl", "a\nb", "a\nB\n"},
		{"eof_modify_drop_trailing_nl", "a\nb\n", "a\nB"},
		{"empty_to_unterminated", "", "a"},
		{"empty_to_terminated", "", "a\n"},
		{"unterminated_to_empty", "a", ""},
		{"terminated_to_empty", "a\n", ""},
		{"top_insert_unterminated", "b", "a\nb"},
		{"top_delete_unterminated", "a\nb", "b"},
		{"multi_hunk_with_eof_unterminated", "a\nb\nc", "A\nb\nc\nd"},
		{"multi_hunk_with_eof_delete", "a\nb\nc\nd", "A\nb\nc"},
	}

	for _, tc := range cases {
		t.Run("revert/"+tc.name, func(t *testing.T) {
			t.Parallel()
			oldBuf := buffer.New(tc.old)
			newBuf := buffer.New(tc.new)
			ds := diff.New(oldBuf, newBuf, nil)
			ds.SetEditable(true, true)
			for guard := 0; len(ds.Hunks()) > 0 && guard < 16; guard++ {
				if !ds.RevertHunk(0) {
					t.Fatalf("RevertHunk(0) returned false with %d hunks remaining", len(ds.Hunks()))
				}
			}
			if got := newBuf.String(); got != tc.old {
				t.Fatalf("RevertHunk(%q -> %q): got %q, want %q", tc.old, tc.new, got, tc.old)
			}
			if len(ds.Hunks()) != 0 {
				t.Fatalf("expected 0 hunks after reverting all, got %+v", ds.Hunks())
			}
		})
		t.Run("accept/"+tc.name, func(t *testing.T) {
			t.Parallel()
			oldBuf := buffer.New(tc.old)
			newBuf := buffer.New(tc.new)
			ds := diff.New(oldBuf, newBuf, nil)
			ds.SetEditable(true, true)
			for guard := 0; len(ds.Hunks()) > 0 && guard < 16; guard++ {
				if !ds.AcceptHunk(0) {
					t.Fatalf("AcceptHunk(0) returned false with %d hunks remaining", len(ds.Hunks()))
				}
			}
			if got := oldBuf.String(); got != tc.new {
				t.Fatalf("AcceptHunk(%q -> %q): got %q, want %q", tc.old, tc.new, got, tc.new)
			}
			if len(ds.Hunks()) != 0 {
				t.Fatalf("expected 0 hunks after accepting all, got %+v", ds.Hunks())
			}
		})
	}
}

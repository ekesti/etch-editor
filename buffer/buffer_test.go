package buffer

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
)

func TestRopeCoordsASCIIAndEmojiUTF16(t *testing.T) {
	t.Parallel()
	// Mix ASCII, 2-byte UTF-8 (é), 3-byte CJK (中), and 4-byte emoji (🚀 = 2 UTF-16 units).
	src := "ab\ncd🚀ef\n中文é"
	b := New(src)
	s := b.Snapshot()

	if s.Len() != len(src) {
		t.Fatalf("Len = %d, want %d", s.Len(), len(src))
	}
	if s.LineCount() != 3 {
		t.Fatalf("LineCount = %d, want 3", s.LineCount())
	}
	if got := s.Line(0); got != "ab" {
		t.Fatalf("Line(0) = %q, want %q", got, "ab")
	}
	if got := s.Line(1); got != "cd🚀ef" {
		t.Fatalf("Line(1) = %q, want %q", got, "cd🚀ef")
	}
	if got := s.Line(2); got != "中文é" {
		t.Fatalf("Line(2) = %q, want %q", got, "中文é")
	}

	// Verify UTF-16 & rune conversions at every valid rune boundary.
	u16Expected := 0
	runeExpected := 0
	for byteOff, r := range src {
		if got := s.ByteToUTF16(byteOff); got != u16Expected {
			t.Fatalf("ByteToUTF16(%d) = %d, want %d", byteOff, got, u16Expected)
		}
		if got := s.UTF16ToByte(u16Expected); got != byteOff {
			t.Fatalf("UTF16ToByte(%d) = %d, want %d", u16Expected, got, byteOff)
		}
		if got := s.ByteToRune(byteOff); got != runeExpected {
			t.Fatalf("ByteToRune(%d) = %d, want %d", byteOff, got, runeExpected)
		}
		if got := s.RuneToByte(runeExpected); got != byteOff {
			t.Fatalf("RuneToByte(%d) = %d, want %d", runeExpected, got, byteOff)
		}
		pos := s.ByteToPos(byteOff)
		if back := s.PosToByte(pos); back != byteOff {
			t.Fatalf("PosToByte(ByteToPos(%d)=%+v) = %d", byteOff, pos, back)
		}
		u16Expected += len(utf16.Encode([]rune{r}))
		runeExpected++
	}
	if s.UTF16Len() != u16Expected {
		t.Fatalf("UTF16Len = %d, want %d", s.UTF16Len(), u16Expected)
	}

	// LSP PosToUTF16 / UTF16ToPos across surrogate pair 🚀 on line 1 ("cd🚀ef").
	ln, colU16 := s.PosToUTF16(Pos{Line: 1, Col: len("cd🚀")})
	if ln != 1 || colU16 != 4 { // 'c'(1)+'d'(1)+'🚀'(2) = 4
		t.Fatalf("PosToUTF16 after emoji = (%d,%d), want (1,4)", ln, colU16)
	}
	if back := s.UTF16ToPos(1, 4); back != (Pos{Line: 1, Col: len("cd🚀")}) {
		t.Fatalf("UTF16ToPos(1,4) = %+v, want {1 %d}", back, len("cd🚀"))
	}
}

func TestLineEndingsPreservedAndSetLineEndingUndo(t *testing.T) {
	t.Parallel()
	mixed := "first\r\nsecond\nthird\rfourth\r\n"
	b := New(mixed)
	s := b.Snapshot()

	if s.String() != "first\nsecond\nthird\nfourth\n" {
		t.Fatalf("normalized = %q", s.String())
	}
	if s.LineEnding() != CRLF {
		t.Fatalf("dominant ending = %v, want CRLF", s.LineEnding())
	}
	var out bytes.Buffer
	if _, err := s.WriteTo(&out); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if out.String() != mixed {
		t.Fatalf("WriteTo = %q, want %q", out.String(), mixed)
	}

	// Edit line 1 (insert a newline) and verify original endings on untouched lines stay intact.
	b.Edit(Edit{Start: len("first\n"), End: len("first\n"), Text: "inserted\n"})
	if got := b.Snapshot().RawString(); got != "first\r\ninserted\r\nsecond\nthird\rfourth\r\n" {
		t.Fatalf("after insert RawString = %q", got)
	}
	b.Undo()
	if got := b.Snapshot().RawString(); got != mixed {
		t.Fatalf("after Undo RawString = %q, want %q", got, mixed)
	}

	// Convert all endings to LF, then Undo back to mixed.
	b.SetLineEnding(LF)
	if got := b.Snapshot().RawString(); got != "first\nsecond\nthird\nfourth\n" {
		t.Fatalf("after SetLineEnding(LF) = %q", got)
	}
	if !b.IsDirty() {
		t.Fatal("expected IsDirty=true after SetLineEnding")
	}
	b.Undo()
	if got := b.Snapshot().RawString(); got != mixed {
		t.Fatalf("after Undo SetLineEnding = %q, want %q", got, mixed)
	}
	if b.IsDirty() {
		t.Fatal("expected IsDirty=false after undoing back to initial state")
	}
}

func TestMultiEditTransactUndoRedoAndCoalescing(t *testing.T) {
	t.Parallel()
	b := New("hello world")
	now := time.Unix(1000, 0)
	b.nowFn = func() time.Time { return now }

	// Rapid single-char typing coalesces into 1 undo step.
	b.EditWithSelections([]Edit{{Start: 11, End: 11, Text: "!"}}, []Range{{Start: 11, End: 11}}, []Range{{Start: 12, End: 12}})
	now = now.Add(50 * time.Millisecond)
	b.EditWithSelections([]Edit{{Start: 12, End: 12, Text: "?"}}, []Range{{Start: 12, End: 12}}, []Range{{Start: 13, End: 13}})
	if b.String() != "hello world!?" {
		t.Fatalf("after typing = %q", b.String())
	}
	ok, sels := b.Undo()
	if !ok || b.String() != "hello world" {
		t.Fatalf("after coalesced Undo: ok=%v str=%q", ok, b.String())
	}
	if len(sels) != 1 || sels[0] != (Range{Start: 11, End: 11}) {
		t.Fatalf("undo selections = %v, want [{11 11}]", sels)
	}
	ok, sels = b.Redo()
	if !ok || b.String() != "hello world!?" {
		t.Fatalf("after Redo: ok=%v str=%q", ok, b.String())
	}
	if len(sels) != 1 || sels[0] != (Range{Start: 13, End: 13}) {
		t.Fatalf("redo selections = %v, want [{13 13}]", sels)
	}

	// Named multi-edit transaction.
	b.Transact("Replace both words", func() {
		b.Edit(
			Edit{Start: 6, End: 11, Text: "etch"},
			Edit{Start: 0, End: 5, Text: "hi"},
		)
	})
	if b.UndoName() != "Replace both words" {
		t.Fatalf("UndoName = %q", b.UndoName())
	}
	if b.String() != "hi etch!?" {
		t.Fatalf("after multi-edit = %q", b.String())
	}
	b.Undo()
	if b.String() != "hello world!?" {
		t.Fatalf("after undo multi-edit = %q", b.String())
	}
}

func TestEditRemoteRebasesUndoHistory(t *testing.T) {
	t.Parallel()
	b := New("color: #112233;\nval := 1")
	b.BreakUndoCoalesce()
	// User edits "1" -> "42" at the end of line 1.
	valOff := strings.Index(b.String(), "1")
	valOff = strings.LastIndex(b.String(), "1")
	b.Edit(Edit{Start: valOff, End: valOff + 1, Text: "42"})
	if b.String() != "color: #112233;\nval := 42" {
		t.Fatalf("after user edit = %q", b.String())
	}

	// Live color picker scrubs "#112233" -> "rgba(17,34,51,1)" via EditRemote (shifts length +9!).
	hexStart := strings.Index(b.String(), "#112233")
	b.EditRemote(Edit{Start: hexStart, End: hexStart + len("#112233"), Text: "rgba(17,34,51,1)"})
	if b.String() != "color: rgba(17,34,51,1);\nval := 42" {
		t.Fatalf("after EditRemote = %q", b.String())
	}

	// Undoing the user's edit still reverts ONLY "42" -> "1", leaving the remote edit intact!
	b.Undo()
	if got := b.String(); got != "color: rgba(17,34,51,1);\nval := 1" {
		t.Fatalf("after Undo post-EditRemote = %q", got)
	}
}

func TestSnapshotImmutabilityAndConcurrentReaders(t *testing.T) {
	t.Parallel()
	var sb strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&sb, "line %04d: the quick brown fox jumps over the lazy dog\n", i)
	}
	b := New(sb.String())
	snap0 := b.Snapshot()
	want0 := snap0.String()

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 100 {
				s := b.Snapshot()
				_ = s.Line(i % s.LineCount())
				_ = s.ByteToUTF16(s.Len() / 2)
				if snap0.Line(500) != "line 0500: the quick brown fox jumps over the lazy dog" {
					t.Errorf("goroutine %d saw mutated snap0", id)
				}
			}
		}(g)
	}

	for i := range 50 {
		b.Edit(Edit{Start: i * 10, End: i*10 + 4, Text: "EDIT"})
	}
	wg.Wait()

	if snap0.String() != want0 {
		t.Fatal("snap0 was mutated by subsequent buffer edits")
	}
}

func TestDetectIndentAndChangesSince(t *testing.T) {
	t.Parallel()
	tabDoc := New("func main() {\n\tfmt.Println()\n\tif true {\n\t\treturn\n\t}\n}\n")
	if tabs, _ := tabDoc.Snapshot().DetectIndent(4); !tabs {
		t.Fatal("expected tabs=true for Go code")
	}
	sp2Doc := New("function f() {\n  const x = 1;\n  if (x) {\n    return x;\n  }\n}\n")
	if tabs, sz := sp2Doc.Snapshot().DetectIndent(4); tabs || sz != 2 {
		t.Fatalf("DetectIndent 2-space = (%v, %d), want (false, 2)", tabs, sz)
	}

	v0 := tabDoc.Version()
	tabDoc.Edit(Edit{Start: 0, End: 4, Text: "FUNCTION"})
	changes, ok := tabDoc.ChangesSince(v0)
	if !ok || len(changes) != 1 {
		t.Fatalf("ChangesSince = (%v, %v), want 1 change", changes, ok)
	}
	if got := TranslateOffset(10, changes, true); got != 14 {
		t.Fatalf("TranslateOffset(10) = %d, want 14", got)
	}
}

func TestRopeMatchesStringOracle(t *testing.T) {
	t.Parallel()
	rng := uint64(0x9e3779b97f4a7c15)
	nextRand := func() uint64 {
		rng ^= rng >> 12
		rng ^= rng << 25
		rng ^= rng >> 27
		return rng * 2685821657736338717
	}
	alphabet := []string{"a", "b", " ", "\n", "é", "中", "🚀", "hello\nworld\n", strings.Repeat("x", 300)}

	oracle := strings.Repeat("seed line 0123456789\n", 120)
	b := New(oracle)
	b.SetCoalesceWindow(0)

	var undoStack []string
	var redoStack []string

	for step := range 400 {
		op := nextRand() % 10
		switch {
		case op < 7:
			// Random edit at valid UTF-8 boundaries.
			starts := make([]int, 0, 16)
			for i := range oracle {
				starts = append(starts, i)
			}
			starts = append(starts, len(oracle))
			i0 := int(nextRand() % uint64(len(starts)))
			i1 := int(nextRand() % uint64(len(starts)))
			if i0 > i1 {
				i0, i1 = i1, i0
			}
			s, e := starts[i0], starts[i1]
			ins := alphabet[nextRand()%uint64(len(alphabet))]
			undoStack = append(undoStack, oracle)
			redoStack = redoStack[:0]
			oracle = oracle[:s] + ins + oracle[e:]
			b.Edit(Edit{Start: s, End: e, Text: ins})
		case op < 9 && len(undoStack) > 0:
			redoStack = append(redoStack, oracle)
			oracle = undoStack[len(undoStack)-1]
			undoStack = undoStack[:len(undoStack)-1]
			ok, _ := b.Undo()
			if !ok {
				t.Fatalf("step %d: expected Undo=true", step)
			}
		case len(redoStack) > 0:
			undoStack = append(undoStack, oracle)
			oracle = redoStack[len(redoStack)-1]
			redoStack = redoStack[:len(redoStack)-1]
			ok, _ := b.Redo()
			if !ok {
				t.Fatalf("step %d: expected Redo=true", step)
			}
		}

		snap := b.Snapshot()
		if snap.String() != oracle {
			t.Fatalf("step %d: mismatch len got=%d want=%d", step, snap.Len(), len(oracle))
		}
		wantLines := strings.Count(oracle, "\n") + 1
		if snap.LineCount() != wantLines {
			t.Fatalf("step %d: LineCount got=%d want=%d", step, snap.LineCount(), wantLines)
		}
		// Spot-check random line & UTF-16 round-trip.
		ln := int(nextRand() % uint64(wantLines))
		oracleLines := strings.Split(oracle, "\n")
		if got := snap.Line(ln); got != oracleLines[ln] {
			t.Fatalf("step %d: Line(%d) got=%q want=%q", step, ln, got, oracleLines[ln])
		}
		if snap.Len() > 0 {
			off := snap.ClampUTF8(int(nextRand() % uint64(snap.Len()+1)))
			u16 := snap.ByteToUTF16(off)
			if back := snap.UTF16ToByte(u16); back != off {
				t.Fatalf("step %d: UTF16 roundtrip off=%d u16=%d back=%d", step, off, u16, back)
			}
		}
	}
}

func BenchmarkLargeBuffer100KLinesEditAndSnapshot(b *testing.B) {
	var sb strings.Builder
	for i := range 100_000 {
		fmt.Fprintf(&sb, "line %06d: func example(x int) int { return x + 1 }\n", i)
	}
	buf := New(sb.String())
	mid := buf.Len() / 2
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		buf.Edit(Edit{Start: mid, End: mid, Text: "x"})
		s := buf.Snapshot()
		_ = s.Line(50_000)
		buf.Edit(Edit{Start: mid, End: mid + 1, Text: ""})
	}
}

func TestBufferConvenienceAndUndoToSavedClearsModified(t *testing.T) {
	t.Parallel()

	b := New("hello\nworld\n")
	if b.Modified() {
		t.Fatal("fresh buffer should not be modified")
	}
	if string(b.Bytes()) != "hello\nworld\n" {
		t.Fatalf("Bytes = %q", string(b.Bytes()))
	}
	if got := b.Slice(6, 11); got != "world" {
		t.Fatalf("Slice(6,11) = %q, want world", got)
	}
	if off := b.Offset(Pos{Line: 1, Col: 2}); off != 8 {
		t.Fatalf("Offset(1,2) = %d, want 8", off)
	}
	if pos := b.Pos(8); pos != (Pos{Line: 1, Col: 2}) {
		t.Fatalf("Pos(8) = %+v, want {1,2}", pos)
	}

	b.Edit(Edit{Start: 5, End: 5, Text: "!"})
	if !b.Modified() {
		t.Fatal("expected Modified() == true after edit")
	}
	b.Undo()
	if b.Modified() {
		t.Fatal("expected Modified() == false after undoing back to saved state")
	}

	b.Edit(Edit{Start: 0, End: 5, Text: "HELLO"})
	b.MarkSaved()
	if b.Modified() {
		t.Fatal("expected Modified() == false right after MarkSaved")
	}
	b.Undo()
	if !b.Modified() {
		t.Fatal("expected Modified() == true when undoing past saved state")
	}
	b.Redo()
	if b.Modified() {
		t.Fatal("expected Modified() == false when redoing back to saved state")
	}
}

func TestMultiCursorUndoCoalescing(t *testing.T) {
	t.Parallel()

	// 1. Linked multi-cursor replacement of UTF-8 selections followed by typing
	// must coalesce into a single atomic Undo/Redo transaction.
	orig := "a名字b名字c名字d"
	b := New(orig)
	now := time.Unix(2000, 0)
	b.nowFn = func() time.Time { return now }

	s0 := strings.Index(orig, "名字")
	s1 := s0 + len("名字") + 1
	s2 := s1 + len("名字") + 1
	l := len("名字")
	before := []Range{{s0, s0 + l}, {s1, s1 + l}, {s2, s2 + l}}
	word := "renamed"
	cur := before
	for idx, r := range word {
		ch := string(r)
		edits := make([]Edit, len(cur))
		next := make([]Range, len(cur))
		delta := 0
		for i, sel := range cur {
			edits[i] = Edit{Start: sel.Start, End: sel.End, Text: ch}
			pos := sel.Start + delta + len(ch)
			next[i] = Range{Start: pos, End: pos}
			delta += len(ch) - (sel.End - sel.Start)
		}
		if idx > 0 {
			now = now.Add(40 * time.Millisecond)
		}
		b.EditWithSelections(edits, cur, next)
		cur = next
	}
	want := "arenamedbrenamedcrenamedd"
	if got := b.String(); got != want {
		t.Fatalf("after linked typing = %q, want %q", got, want)
	}
	ok, sels := b.Undo()
	if !ok || b.String() != orig {
		t.Fatalf("single Undo after linked typing: ok=%v got=%q want=%q", ok, b.String(), orig)
	}
	if len(sels) != 3 || sels[0] != before[0] || sels[1] != before[1] || sels[2] != before[2] {
		t.Fatalf("Undo selections = %v, want %v", sels, before)
	}
	ok, sels = b.Redo()
	if !ok || b.String() != want {
		t.Fatalf("single Redo after linked typing: ok=%v got=%q want=%q", ok, b.String(), want)
	}
	if len(sels) != 3 || sels[0] != cur[0] || sels[1] != cur[1] || sels[2] != cur[2] {
		t.Fatalf("Redo selections = %v, want %v", sels, cur)
	}

	// 2. Contiguous multi-cursor backspaces coalesce into a single Undo/Redo step.
	now = now.Add(time.Second) // break coalesce window
	for step := range 3 {
		edits := make([]Edit, len(cur))
		next := make([]Range, len(cur))
		delta := 0
		for i, sel := range cur {
			edits[i] = Edit{Start: sel.Start - 1, End: sel.Start}
			pos := sel.Start - 1 + delta
			next[i] = Range{Start: pos, End: pos}
			delta--
		}
		if step > 0 {
			now = now.Add(40 * time.Millisecond)
		}
		b.EditWithSelections(edits, cur, next)
		cur = next
	}
	wantAfterBS := "arenabrenacrenad"
	if got := b.String(); got != wantAfterBS {
		t.Fatalf("after multi-cursor backspace = %q, want %q", got, wantAfterBS)
	}
	if ok, _ := b.Undo(); !ok || b.String() != want {
		t.Fatalf("single Undo of coalesced backspaces: ok=%v got=%q want=%q", ok, b.String(), want)
	}
	if ok, _ := b.Redo(); !ok || b.String() != wantAfterBS {
		t.Fatalf("single Redo of coalesced backspaces: ok=%v got=%q want=%q", ok, b.String(), wantAfterBS)
	}
}

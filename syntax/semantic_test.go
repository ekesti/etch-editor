package syntax_test

import (
	"testing"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/limn"
)

func TestMergeTokensSemanticOverlay(t *testing.T) {
	t.Parallel()

	// Line: "x := foo(bar)" (len 13)
	base := []syntax.Token{
		{Start: 0, End: 1, Kind: limn.Variable},
		{Start: 1, End: 5, Kind: limn.Operator},
		{Start: 5, End: 8, Kind: limn.Func},
		{Start: 8, End: 9, Kind: limn.Punctuation},
		{Start: 9, End: 12, Kind: limn.Variable},
		{Start: 12, End: 13, Kind: limn.Punctuation},
	}
	overlay := []syntax.SemanticToken{
		{Start: 5, End: 8, Kind: limn.Type},      // override "foo" -> Type
		{Start: 9, End: 12, Kind: limn.Constant}, // override "bar" -> Constant
	}
	merged := syntax.MergeTokens(base, overlay, 13, nil)

	want := []syntax.Token{
		{Start: 0, End: 1, Kind: limn.Variable},
		{Start: 1, End: 5, Kind: limn.Operator},
		{Start: 5, End: 8, Kind: limn.Type},
		{Start: 8, End: 9, Kind: limn.Punctuation},
		{Start: 9, End: 12, Kind: limn.Constant},
		{Start: 12, End: 13, Kind: limn.Punctuation},
	}
	if len(merged) != len(want) {
		t.Fatalf("merged = %+v, want %+v", merged, want)
	}
	for i := range want {
		if merged[i] != want[i] {
			t.Fatalf("merged[%d] = %+v, want %+v", i, merged[i], want[i])
		}
	}
}

func TestBracketSelectorExpansion(t *testing.T) {
	t.Parallel()

	src := "func f() { return fmt.Sprintf(\"hello world\") }\n"
	snap := buffer.New(src).Snapshot()
	sel := syntax.BracketSelector{}

	caret := buffer.Range{Start: 38, End: 38}
	r1, ok := sel.Expand(snap, caret)
	if !ok || snap.Slice(r1.Start, r1.End) != "world" {
		t.Fatalf("step 1 = %q (%v), want %q", snap.Slice(r1.Start, r1.End), ok, "world")
	}
	r2, ok := sel.Expand(snap, r1)
	if !ok || snap.Slice(r2.Start, r2.End) != "hello world" {
		t.Fatalf("step 2 = %q (%v), want %q", snap.Slice(r2.Start, r2.End), ok, "hello world")
	}
	r3, ok := sel.Expand(snap, r2)
	if !ok || snap.Slice(r3.Start, r3.End) != `"hello world"` {
		t.Fatalf("step 3 = %q (%v), want %q", snap.Slice(r3.Start, r3.End), ok, `"hello world"`)
	}
	r4, ok := sel.Expand(snap, r3)
	if !ok || snap.Slice(r4.Start, r4.End) != `("hello world")` {
		t.Fatalf("step 4 = %q (%v), want %q", snap.Slice(r4.Start, r4.End), ok, `("hello world")`)
	}
}

func TestHighlighterFuncAdapter(t *testing.T) {
	t.Parallel()

	hf := syntax.HighlighterFunc(func(snap buffer.Snapshot, line int, dst []syntax.Token) []syntax.Token {
		return append(dst, syntax.Token{Start: 0, End: uint32(len(snap.Line(line))), Kind: limn.Comment})
	})
	snap := buffer.New("abc").Snapshot()
	toks := hf.LineTokens(snap, 0, nil)
	if len(toks) != 1 || toks[0].Kind != limn.Comment || toks[0].Start != 0 || toks[0].End != 3 {
		t.Fatalf("HighlighterFunc = %+v", toks)
	}
}

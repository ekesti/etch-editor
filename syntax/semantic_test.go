package syntax_test

import (
	"testing"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
)

func TestMergeTokensSemanticOverlay(t *testing.T) {
	t.Parallel()

	// Line: "x := foo(bar)" (len 13)
	base := []syntax.Token{
		{End: 1, Kind: syntax.TokenVariable},
		{End: 5, Kind: syntax.TokenOperator},
		{End: 8, Kind: syntax.TokenFunction},
		{End: 9, Kind: syntax.TokenPunctuation},
		{End: 12, Kind: syntax.TokenVariable},
		{End: 13, Kind: syntax.TokenPunctuation},
	}
	overlay := []syntax.SemanticToken{
		{Start: 5, End: 8, Kind: syntax.TokenType},      // override "foo" -> Type
		{Start: 9, End: 12, Kind: syntax.TokenConstant}, // override "bar" -> Constant
	}
	merged := syntax.MergeTokens(base, overlay, 13, nil)

	want := []syntax.Token{
		{End: 1, Kind: syntax.TokenVariable},
		{End: 5, Kind: syntax.TokenOperator},
		{End: 8, Kind: syntax.TokenType},
		{End: 9, Kind: syntax.TokenPunctuation},
		{End: 12, Kind: syntax.TokenConstant},
		{End: 13, Kind: syntax.TokenPunctuation},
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

	// Start inside "world"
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

func TestForTextAndHighlighterFunc(t *testing.T) {
	t.Parallel()

	if l := syntax.ForText("#!/usr/bin/env python3\nprint(1)\n"); l.Name != "python" {
		t.Fatalf("ForText(python shebang) = %q, want python", l.Name)
	}
	if l := syntax.ForText("#!/bin/bash\necho hi\n"); l.Name != "shell" {
		t.Fatalf("ForText(bash shebang) = %q, want shell", l.Name)
	}
	if l := syntax.ForPath("main.rs"); l.Name != "rust" {
		t.Fatalf("ForPath(main.rs) = %q, want rust", l.Name)
	}
	if l := syntax.ForPath("styles.css"); l.Name != "css" {
		t.Fatalf("ForPath(styles.css) = %q, want css", l.Name)
	}

	hf := syntax.HighlighterFunc(func(snap buffer.Snapshot, line int, dst []syntax.Token) []syntax.Token {
		return append(dst, syntax.Token{End: len(snap.Line(line)), Kind: syntax.TokenComment})
	})
	snap := buffer.New("abc").Snapshot()
	toks := hf.LineTokens(snap, 0, nil)
	if len(toks) != 1 || toks[0].Kind != syntax.TokenComment {
		t.Fatalf("HighlighterFunc = %+v", toks)
	}
}

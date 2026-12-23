package syntax

import (
	"strings"
	"testing"

	"ekesti.dev/etch-editor/buffer"
)

func TestGoHighlighterMultilineCommentAndIncrementalConvergence(t *testing.T) {
	t.Parallel()
	src := strings.Join([]string{
		"package main",
		"/* start comment",
		"still comment",
		"end comment */",
		`func hello() string { return "hi" }`,
	}, "\n")
	b := buffer.New(src)
	lang := ForPath("main.go")
	if lang.Name != "go" {
		t.Fatalf("ForPath(main.go) = %q, want go", lang.Name)
	}
	hl := lang.HighlighterInstance()
	hl.Sync(b.Snapshot(), nil)

	// Line 2 is inside block comment.
	toks2 := hl.LineTokens(b.Snapshot(), 2, nil)
	if len(toks2) != 1 || toks2[0].Kind != TokenComment {
		t.Fatalf("line 2 tokens = %+v, want single TokenComment", toks2)
	}
	// Line 4 starts with keyword "func".
	toks4 := hl.LineTokens(b.Snapshot(), 4, nil)
	if len(toks4) == 0 || toks4[0].Kind != TokenKeyword || toks4[0].End != 4 {
		t.Fatalf("line 4 first token = %+v, want TokenKeyword(end=4)", toks4)
	}

	// Close the block comment on line 1 -> line 2 should no longer be TokenComment!
	v0 := b.Version()
	endL1 := b.Snapshot().LineStart(2) - 1
	b.Edit(buffer.Edit{Start: endL1, End: endL1, Text: " */"})
	changes, ok := b.ChangesSince(v0)
	if !ok {
		t.Fatal("expected ChangesSince ok")
	}
	hl.Sync(b.Snapshot(), changes)
	toks2After := hl.LineTokens(b.Snapshot(), 2, nil)
	if len(toks2After) == 0 || toks2After[0].Kind == TokenComment {
		t.Fatalf("line 2 after closing block comment = %+v, should not be TokenComment", toks2After)
	}
}

func TestMatchBracketSkipsStringsAndComments(t *testing.T) {
	t.Parallel()
	src := "func f() {\n\ts := \"}\"\n\t// }\n\treturn\n}\n"
	b := buffer.New(src)
	snap := b.Snapshot()
	lang := GoLanguage()
	hl := lang.HighlighterInstance()
	hl.Sync(snap, nil)

	openIdx := strings.IndexByte(src, '{')
	wantCloseIdx := strings.LastIndexByte(src, '}')
	op, cl, ok := MatchBracket(snap, openIdx, lang.Brackets, func(ln int) []Token {
		return hl.LineTokens(snap, ln, nil)
	}, 100)
	if !ok {
		t.Fatal("expected bracket match")
	}
	if op.Start != openIdx || cl.Start != wantCloseIdx {
		t.Fatalf("matched (%d,%d), want (%d,%d)", op.Start, cl.Start, openIdx, wantCloseIdx)
	}
}

func TestBraceFolderDetectsRegionsImportsAndComments(t *testing.T) {
	t.Parallel()
	src := strings.Join([]string{
		"package main",
		"import (",
		`	"fmt"`,
		`	"os"`,
		")",
		"/* doc",
		"   line 2 */",
		"func main() {",
		"	fmt.Println(os.Args)",
		"}",
	}, "\n")
	snap := buffer.New(src).Snapshot()
	ranges := GoLanguage().Folder.FoldRanges(snap)
	if len(ranges) != 3 {
		t.Fatalf("FoldRanges = %+v, want 3 ranges", ranges)
	}
	if ranges[0] != (FoldRange{StartLine: 1, EndLine: 4, Kind: FoldImports}) {
		t.Fatalf("range[0] = %+v, want imports 1..4", ranges[0])
	}
	if ranges[1] != (FoldRange{StartLine: 5, EndLine: 6, Kind: FoldComment}) {
		t.Fatalf("range[1] = %+v, want comment 5..6", ranges[1])
	}
	if ranges[2] != (FoldRange{StartLine: 7, EndLine: 9, Kind: FoldRegion}) {
		t.Fatalf("range[2] = %+v, want region 7..9", ranges[2])
	}
}

func TestJSONAndMarkdownTokenizers(t *testing.T) {
	t.Parallel()
	jSnap := buffer.New(`{"key": 42, "ok": true}`).Snapshot()
	jHL := ForPath("config.json").HighlighterInstance()
	jHL.Sync(jSnap, nil)
	jToks := jHL.LineTokens(jSnap, 0, nil)
	foundProp, foundNum, foundConst := false, false, false
	for _, tk := range jToks {
		switch tk.Kind {
		case TokenProperty:
			foundProp = true
		case TokenNumber:
			foundNum = true
		case TokenConstant:
			foundConst = true
		}
	}
	if !foundProp || !foundNum || !foundConst {
		t.Fatalf("JSON tokens missing expected kinds: %+v", jToks)
	}

	mSnap := buffer.New("# Title\n```go\nx := 1\n```\nplain").Snapshot()
	mHL := ForPath("README.md").HighlighterInstance()
	mHL.Sync(mSnap, nil)
	if got := mHL.LineTokens(mSnap, 0, nil); len(got) != 1 || got[0].Kind != TokenHeading {
		t.Fatalf("md heading tokens = %+v", got)
	}
	if got := mHL.LineTokens(mSnap, 2, nil); len(got) != 1 || got[0].Kind != TokenCode {
		t.Fatalf("md fenced code tokens = %+v", got)
	}
}

package syntax_test

import (
	"fmt"
	"strings"
	"testing"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/limn"
)

func TestLimnHighlighterMultilineCommentEmbeddedAndEarlyConvergence(t *testing.T) {
	t.Parallel()

	// 1. Multi-line Go block comment + incremental edit convergence.
	src := "package main\n/* start\nmiddle\nend */\nfunc main() { return }\n"
	b := buffer.New(src)
	goLang := syntax.ForPath("main.go")
	if goLang.Name != "go" {
		t.Fatalf("ForPath(main.go) = %q, want go", goLang.Name)
	}
	h := goLang.HighlighterInstance()
	snap := b.Snapshot()
	h.Sync(snap, nil)

	toks := h.LineTokens(snap, 2, nil)
	if len(toks) == 0 || toks[0].Kind != limn.Comment {
		t.Fatalf("line 2 inside block comment = %+v, want Comment", toks)
	}
	funcToks := h.LineTokens(snap, 4, nil)
	foundKwd := false
	for _, tk := range funcToks {
		if tk.Kind == limn.Keyword && snap.Line(4)[tk.Start:tk.End] == "func" {
			foundKwd = true
		}
	}
	if !foundKwd {
		t.Fatalf("expected 'func' Keyword on line 4, got %+v", funcToks)
	}

	// Edit line 4 in place -> early convergence should keep line 2 intact and re-highlight line 4.
	v0 := b.Version()
	b.Edit(buffer.Edit{Start: snap.LineStart(4) + 14, End: snap.LineStart(4) + 20, Text: "x := 42"})
	changes, ok := b.ChangesSince(v0)
	if !ok {
		t.Fatal("ChangesSince failed")
	}
	snap2 := b.Snapshot()
	h.Sync(snap2, changes)

	toksAfter := h.LineTokens(snap2, 4, nil)
	foundNum := false
	for _, tk := range toksAfter {
		if tk.Kind == limn.Number && snap2.Line(4)[tk.Start:tk.End] == "42" {
			foundNum = true
		}
	}
	if !foundNum {
		t.Fatalf("expected Number '42' after incremental edit, got %+v", toksAfter)
	}

	// 2. Embedded HTML <script> JS highlighting via Limn's multi-language scanner!
	htmlSrc := "<html>\n<script>\nconst answer = 42;\n</script>\n</html>\n"
	hb := buffer.New(htmlSrc)
	htmlLang := syntax.ForPath("index.html")
	hh := htmlLang.HighlighterInstance()
	hsnap := hb.Snapshot()
	hh.Sync(hsnap, nil)
	jsLineToks := hh.LineTokens(hsnap, 2, nil)
	foundConst := false
	for _, tk := range jsLineToks {
		if tk.Kind == limn.Keyword && hsnap.Line(2)[tk.Start:tk.End] == "const" {
			foundConst = true
		}
	}
	if !foundConst {
		t.Fatalf("expected embedded JS Keyword 'const' inside HTML <script>, got %+v", jsLineToks)
	}
}

func TestLimnHighlighterDualBudgetSlidingWindow(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&sb, "func fn_%03d() int { return %d }\n", i, i)
	}
	b := buffer.New(sb.String())
	snap := b.Snapshot()

	goLang := syntax.Named("go")
	lh := syntax.NewLimnHighlighter(goLang.Grammar, goLang.Registry)
	lh.ExactLimit = 256 // force sliding-window mode on this ~9KB buffer
	lh.Sync(snap, nil)

	toks := lh.LineTokens(snap, 250, nil)
	foundFunc, foundNum := false, false
	line := snap.Line(250)
	for _, tk := range toks {
		if tk.Kind == limn.Keyword && line[tk.Start:tk.End] == "func" {
			foundFunc = true
		}
		if tk.Kind == limn.Number && line[tk.Start:tk.End] == "250" {
			foundNum = true
		}
	}
	if !foundFunc || !foundNum {
		t.Fatalf("sliding window line 250 missing tokens (func=%v num=%v): %+v", foundFunc, foundNum, toks)
	}
}

func TestMatchBracketSkipsStringsAndComments(t *testing.T) {
	t.Parallel()

	src := "func f() {\n\ts := \"}\"\n\t// }\n\treturn\n}\n"
	b := buffer.New(src)
	snap := b.Snapshot()
	goLang := syntax.Named("go")
	h := goLang.HighlighterInstance()
	h.Sync(snap, nil)

	openOff := strings.IndexByte(src, '{')
	closeOff := strings.LastIndexByte(src, '}')
	or, cr, ok := syntax.MatchBracket(snap, openOff, goLang.Brackets, func(line int) []syntax.Token {
		return h.LineTokens(snap, line, nil)
	}, 4096)
	if !ok || or.Start != openOff || cr.Start != closeOff {
		t.Fatalf("MatchBracket = (%+v, %+v, %v), want open=%d close=%d", or, cr, ok, openOff, closeOff)
	}
}

func TestBraceFolderDetectsRegionsImportsAndComments(t *testing.T) {
	t.Parallel()

	src := `package main

import "fmt"
import "os"

/* multi-line
   comment */
func main() {
	if true {
		fmt.Println(os.Args)
	}
}
`
	snap := buffer.New(src).Snapshot()
	ranges := syntax.BraceFolder{ImportPrefix: "import"}.FoldRanges(snap)
	var hasRegion, hasComment, hasImports bool
	for _, r := range ranges {
		switch r.Kind {
		case syntax.FoldRegion:
			hasRegion = true
		case syntax.FoldComment:
			hasComment = true
		case syntax.FoldImports:
			hasImports = true
		}
	}
	if !hasRegion || !hasComment || !hasImports {
		t.Fatalf("missing fold kinds: region=%v comment=%v imports=%v (%+v)", hasRegion, hasComment, hasImports, ranges)
	}
}

func TestLimn184LanguagesLookupAndDetection(t *testing.T) {
	t.Parallel()

	if n := len(syntax.Languages()); n < 150 {
		t.Fatalf("expected Limn's full 184-language catalog, got %d", n)
	}
	cases := map[string]string{
		"main.go":     "go",
		"lib.rs":      "rs",
		"app.tsx":     "tsx",
		"styles.css":  "css",
		"Dockerfile":  "docker",
		"Makefile":    "make",
		"config.yaml": "yaml",
		"schema.sql":  "sql",
		"hello.zig":   "zig",
		"page.svelte": "svelte",
	}
	for path, want := range cases {
		if got := syntax.ForPath(path).Name; got != want {
			t.Errorf("ForPath(%q) = %q, want %q", path, got, want)
		}
	}

	// Offline statistical/shebang detection via limn.DetectIn.
	if got := syntax.ForText("#!/usr/bin/env python3\ndef greet(x):\n    return x\n").Name; got != "py" {
		t.Fatalf("ForText(python) = %q, want py", got)
	}
}

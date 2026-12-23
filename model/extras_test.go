package model_test

import (
	"testing"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/limn"
)

func TestModelSemanticTokensOverlayAndStaleness(t *testing.T) {
	t.Parallel()

	buf := buffer.New("x := foo(bar)\n")
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("go"))

	ver := buf.Version()
	st.SetSemanticTokens(ver, map[int][]syntax.SemanticToken{
		0: {{Start: 5, End: 8, Kind: limn.Type}},
	})
	toks := st.LineTokens(st.Snapshot(), 0, nil)
	foundType := false
	for _, tk := range toks {
		if tk.Start == 5 && tk.End == 8 && tk.Kind == limn.Type {
			foundType = true
		}
	}
	if !foundType {
		t.Fatalf("expected semantic limn.Type at [5..8), got %+v", toks)
	}

	// Editing advances buffer version so stale semantic tokens cleanly fall back.
	buf.Edit(buffer.Edit{Start: 13, End: 13, Text: " // ok"})
	st.Sync()
	toksAfter := st.LineTokens(st.Snapshot(), 0, nil)
	for _, tk := range toksAfter {
		if tk.Start == 5 && tk.End == 8 && tk.Kind == limn.Type {
			t.Fatalf("stale semantic token should not apply after edit: %+v", toksAfter)
		}
	}
}

func TestModelSelectLargerSmallerAndCommandNamed(t *testing.T) {
	t.Parallel()

	buf := buffer.New("call(\"hello world\")\n")
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("go"))
	st.SetSelections(model.Caret(8)) // inside "hello"

	if !st.Run(model.CmdSelectLarger) {
		t.Fatal("CmdSelectLarger 1 failed")
	}
	if got := st.SelectedText(); got != "hello" {
		t.Fatalf("step 1 = %q, want hello", got)
	}
	if !st.Run(model.CmdSelectLarger) {
		t.Fatal("CmdSelectLarger 2 failed")
	}
	if got := st.SelectedText(); got != "hello world" {
		t.Fatalf("step 2 = %q, want hello world", got)
	}
	if !st.Run(model.CmdSelectSmaller) {
		t.Fatal("CmdSelectSmaller failed")
	}
	if got := st.SelectedText(); got != "hello" {
		t.Fatalf("after shrink = %q, want hello", got)
	}

	if cmd, ok := model.CommandNamed("selectLarger"); !ok || cmd != model.CmdSelectLarger {
		t.Fatalf("CommandNamed(selectLarger) = (%v, %v)", cmd, ok)
	}
	if cmd, ok := model.CommandNamed("toggleWordWrap"); !ok || cmd != model.CmdToggleWordWrap {
		t.Fatalf("CommandNamed(toggleWordWrap) = (%v, %v)", cmd, ok)
	}
	if st.Options.SoftWrap {
		t.Fatal("SoftWrap should start false")
	}
	st.Run(model.CmdToggleWordWrap)
	if !st.Options.SoftWrap {
		t.Fatal("SoftWrap should be true after CmdToggleWordWrap")
	}
}

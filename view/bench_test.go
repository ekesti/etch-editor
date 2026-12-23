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
	"ekesti.dev/etch/ui"
	"ekesti.dev/etch/ui/uitest"
)

func BenchmarkEditor100KLinesScrollFrame(b *testing.B) {
	var sb strings.Builder
	sb.Grow(100000 * 32)
	for i := 0; i < 100000; i++ {
		fmt.Fprintf(&sb, "func line_%06d(x int) int { return x + %d }\n", i, i)
	}
	buf := buffer.New(sb.String())
	st := model.NewState(buf)
	st.SetLanguage(syntax.Named("go"))

	var scroll ui.ScrollState
	tv, err := uitest.NewTestRoot(func(c *ui.Ctx) {
		ui.Box(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				Scroll:      &scroll,
				ShowMinimap: true,
			}).Fill()
		})
	}, uitest.TestRootOpts{
		Width:   960,
		Height:  640,
		Backend: uitest.BackendNoop,
	})
	if err != nil {
		b.Fatalf("NewTestRoot: %v", err)
	}
	defer tv.Close()
	tv.StepFrame(16 * time.Millisecond)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		scroll.ScrollTo(0, float32((i%5000)*20))
		tv.StepFrame(16 * time.Millisecond)
	}
}

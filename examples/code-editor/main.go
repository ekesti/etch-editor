package main

import (
	"fmt"
	"log"

	"ekesti.dev/etch"
	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/diff"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch-editor/view"
	"ekesti.dev/etch/ui"
	limntheme "ekesti.dev/limn/theme"
)

const sampleBase = `package main

import "fmt"

const accent = "#61AFEF"

func greet(name string) string {
	return fmt.Sprintf("Hello, %s!", name)
}

func main() {
	fmt.Println(greet("Etch"))
}
`

const sampleCurrent = `package main

import "fmt"

const accent = "#61AFEF"

func greet(name string) string {
	// Greet the user with syntax highlighting, inlays, and L1 caret motion.
	return fmt.Sprintf("Welcome to %s!", name)
}

func main() {
	msg := greet("Etch Editor")
	fmt.Println(msg)
}
`

func main() {
	etch.App.SetName("Etch Code Editor")

	baseBuf := buffer.New(sampleBase)
	curBuf := buffer.New(sampleCurrent)
	gutterDiff := diff.NewGutterDiff(baseBuf, curBuf)

	st := model.NewState(curBuf)
	st.SetLanguage(syntax.Named("go"))
	st.Options.WrapGuides = []int{80}
	st.Options.Whitespace = model.WhitespaceSelection
	st.GutterMarks = gutterDiff.GutterMarks()
	st.SetInlays([]model.Inlay{
		{Offset: len("package main\n\nimport \"fmt\"\n\nconst accent"), Text: ": string"},
	})
	st.SetReplacements([]model.Replacement{
		{Start: len("package main\n\nimport \"fmt\"\n\nconst accent = \""), End: len("package main\n\nimport \"fmt\"\n\nconst accent = \""), Width: 14, Key: "accent-swatch"},
	})
	st.TrailingTexts = []model.TrailingText{
		{Line: 7, Text: "you · just now", Role: model.RoleMuted},
	}
	curBuf.OnEdit(func(buffer.EditEvent) {
		st.GutterMarks = gutterDiff.GutterMarks()
	})

	var edCtrl view.EditorController
	var theme view.Theme
	if lt, ok := limntheme.ByName("tokyo-night"); ok {
		theme = view.ThemeFromLimn(lt)
	}
	rootView := ui.New(func(c *ui.Ctx) {
		ui.Col(c).Fill().Body(func() {
			view.Editor(c, st, view.EditorOpts{
				Theme:           theme,
				Controller:      &edCtrl,
				ShowMinimap:     true,
				StickyHeaders:   3,
				CaretGlide:      true,
				DefaultOverlays: true,
				RenderReplacement: func(c *ui.Ctx, _ model.Replacement) {
					ui.Box(c).Size(ui.Px(12), ui.Px(12)).Radius(3).Bg(ui.Hex(0x61AFEF))
				},
				RenderBlock: func(c *ui.Ctx, b model.Block) {
					ui.Box(c).Fill().PadXY(10, 4).Bg(ui.RGBA(0.2, 0.4, 0.8, 0.14)).Body(func() {
						ui.Text(c, fmt.Sprint(b.Data))
					})
				},
			}).Fill()
		})
	})

	etch.App.WhenReady(func() {
		if _, err := etch.NewWindow(etch.WindowOptions{
			Title:           "Etch Code Editor",
			Width:           960,
			Height:          640,
			BackgroundColor: "light-dark(#ffffff, #16181d)",
			Content:         rootView.Content(),
		}); err != nil {
			log.Fatal(err)
		}
	})
	log.Fatal(etch.App.Run())
}

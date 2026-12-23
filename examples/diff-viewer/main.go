package main

import (
	"fmt"
	"log"

	"ekesti.dev/etch"
	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/diff"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch-editor/view"
	"ekesti.dev/etch/ui"
)

const oldCode = `package server

import "time"

type Config struct {
	Host    string
	Port    int
	Timeout time.Duration
}

func DefaultConfig() Config {
	return Config{
		Host:    "127.0.0.1",
		Port:    8080,
		Timeout: 5 * time.Second,
	}
}
`

const newCode = `package server

import "time"

type Config struct {
	Host       string
	Port       int
	Timeout    time.Duration
	MaxRetries int
}

func DefaultConfig() Config {
	return Config{
		Host:       "0.0.0.0",
		Port:       9090,
		Timeout:    15 * time.Second,
		MaxRetries: 3,
	}
}
`

func main() {
	etch.App.SetName("Etch Diff Viewer")

	ds := diff.New(buffer.New(oldCode), buffer.New(newCode), syntax.Named("go"))
	ds.SetEditable(true, false)
	ds.SetBlocks([]diff.ReviewBlock{
		{
			ID:     "review-1",
			Side:   diff.SideNew,
			Line:   12,
			Height: 44,
			Data:   "Review note: binding 0.0.0.0 exposes the port on all interfaces.",
		},
	})

	var dc view.DiffController
	rootView := ui.New(func(c *ui.Ctx) {
		mode := ui.UseState(c, diff.ModeSplit)
		ui.Col(c).Fill().Body(func() {
			ui.Row(c).PadXY(12, 8).Gap(8).Cross(ui.AlignCenter).Body(func() {
				added, deleted := ds.Stats()
				ui.Text(c, fmt.Sprintf("server/config.go  +%d -%d", added, deleted))
				ui.Box(c).PadXY(8, 4).Radius(4).Bg(ui.RGBA(0.5, 0.5, 0.5, 0.16)).OnClick(func(*ui.InputEvent) {
					dc.PrevHunk()
				}).Body(func() {
					ui.Text(c, "Prev Hunk")
				})
				ui.Box(c).PadXY(8, 4).Radius(4).Bg(ui.RGBA(0.5, 0.5, 0.5, 0.16)).OnClick(func(*ui.InputEvent) {
					dc.NextHunk()
				}).Body(func() {
					ui.Text(c, "Next Hunk")
				})
				ui.Box(c).PadXY(8, 4).Radius(4).Bg(ui.RGBA(0.5, 0.5, 0.5, 0.16)).OnClick(func(*ui.InputEvent) {
					next := diff.ModeUnified
					if mode.Peek() == diff.ModeUnified {
						next = diff.ModeSplit
					}
					ds.SetMode(next)
					mode.Set(next)
				}).Body(func() {
					label := "Switch to Unified"
					if mode.Get(c) == diff.ModeUnified {
						label = "Switch to Split"
					}
					ui.Text(c, label)
				})
			})

			view.DiffView(c, ds, view.DiffViewOpts{
				Controller:       &dc,
				ShowHunkActions:  true,
				ShowGutterButton: true,
				RenderBlock: func(c *ui.Ctx, b diff.ReviewBlock) {
					ui.Box(c).Fill().PadXY(12, 8).Bg(ui.RGBA(0.38, 0.69, 0.94, 0.14)).Body(func() {
						ui.Text(c, fmt.Sprint(b.Data))
					})
				},
			}).Fill()
		})
	})

	etch.App.WhenReady(func() {
		if _, err := etch.NewWindow(etch.WindowOptions{
			Title:           "Etch Diff Viewer",
			Width:           1040,
			Height:          680,
			BackgroundColor: "light-dark(#ffffff, #16181d)",
			Content:         rootView.Content(),
		}); err != nil {
			log.Fatal(err)
		}
	})
	log.Fatal(etch.App.Run())
}

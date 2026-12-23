package view

import (
	"fmt"

	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch/ui"
)

// FindBarParts exposes headless state and actions for RenderFindBar.
type FindBarParts struct {
	State      *model.State
	Find       *model.FindState
	MatchIndex int // 1-based active match, or 0 if none
	MatchCount int
	Theme      *Theme
	SetQuery   func(string)
	SetReplace func(string)
	ToggleCase func()
	ToggleWord func()
	ToggleRe   func()
	Next       func()
	Prev       func()
	ReplaceOne func()
	ReplaceAll func()
	Close      func()
}

// GoToBarParts exposes headless state and actions for RenderGoToBar.
type GoToBarParts struct {
	State    *model.State
	Input    string
	Theme    *Theme
	SetInput func(string)
	Submit   func()
	Close    func()
}

// CompletionParts exposes headless state and actions for RenderCompletion.
type CompletionParts struct {
	State   *model.State
	Items   []model.CompletionItem
	Active  int
	AnchorX float32
	AnchorY float32
	Theme   *Theme
	Select  func(int)
	Accept  func(int)
	Dismiss func()
}

// HoverParts exposes headless state and actions for RenderHover.
type HoverParts struct {
	State   *model.State
	Content string
	Data    any
	AnchorX float32
	AnchorY float32
	Theme   *Theme
	Dismiss func()
}

// renderVisibleMountedWidgets mounts interactive Etch nodes ONLY for inter-line
// Blocks and inline Replacements currently inside the visible viewport + overscan.
func (ctrl *editorCtrl) renderVisibleMountedWidgets(c *ui.Ctx) {
	if ctrl.st == nil {
		return
	}
	blocks := ctrl.st.Blocks()
	reps := ctrl.st.Replacements()
	if (len(blocks) == 0 || ctrl.opts.RenderBlock == nil) && (len(reps) == 0 || ctrl.opts.RenderReplacement == nil) {
		return
	}

	_, sy := ctrl.scrollOffset()
	dm := ctrl.displayMap()
	first, last := dm.VisibleRows(max(sy-ctrl.lineH*4, 0), sy+max(ctrl.viewportH, 300)+ctrl.lineH*4)
	snap := ctrl.st.Snapshot()
	codeW := max(ctrl.viewportW-ctrl.gutterW-ctrl.minimapW, 120)

	type mountedBlock struct {
		key string
		blk model.Block
		y   float32
		h   float32
	}
	type mountedRep struct {
		key string
		rep model.Replacement
		x   float32
		y   float32
	}
	var visBlocks []mountedBlock
	var visReps []mountedRep

	for i := first; i < last; i++ {
		row := dm.Row(i)
		if row.Kind == model.RowBlock && ctrl.opts.RenderBlock != nil && row.BlockIndex >= 0 && row.BlockIndex < len(blocks) {
			blk := blocks[row.BlockIndex]
			key := blk.Key
			if key == "" {
				key = fmt.Sprintf("block-%d-%d", blk.AfterLine, row.BlockIndex)
			}
			visBlocks = append(visBlocks, mountedBlock{
				key: key,
				blk: blk,
				y:   row.Y,
				h:   max(row.Height, 1),
			})
			continue
		}

		if row.Kind == model.RowText && ctrl.opts.RenderReplacement != nil && len(reps) > 0 {
			lineStart := snap.LineStart(row.BufferLine)
			lineText := snap.Line(row.BufferLine)
			segStart := lineStart + min(row.WrapStart, len(lineText))
			segEnd := lineStart + min(row.WrapEnd, len(lineText))
			for ri, rep := range reps {
				if rep.Start < segStart || rep.Start > segEnd {
					continue
				}
				rx, ry, ok := ctrl.docPosForByteOffset(snap, rep.Start)
				if !ok {
					continue
				}
				// Zero-width prefix replacements shift the literal char right by rep.Width,
				// so the widget itself sits directly before the shifted char.
				if rep.End <= rep.Start {
					rx -= max(rep.Width, 0)
				}
				key := rep.Key
				if key == "" {
					key = fmt.Sprintf("rep-%d-%d", rep.Start, ri)
				}
				visReps = append(visReps, mountedRep{
					key: key,
					rep: rep,
					x:   rx,
					y:   ry,
				})
			}
		}
	}

	if len(visBlocks) > 0 {
		ui.For(c, visBlocks, func(item mountedBlock) string { return item.key }, func(c *ui.Ctx, item mountedBlock) {
			ui.Box(c).
				Absolute().
				Pos(ctrl.gutterW, item.y).
				Size(ui.Px(codeW), ui.Px(item.h)).
				Body(func() {
					ctrl.opts.RenderBlock(c, item.blk)
				})
		})
	}
	if len(visReps) > 0 {
		ui.For(c, visReps, func(item mountedRep) string { return item.key }, func(c *ui.Ctx, item mountedRep) {
			ui.Box(c).
				Absolute().
				Pos(ctrl.gutterW+item.x, item.y).
				Size(ui.Px(max(item.rep.Width, 1)), ui.Px(ctrl.lineH)).
				Body(func() {
					ctrl.opts.RenderReplacement(c, item.rep)
				})
		})
	}
}

func (ctrl *editorCtrl) renderOverlays(c *ui.Ctx) {
	if ctrl.st == nil {
		return
	}
	sx, sy := ctrl.scrollOffset()

	// 1. Find / Replace bar.
	if ctrl.st.Find.Open {
		matchIdx := 0
		if len(ctrl.st.Find.Matches) > 0 && ctrl.st.Find.Active >= 0 {
			matchIdx = ctrl.st.Find.Active + 1
		}
		parts := &FindBarParts{
			State:      ctrl.st,
			Find:       &ctrl.st.Find,
			MatchIndex: matchIdx,
			MatchCount: len(ctrl.st.Find.Matches),
			Theme:      &ctrl.theme,
			SetQuery: func(q string) {
				opts := ctrl.st.Find.Opts
				opts.Query = q
				ctrl.st.SetFindOpts(opts)
				ctrl.notifyChanged(false)
			},
			SetReplace: func(rep string) {
				opts := ctrl.st.Find.Opts
				opts.Replacement = rep
				ctrl.st.SetFindOpts(opts)
				ctrl.notifyChanged(false)
			},
			ToggleCase: func() {
				opts := ctrl.st.Find.Opts
				opts.CaseSensitive = !opts.CaseSensitive
				ctrl.st.SetFindOpts(opts)
				ctrl.notifyChanged(false)
			},
			ToggleWord: func() {
				opts := ctrl.st.Find.Opts
				opts.WholeWord = !opts.WholeWord
				ctrl.st.SetFindOpts(opts)
				ctrl.notifyChanged(false)
			},
			ToggleRe: func() {
				opts := ctrl.st.Find.Opts
				opts.Regex = !opts.Regex
				ctrl.st.SetFindOpts(opts)
				ctrl.notifyChanged(false)
			},
			Next: func() {
				ctrl.st.FindNext()
				ctrl.notifyChanged(true)
			},
			Prev: func() {
				ctrl.st.FindPrev()
				ctrl.notifyChanged(true)
			},
			ReplaceOne: func() {
				ctrl.st.ReplaceCurrent()
				ctrl.notifyChanged(true)
			},
			ReplaceAll: func() {
				ctrl.st.ReplaceAll()
				ctrl.notifyChanged(true)
			},
			Close: func() {
				ctrl.st.Find.Open = false
				ctrl.notifyChanged(false)
				ctrl.rootRef.Focus()
			},
		}
		if ctrl.opts.RenderFindBar != nil {
			ctrl.opts.RenderFindBar(c, parts)
		} else if ctrl.opts.DefaultOverlays {
			renderDefaultFindBar(c, parts)
		}
	}

	// 2. Go-To-Line bar.
	if ctrl.st.GoToLine.Open {
		parts := &GoToBarParts{
			State: ctrl.st,
			Input: ctrl.st.GoToLine.Input,
			Theme: &ctrl.theme,
			SetInput: func(s string) {
				ctrl.st.GoToLine.Input = s
				ctrl.notifyChanged(false)
			},
			Submit: func() {
				ctrl.st.SubmitGoToLine()
				ctrl.notifyChanged(true)
				ctrl.rootRef.Focus()
			},
			Close: func() {
				ctrl.st.GoToLine.Open = false
				ctrl.notifyChanged(false)
				ctrl.rootRef.Focus()
			},
		}
		if ctrl.opts.RenderGoToBar != nil {
			ctrl.opts.RenderGoToBar(c, parts)
		} else if ctrl.opts.DefaultOverlays {
			renderDefaultGoToBar(c, parts)
		}
	}

	// 3. Completion menu anchored to caret.
	if ctrl.st.Completion.Open && len(ctrl.st.Completion.Items) > 0 {
		cx, cy, _ := ctrl.primaryCaretDocPos()
		parts := &CompletionParts{
			State:   ctrl.st,
			Items:   ctrl.st.Completion.Items,
			Active:  ctrl.st.Completion.Selected,
			AnchorX: ctrl.gutterW + cx - sx,
			AnchorY: cy - sy + ctrl.lineH + 2,
			Theme:   &ctrl.theme,
			Select: func(i int) {
				ctrl.st.Completion.Selected = i
				ctrl.notifyChanged(false)
			},
			Accept: func(i int) {
				ctrl.st.Completion.Selected = i
				ctrl.st.AcceptCompletion()
				ctrl.notifyChanged(true)
			},
			Dismiss: func() {
				ctrl.st.Completion.Dismiss()
				ctrl.notifyChanged(false)
			},
		}
		if ctrl.opts.RenderCompletion != nil {
			ctrl.opts.RenderCompletion(c, parts)
		} else if ctrl.opts.DefaultOverlays {
			renderDefaultCompletion(c, parts)
		}
	}

	// 4. Hover tooltip anchored to hover offset.
	if ctrl.st.Hover.Open && ctrl.st.Hover.Content != "" {
		hx, hy, _ := ctrl.docPosForByteOffset(ctrl.st.Snapshot(), ctrl.st.Hover.Offset)
		parts := &HoverParts{
			State:   ctrl.st,
			Content: ctrl.st.Hover.Content,
			Data:    ctrl.st.Hover.Data,
			AnchorX: ctrl.gutterW + hx - sx,
			AnchorY: max(hy-sy-ctrl.lineH-8, 4),
			Theme:   &ctrl.theme,
			Dismiss: func() {
				ctrl.st.Hover.Dismiss()
				ctrl.notifyChanged(false)
			},
		}
		if ctrl.opts.RenderHover != nil {
			ctrl.opts.RenderHover(c, parts)
		} else if ctrl.opts.DefaultOverlays {
			renderDefaultHover(c, parts)
		}
	}
}

func renderDefaultFindBar(c *ui.Ctx, p *FindBarParts) {
	ui.Row(c).
		Absolute().
		Inset(ui.Edge{Top: 8, Right: 12}).
		Bg(p.Theme.StickyBg).
		Border(ui.Border{Width: 1, Color: p.Theme.StickyBorder}).
		Radius(6).
		PadXY(10, 6).
		Gap(8).
		Cross(ui.AlignCenter).
		Body(func() {
			ui.Text(c, fmt.Sprintf("Find: %q (%d/%d)", p.Find.Opts.Query, p.MatchIndex, p.MatchCount)).
				Fg(p.Theme.Foreground)
			ui.Box(c).PadXY(6, 2).Radius(4).Bg(p.Theme.FoldBadgeBg).OnClick(func(*ui.InputEvent) { p.Prev() }).Body(func() {
				ui.Text(c, "Prev").Fg(p.Theme.Foreground)
			})
			ui.Box(c).PadXY(6, 2).Radius(4).Bg(p.Theme.FoldBadgeBg).OnClick(func(*ui.InputEvent) { p.Next() }).Body(func() {
				ui.Text(c, "Next").Fg(p.Theme.Foreground)
			})
			ui.Box(c).PadXY(6, 2).Radius(4).Bg(p.Theme.FoldBadgeBg).OnClick(func(*ui.InputEvent) { p.Close() }).Body(func() {
				ui.Text(c, "×").Fg(p.Theme.Muted)
			})
		})
}

func renderDefaultGoToBar(c *ui.Ctx, p *GoToBarParts) {
	ui.Row(c).
		Absolute().
		Inset(ui.Edge{Top: 8, Right: 12}).
		Bg(p.Theme.StickyBg).
		Border(ui.Border{Width: 1, Color: p.Theme.StickyBorder}).
		Radius(6).
		PadXY(10, 6).
		Gap(8).
		Cross(ui.AlignCenter).
		Body(func() {
			ui.Text(c, fmt.Sprintf("Go to line: %s", p.Input)).Fg(p.Theme.Foreground)
			ui.Box(c).PadXY(6, 2).Radius(4).Bg(p.Theme.FoldBadgeBg).OnClick(func(*ui.InputEvent) { p.Close() }).Body(func() {
				ui.Text(c, "×").Fg(p.Theme.Muted)
			})
		})
}

func renderDefaultCompletion(c *ui.Ctx, p *CompletionParts) {
	ui.Col(c).
		Absolute().
		Pos(max(p.AnchorX, 4), max(p.AnchorY, 4)).
		Bg(p.Theme.StickyBg).
		Border(ui.Border{Width: 1, Color: p.Theme.StickyBorder}).
		Radius(6).
		PadXY(4, 4).
		Gap(2).
		Body(func() {
			limit := min(len(p.Items), 8)
			for i := 0; i < limit; i++ {
				item := p.Items[i]
				idx := i
				bg := ui.Color{}
				if idx == p.Active {
					bg = p.Theme.SelectionBg
				}
				row := ui.Row(c).
					PadXY(8, 3).
					Radius(4).
					Gap(8).
					OnClick(func(*ui.InputEvent) { p.Accept(idx) })
				if !bg.IsZero() {
					row = row.Bg(bg)
				}
				row.Body(func() {
					ui.Text(c, item.Label).Fg(p.Theme.Foreground)
					if item.Detail != "" {
						ui.Text(c, item.Detail).Fg(p.Theme.Muted)
					}
				})
			}
		})
}

func renderDefaultHover(c *ui.Ctx, p *HoverParts) {
	ui.Box(c).
		Absolute().
		Pos(max(p.AnchorX, 4), max(p.AnchorY, 4)).
		Bg(p.Theme.StickyBg).
		Border(ui.Border{Width: 1, Color: p.Theme.StickyBorder}).
		Radius(6).
		PadXY(10, 6).
		Body(func() {
			ui.Text(c, p.Content).Fg(p.Theme.Foreground)
		})
}

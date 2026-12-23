package view

import (
	"fmt"
	"math"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/diff"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

const (
	diffSepHeight = float32(28)
	diffSashHitW  = float32(6)
	diffSignColW  = float32(18)
	diffMinSplit  = float32(0.2)
	diffMaxSplit  = float32(0.8)
)

// DiffSeparatorParts exposes headless state and actions for RenderSeparator.
type DiffSeparatorParts struct {
	Info       diff.SeparatorInfo
	Theme      *Theme
	ExpandUp   func()
	ExpandDown func()
	ExpandAll  func()
}

// DiffHunkActionParts exposes headless state and actions for RenderHunkActions.
type DiffHunkActionParts struct {
	Index  int
	Hunk   diff.Hunk
	Theme  *Theme
	Revert func()
	Accept func()
}

// DiffViewOpts configures the headless Etch DiffView.
type DiffViewOpts struct {
	Theme           Theme
	Scroll          *ui.ScrollState
	ShowHunkActions bool
	TestID          string

	OnLineClick       func(side diff.DiffSide, line int, mods input.Modifiers)
	RenderSeparator   func(c *ui.Ctx, p *DiffSeparatorParts)
	RenderHunkActions func(c *ui.Ctx, p *DiffHunkActionParts)
	RenderBlock       func(c *ui.Ctx, b diff.ReviewBlock)
}

type diffLayoutRow struct {
	y float32
	h float32
}

type diffCtrl struct {
	ds    *diff.DiffState
	opts  DiffViewOpts
	theme Theme
	ts    *text.System
	cache *lineShapeCache

	ownScroll ui.ScrollState
	scroll    *ui.ScrollState

	rootRef   ui.Ref
	canvasRef ui.Ref

	rev           ui.State[uint64]
	mountRangeRev ui.State[uint64]
	lastMountLo   int
	lastMountHi   int
	lastDiffVer   uint64

	viewportW float32
	viewportH float32
	charW     float32
	lineH     float32
	gutterW   float32
	contentH  float32
	layout    []diffLayoutRow

	sashDrag   bool
	activeSide diff.DiffSide

	tokScratch  []syntax.Token
	spanScratch []ui.TextColorSpan
}

func (dc *diffCtrl) init(ds *diff.DiffState, opts DiffViewOpts, ts *text.System, dark bool) {
	if dc.cache == nil {
		dc.cache = newLineShapeCache(defaultShapeCacheCap)
	}
	dc.ds = ds
	dc.opts = opts
	dc.ts = ts
	dc.theme = resolveTheme(opts.Theme, dark)
	if opts.Scroll != nil {
		dc.scroll = opts.Scroll
	} else {
		dc.scroll = &dc.ownScroll
	}
	dc.charW, dc.lineH = dc.cache.syncMetrics(ts, dc.theme.Font)
	dc.rebuildLayout()
}

func (dc *diffCtrl) scrollOffset() (float32, float32) {
	if dc.scroll == nil {
		return 0, 0
	}
	return dc.scroll.Offset()
}

func (dc *diffCtrl) splitRatio() float32 {
	r := dc.ds.SplitRatio
	if r < diffMinSplit || r > diffMaxSplit {
		r = 0.5
	}
	return r
}

func (dc *diffCtrl) rebuildLayout() {
	if dc.ds == nil {
		return
	}
	dc.ds.Sync()
	rows := dc.ds.Rows()
	if cap(dc.layout) < len(rows) {
		dc.layout = make([]diffLayoutRow, len(rows))
	} else {
		dc.layout = dc.layout[:len(rows)]
	}
	maxLineNum := 1
	var y float32
	for i, r := range rows {
		var h float32
		switch r.Kind {
		case diff.RowSeparator:
			h = diffSepHeight
		case diff.RowBlock:
			if r.Block != nil && r.Block.Height > 0 {
				h = r.Block.Height
			} else {
				h = dc.lineH * 2
			}
		default:
			h = dc.lineH
		}
		dc.layout[i] = diffLayoutRow{y: y, h: h}
		y += h
		if r.OldLineNum > maxLineNum {
			maxLineNum = r.OldLineNum
		}
		if r.NewLineNum > maxLineNum {
			maxLineNum = r.NewLineNum
		}
	}
	digits := max(len(fmt.Sprintf("%d", maxLineNum)), 3)
	dc.gutterW = float32(digits)*dc.charW + 14
	dc.contentH = max(y+dc.lineH, dc.viewportH)
	dc.lastDiffVer = dc.ds.Version()
}

func (dc *diffCtrl) visibleRange(y0, y1 float32) (int, int) {
	n := len(dc.layout)
	if n == 0 {
		return 0, 0
	}
	lo, hi := 0, n
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if dc.layout[mid].y+dc.layout[mid].h <= y0 {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	first := lo
	last := first
	for last < n && dc.layout[last].y < y1 {
		last++
	}
	return first, last
}

func (dc *diffCtrl) rowAtY(y float32) int {
	n := len(dc.layout)
	if n == 0 {
		return -1
	}
	if y <= 0 {
		return 0
	}
	lo, hi := 0, n-1
	for lo < hi {
		mid := int(uint(lo+hi+1) >> 1)
		if dc.layout[mid].y <= y {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func (dc *diffCtrl) notifyChanged() {
	if dc.ds == nil {
		return
	}
	dc.ds.Sync()
	dc.rebuildLayout()
	dc.rev.Set(dc.rev.Peek() + 1)
	dc.canvasRef.RequestDraw()
}

func (dc *diffCtrl) checkMountedRangeChange() {
	_, sy := dc.scrollOffset()
	lo, hi := dc.visibleRange(max(sy-dc.lineH*4, 0), sy+max(dc.viewportH, 300)+dc.lineH*4)
	if lo != dc.lastMountLo || hi != dc.lastMountHi {
		dc.lastMountLo, dc.lastMountHi = lo, hi
		dc.mountRangeRev.Set(dc.mountRangeRev.Peek() + 1)
	}
}

// DiffView builds a headless-first, GPU-accelerated Etch diff viewer bound to
// ds, supporting both split (side-by-side with draggable sash) and unified
// modes, inline word diffs, collapsible context separators, live editable sides,
// hunk revert/accept actions, and mounted inter-line review blocks.
func DiffView(c *ui.Ctx, ds *diff.DiffState, opts ...DiffViewOpts) ui.Node {
	var o DiffViewOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	if ds == nil {
		ds = diff.New(nil, nil, nil)
	}

	dc := ui.Use[diffCtrl](c)
	dc.init(ds, o, c.TextSystem(), c.Env().Dark)

	root := ui.Box(c).
		Ref(&dc.rootRef).
		Clip(ui.ClipRect).
		Bg(dc.theme.Background).
		Focusable().
		Access(ui.Access{
			Role:  input.RoleGroup,
			Label: "Diff Viewer",
		}).
		Input(dc.buildInput()).
		OnLayout(func(bounds, _ geom.RectF) {
			w, h := float32(bounds.W), float32(bounds.H)
			if math.Abs(float64(w-dc.viewportW)) > 0.5 || math.Abs(float64(h-dc.viewportH)) > 0.5 {
				dc.viewportW = w
				dc.viewportH = h
				dc.rebuildLayout()
				dc.canvasRef.RequestDraw()
			}
		})
	if o.TestID != "" {
		root = root.TestID(o.TestID)
	}

	root.Body(func() {
		// Layer 1: Single-canvas synchronized diff painter (zero L2 rebuilds on scroll).
		ui.Box(c).
			Ref(&dc.canvasRef).
			Absolute().
			Inset(ui.Edge{}).
			PassThrough().
			Draw(func(cv *ui.Canvas, rect geom.RectF) {
				dc.paint(cv, rect)
			})

		// Layer 2: L1 Scroll container holding virtual spacer + visible mounted
		// interactive separators, review blocks, and hunk action buttons.
		ui.Scope(c, func(c *ui.Ctx) {
			_ = dc.rev.Get(c)
			_ = dc.mountRangeRev.Get(c)
			dc.rebuildLayout()

			ui.Box(c).
				Absolute().
				Inset(ui.Edge{}).
				Scroll(ui.ScrollOpts{
					State: dc.scroll,
					Axes:  ui.ScrollVertical,
					OnOffset: func(_, _ float32) {
						dc.canvasRef.RequestDraw()
						dc.checkMountedRangeChange()
					},
				}).
				Body(func() {
					ui.Box(c).
						Size(ui.Px(max(dc.viewportW, 100)), ui.Px(dc.contentH)).
						Body(func() {
							dc.renderMountedRows(c)
						})
				})
		})
	})

	return root
}

func (dc *diffCtrl) paint(cv *ui.Canvas, rect geom.RectF) {
	if dc.ds == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	if dc.ds.Version() != dc.lastDiffVer {
		dc.rebuildLayout()
	}
	rows := dc.ds.Rows()
	if len(rows) == 0 || len(dc.layout) != len(rows) {
		return
	}
	oldSnap := dc.ds.Old.Snapshot()
	newSnap := dc.ds.New.Snapshot()

	_, sy := dc.scrollOffset()
	rx, ry := float32(rect.X), float32(rect.Y)
	rw, rh := float32(rect.W), float32(rect.H)
	first, last := dc.visibleRange(sy, sy+rh)

	numStyle := dc.theme.Font
	numStyle.Size = max(dc.theme.Font.FontSize()-1, 10)
	textOffsetY := max((dc.lineH-dc.theme.Font.FontSize()*1.2)*0.5, 0)
	numOffsetY := max((dc.lineH-numStyle.FontSize()*1.2)*0.5, 0)

	if dc.ds.Mode == diff.ModeSplit {
		splitX := rx + rw*dc.splitRatio()
		leftW := splitX - rx
		rightW := rw - leftW

		// Paint pane backgrounds & gutters.
		cv.FillRect(geom.RectF{X: float64(rx), Y: float64(ry), W: float64(dc.gutterW), H: float64(rh)}, dc.theme.GutterBg)
		cv.FillRect(geom.RectF{X: float64(splitX), Y: float64(ry), W: float64(dc.gutterW), H: float64(rh)}, dc.theme.GutterBg)

		for i := first; i < last; i++ {
			r := rows[i]
			lr := dc.layout[i]
			rowY := ry + lr.y - sy
			if r.Kind == diff.RowSeparator || r.Kind == diff.RowBlock {
				continue
			}

			// Left (Old) half.
			dc.paintHalf(cv, rx, rowY, leftW, lr.h, oldSnap, dc.ds.OldEditor, r.OldLine, r.OldLineNum, r.OldSpans, r.Kind, true, numStyle, textOffsetY, numOffsetY)
			// Right (New) half.
			dc.paintHalf(cv, splitX, rowY, rightW, lr.h, newSnap, dc.ds.NewEditor, r.NewLine, r.NewLineNum, r.NewSpans, r.Kind, false, numStyle, textOffsetY, numOffsetY)
		}

		// Vertical gutter & split sash dividers.
		cv.Line([2]float32{rx + dc.gutterW - 0.5, ry}, [2]float32{rx + dc.gutterW - 0.5, ry + rh}, 1, dc.theme.GutterBorder)
		cv.Line([2]float32{splitX + dc.gutterW - 0.5, ry}, [2]float32{splitX + dc.gutterW - 0.5, ry + rh}, 1, dc.theme.GutterBorder)
		cv.Line([2]float32{splitX, ry}, [2]float32{splitX, ry + rh}, 1, dc.theme.GutterBorder)
		return
	}

	// ModeUnified: [oldNum | newNum | sign | code]
	uniGutterW := dc.gutterW*2 + diffSignColW
	cv.FillRect(geom.RectF{X: float64(rx), Y: float64(ry), W: float64(uniGutterW), H: float64(rh)}, dc.theme.GutterBg)
	for i := first; i < last; i++ {
		r := rows[i]
		lr := dc.layout[i]
		rowY := ry + lr.y - sy
		if r.Kind == diff.RowSeparator || r.Kind == diff.RowBlock {
			continue
		}

		var bg, wordBg, signCol ui.Color
		sign := " "
		snap := newSnap
		ed := dc.ds.NewEditor
		lineIdx := r.NewLine
		spans := r.NewSpans
		switch r.Kind {
		case diff.RowAdded:
			bg = dc.theme.DiffAddedBg
			wordBg = dc.theme.DiffAddedWordBg
			signCol = dc.theme.DiffAddedGutter
			sign = "+"
		case diff.RowDeleted:
			bg = dc.theme.DiffDeletedBg
			wordBg = dc.theme.DiffDeletedWordBg
			signCol = dc.theme.DiffDeletedGutter
			sign = "-"
			snap = oldSnap
			ed = dc.ds.OldEditor
			lineIdx = r.OldLine
			spans = r.OldSpans
		}
		if !bg.IsZero() {
			cv.FillRect(geom.RectF{X: float64(rx), Y: float64(rowY), W: float64(rw), H: float64(lr.h)}, bg)
		}
		if r.OldLineNum > 0 {
			s := fmt.Sprintf("%d", r.OldLineNum)
			if lay := dc.cache.get(dc.ts, s, numStyle); lay != nil {
				w := float32(len(s)) * dc.charW * 0.92
				cv.DrawText(rx+dc.gutterW-w-6, rowY+numOffsetY, lay, dc.theme.GutterFg)
			}
		}
		if r.NewLineNum > 0 {
			s := fmt.Sprintf("%d", r.NewLineNum)
			if lay := dc.cache.get(dc.ts, s, numStyle); lay != nil {
				w := float32(len(s)) * dc.charW * 0.92
				cv.DrawText(rx+dc.gutterW*2-w-6, rowY+numOffsetY, lay, dc.theme.GutterFg)
			}
		}
		if sign != " " {
			if lay := dc.cache.get(dc.ts, sign, dc.theme.Font); lay != nil {
				cv.DrawText(rx+dc.gutterW*2+4, rowY+textOffsetY, lay, signCol)
			}
		}
		if lineIdx >= 0 && lineIdx < snap.LineCount() {
			codeX := rx + uniGutterW + codePadLeft
			codeW := max(rw-uniGutterW-codePadLeft, 0)
			dc.paintCodeLine(cv, codeX, rowY, codeW, lr.h, snap, ed, lineIdx, spans, wordBg, textOffsetY)
		}
	}
	cv.Line([2]float32{rx + uniGutterW - 0.5, ry}, [2]float32{rx + uniGutterW - 0.5, ry + rh}, 1, dc.theme.GutterBorder)
}

func (dc *diffCtrl) paintHalf(
	cv *ui.Canvas,
	x, y, w, h float32,
	snap buffer.Snapshot,
	ed *model.State,
	lineIdx, lineNum int,
	spans []diff.InlineSpan,
	kind diff.RowKind,
	isOld bool,
	numStyle text.Style,
	textOffsetY, numOffsetY float32,
) {
	if w <= 0 {
		return
	}
	cv.PushClip(geom.RectF{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)})
	defer cv.PopClip()

	if lineIdx < 0 {
		// Alignment spacer row on this side.
		cv.FillRect(geom.RectF{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}, dc.theme.DiffSpacerBg)
		return
	}

	var bg, wordBg, signCol ui.Color
	sign := ""
	if isOld && (kind == diff.RowDeleted || kind == diff.RowModified) {
		bg = dc.theme.DiffDeletedBg
		wordBg = dc.theme.DiffDeletedWordBg
		signCol = dc.theme.DiffDeletedGutter
		sign = "-"
	} else if !isOld && (kind == diff.RowAdded || kind == diff.RowModified) {
		bg = dc.theme.DiffAddedBg
		wordBg = dc.theme.DiffAddedWordBg
		signCol = dc.theme.DiffAddedGutter
		sign = "+"
	}

	if !bg.IsZero() {
		cv.FillRect(geom.RectF{X: float64(x), Y: float64(y), W: float64(w), H: float64(h)}, bg)
	}
	if lineNum > 0 {
		s := fmt.Sprintf("%d", lineNum)
		if lay := dc.cache.get(dc.ts, s, numStyle); lay != nil {
			nw := float32(len(s)) * dc.charW * 0.92
			cv.DrawText(x+dc.gutterW-nw-6, y+numOffsetY, lay, dc.theme.GutterFg)
		}
	}
	if sign != "" {
		if lay := dc.cache.get(dc.ts, sign, dc.theme.Font); lay != nil {
			cv.DrawText(x+dc.gutterW+4, y+textOffsetY, lay, signCol)
		}
	}
	if lineIdx >= 0 && lineIdx < snap.LineCount() {
		codeX := x + dc.gutterW + diffSignColW
		codeW := max(w-dc.gutterW-diffSignColW, 0)
		dc.paintCodeLine(cv, codeX, y, codeW, h, snap, ed, lineIdx, spans, wordBg, textOffsetY)
	}
}

func (dc *diffCtrl) paintCodeLine(
	cv *ui.Canvas,
	x, y, w, h float32,
	snap buffer.Snapshot,
	ed *model.State,
	lineIdx int,
	spans []diff.InlineSpan,
	wordBg ui.Color,
	textOffsetY float32,
) {
	if w <= 0 {
		return
	}
	lineText := snap.Line(lineIdx)
	// Word-level inline diff highlights.
	if len(spans) > 0 && !wordBg.IsZero() {
		for _, sp := range spans {
			s := min(max(sp.Start, 0), len(lineText))
			e := min(max(sp.End, s), len(lineText))
			if e <= s {
				continue
			}
			x0 := x + dc.cache.xForByteCol(dc.ts, lineText, s, dc.theme.Font)
			x1 := x + dc.cache.xForByteCol(dc.ts, lineText, e, dc.theme.Font)
			if x1 > x0 {
				cv.FillRoundedRect(geom.RectF{
					X: float64(x0),
					Y: float64(y + 1),
					W: float64(x1 - x0),
					H: float64(max(h-2, 4)),
				}, [4]float32{2, 2, 2, 2}, wordBg)
			}
		}
	}
	if lineText == "" {
		return
	}
	if lay := dc.cache.get(dc.ts, lineText, dc.theme.Font); lay != nil {
		if ed != nil {
			dc.tokScratch = ed.LineTokens(snap, lineIdx, dc.tokScratch[:0])
			dc.spanScratch = tokensToColorSpans(lineText, dc.tokScratch, &dc.theme, dc.spanScratch[:0])
			cv.DrawTextColored(x, y+textOffsetY, lay, dc.theme.Foreground, dc.spanScratch)
		} else {
			cv.DrawText(x, y+textOffsetY, lay, dc.theme.Foreground)
		}
	}
}

func (dc *diffCtrl) renderMountedRows(c *ui.Ctx) {
	rows := dc.ds.Rows()
	if len(rows) == 0 || len(dc.layout) != len(rows) {
		return
	}
	_, sy := dc.scrollOffset()
	first, last := dc.visibleRange(max(sy-dc.lineH*4, 0), sy+max(dc.viewportH, 300)+dc.lineH*4)

	type sepMount struct {
		key string
		y   float32
		h   float32
		sep diff.SeparatorInfo
	}
	type blockMount struct {
		key string
		y   float32
		h   float32
		blk diff.ReviewBlock
	}
	type actionMount struct {
		key     string
		y       float32
		hunkIdx int
		hunk    diff.Hunk
	}
	var seps []sepMount
	var blks []blockMount
	var acts []actionMount

	seenHunk := map[int]bool{}
	hunks := dc.ds.Hunks()
	wantActions := dc.opts.ShowHunkActions || dc.opts.RenderHunkActions != nil

	for i := first; i < last; i++ {
		r := rows[i]
		lr := dc.layout[i]
		switch r.Kind {
		case diff.RowSeparator:
			if r.Separator != nil {
				seps = append(seps, sepMount{
					key: fmt.Sprintf("sep-%d-%d", r.Separator.ID, r.Separator.OldStart),
					y:   lr.y,
					h:   lr.h,
					sep: *r.Separator,
				})
			}
		case diff.RowBlock:
			if r.Block != nil && dc.opts.RenderBlock != nil {
				k := r.Block.ID
				if k == "" {
					k = fmt.Sprintf("diffblk-%d-%d", r.Block.Side, r.Block.Line)
				}
				blks = append(blks, blockMount{
					key: k,
					y:   lr.y,
					h:   lr.h,
					blk: *r.Block,
				})
			}
		default:
			if wantActions && r.HunkIndex >= 0 && r.HunkIndex < len(hunks) && !seenHunk[r.HunkIndex] {
				seenHunk[r.HunkIndex] = true
				acts = append(acts, actionMount{
					key:     fmt.Sprintf("hunkact-%d", r.HunkIndex),
					y:       lr.y,
					hunkIdx: r.HunkIndex,
					hunk:    hunks[r.HunkIndex],
				})
			}
		}
	}

	rowW := max(dc.viewportW, 200)
	if len(seps) > 0 {
		ui.For(c, seps, func(item sepMount) string { return item.key }, func(c *ui.Ctx, item sepMount) {
			parts := &DiffSeparatorParts{
				Info:  item.sep,
				Theme: &dc.theme,
				ExpandUp: func() {
					dc.ds.ExpandSeparator(item.sep.OldStart, -1, false)
					dc.notifyChanged()
				},
				ExpandDown: func() {
					dc.ds.ExpandSeparator(item.sep.OldStart, 1, false)
					dc.notifyChanged()
				},
				ExpandAll: func() {
					dc.ds.ExpandSeparator(item.sep.OldStart, 1, true)
					dc.notifyChanged()
				},
			}
			ui.Box(c).
				Absolute().
				Pos(0, item.y).
				Size(ui.Px(rowW), ui.Px(item.h)).
				Body(func() {
					if dc.opts.RenderSeparator != nil {
						dc.opts.RenderSeparator(c, parts)
					} else {
						renderDefaultDiffSeparator(c, parts)
					}
				})
		})
	}

	if len(blks) > 0 {
		ui.For(c, blks, func(item blockMount) string { return item.key }, func(c *ui.Ctx, item blockMount) {
			ui.Box(c).
				Absolute().
				Pos(0, item.y).
				Size(ui.Px(rowW), ui.Px(item.h)).
				Body(func() {
					dc.opts.RenderBlock(c, item.blk)
				})
		})
	}

	if len(acts) > 0 {
		ui.For(c, acts, func(item actionMount) string { return item.key }, func(c *ui.Ctx, item actionMount) {
			parts := &DiffHunkActionParts{
				Index: item.hunkIdx,
				Hunk:  item.hunk,
				Theme: &dc.theme,
				Revert: func() {
					if dc.ds.RevertHunk(item.hunkIdx) {
						dc.notifyChanged()
					}
				},
				Accept: func() {
					if dc.ds.AcceptHunk(item.hunkIdx) {
						dc.notifyChanged()
					}
				},
			}
			ui.Box(c).
				Absolute().
				Pos(max(rowW-132, 8), item.y+2).
				Body(func() {
					if dc.opts.RenderHunkActions != nil {
						dc.opts.RenderHunkActions(c, parts)
					} else {
						renderDefaultDiffHunkActions(c, parts)
					}
				})
		})
	}
}

func (dc *diffCtrl) buildInput() ui.Input {
	return ui.Input{
		OnPointerDown: func(ev *ui.InputEvent) {
			if dc.ds == nil || ev.Button != input.ButtonPrimary {
				return
			}
			dc.rootRef.Focus()
			// Split sash drag detection.
			if dc.ds.Mode == diff.ModeSplit && dc.viewportW > 0 {
				splitX := dc.viewportW * dc.splitRatio()
				if math.Abs(float64(ev.LocalX-splitX)) <= float64(diffSashHitW) {
					dc.sashDrag = true
					ev.SetCapture()
					ev.StopPropagation()
					return
				}
			}

			_, sy := dc.scrollOffset()
			idx := dc.rowAtY(ev.LocalY + sy)
			rows := dc.ds.Rows()
			if idx < 0 || idx >= len(rows) {
				return
			}
			r := rows[idx]
			side := diff.SideNew
			line := r.NewLine
			if dc.ds.Mode == diff.ModeSplit && ev.LocalX < dc.viewportW*dc.splitRatio() {
				side = diff.SideOld
				line = r.OldLine
			} else if r.Kind == diff.RowDeleted {
				side = diff.SideOld
				line = r.OldLine
			}
			dc.activeSide = side
			if line >= 0 {
				if side == diff.SideOld && dc.ds.OldEditor != nil {
					dc.ds.OldEditor.GoTo(buffer.Pos{Line: line, Col: 0})
				} else if side == diff.SideNew && dc.ds.NewEditor != nil {
					dc.ds.NewEditor.GoTo(buffer.Pos{Line: line, Col: 0})
				}
				if dc.opts.OnLineClick != nil {
					dc.opts.OnLineClick(side, line, ev.Mods)
				}
			}
		},
		OnPointerMove: func(ev *ui.InputEvent) {
			if dc.sashDrag && dc.viewportW > 0 {
				ratio := ev.LocalX / dc.viewportW
				if ratio < diffMinSplit {
					ratio = diffMinSplit
				} else if ratio > diffMaxSplit {
					ratio = diffMaxSplit
				}
				dc.ds.SplitRatio = ratio
				dc.canvasRef.RequestDraw()
				ev.StopPropagation()
			}
		},
		OnPointerUp: func(ev *ui.InputEvent) {
			if dc.sashDrag {
				dc.sashDrag = false
				ev.ReleaseCapture()
				ev.StopPropagation()
			}
		},
		OnKeyDown: func(ev *ui.InputEvent) {
			ed := dc.activeEditableEditor()
			if ed == nil {
				return
			}
			keyName := mapInputKey(ev.Key)
			if keyName == "" {
				return
			}
			mev := model.InputEvent{
				Kind: model.InputKeyDown,
				Key:  keyName,
				Mods: toModelMods(ev.Mods),
				Text: ev.Text,
			}
			if ed.HandleInput(mev, isMacPlatform()) {
				dc.notifyChanged()
				ev.StopPropagation()
				ev.PreventDefault()
			}
		},
		OnTextInput: func(ev *ui.InputEvent) {
			ed := dc.activeEditableEditor()
			if ed == nil || ev.Text == "" {
				return
			}
			mev := model.InputEvent{
				Kind: model.InputText,
				Text: ev.Text,
				Mods: toModelMods(ev.Mods),
			}
			if ed.HandleInput(mev, isMacPlatform()) {
				dc.notifyChanged()
				ev.StopPropagation()
				ev.PreventDefault()
			}
		},
	}
}

func (dc *diffCtrl) activeEditableEditor() *model.State {
	if dc.ds == nil {
		return nil
	}
	if dc.activeSide == diff.SideOld && dc.ds.EditableOriginal {
		return dc.ds.OldEditor
	}
	if dc.ds.Editable {
		return dc.ds.NewEditor
	}
	return nil
}

func renderDefaultDiffSeparator(c *ui.Ctx, p *DiffSeparatorParts) {
	ui.Row(c).
		Fill().
		Bg(p.Theme.DiffSeparatorBg).
		PadXY(12, 0).
		Gap(8).
		Cross(ui.AlignCenter).
		Body(func() {
			if p.Info.Hidden == 0 {
				ui.Text(c, p.Info.Header).Fg(p.Theme.DiffSeparatorFg)
				return
			}
			if !p.Info.First {
				ui.Box(c).
					TestID(fmt.Sprintf("diff-sep-down-%d", p.Info.ID)).
					PadXY(6, 2).
					Radius(4).
					Bg(p.Theme.FoldBadgeBg).
					OnClick(func(ev *ui.InputEvent) {
						if ev.Mods&input.ModShift != 0 {
							p.ExpandAll()
						} else {
							p.ExpandDown()
						}
						ev.StopPropagation()
					}).
					Body(func() {
						ui.Text(c, "↓").Fg(p.Theme.DiffSeparatorFg)
					})
			}
			if !p.Info.Last {
				ui.Box(c).
					TestID(fmt.Sprintf("diff-sep-up-%d", p.Info.ID)).
					PadXY(6, 2).
					Radius(4).
					Bg(p.Theme.FoldBadgeBg).
					OnClick(func(ev *ui.InputEvent) {
						if ev.Mods&input.ModShift != 0 {
							p.ExpandAll()
						} else {
							p.ExpandUp()
						}
						ev.StopPropagation()
					}).
					Body(func() {
						ui.Text(c, "↑").Fg(p.Theme.DiffSeparatorFg)
					})
			}
			ui.Box(c).
				TestID(fmt.Sprintf("diff-sep-all-%d", p.Info.ID)).
				PadXY(6, 2).
				Radius(4).
				OnClick(func(ev *ui.InputEvent) {
					p.ExpandAll()
					ev.StopPropagation()
				}).
				Body(func() {
					ui.Text(c, fmt.Sprintf("%d unmodified lines", p.Info.Hidden)).Fg(p.Theme.DiffSeparatorFg)
				})
		})
}

func renderDefaultDiffHunkActions(c *ui.Ctx, p *DiffHunkActionParts) {
	ui.Row(c).
		Gap(4).
		Cross(ui.AlignCenter).
		Body(func() {
			ui.Box(c).
				TestID(fmt.Sprintf("diff-revert-%d", p.Index)).
				PadXY(6, 1).
				Radius(4).
				Bg(p.Theme.StickyBg).
				Border(ui.Border{Width: 1, Color: p.Theme.StickyBorder}).
				OnClick(func(ev *ui.InputEvent) {
					p.Revert()
					ev.StopPropagation()
				}).
				Body(func() {
					ui.Text(c, "Revert").Fg(p.Theme.Foreground)
				})
			ui.Box(c).
				TestID(fmt.Sprintf("diff-keep-%d", p.Index)).
				PadXY(6, 1).
				Radius(4).
				Bg(p.Theme.StickyBg).
				Border(ui.Border{Width: 1, Color: p.Theme.StickyBorder}).
				OnClick(func(ev *ui.InputEvent) {
					p.Accept()
					ev.StopPropagation()
				}).
				Body(func() {
					ui.Text(c, "Keep").Fg(p.Theme.Foreground)
				})
		})
}

package view

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/motion"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

const (
	caretBlinkInterval = 530 * time.Millisecond
	codePadLeft        = float32(8)
	defaultMinimapW    = float32(64)
)

// EditorOpts configures the headless Etch Editor view.
// All fields have sensible zero-value defaults.
type EditorOpts struct {
	Theme             Theme
	Controller        *EditorController
	Scroll            *ui.ScrollState
	ShowMinimap       bool
	MinimapWidth      float32
	StickyHeaders     int
	HideIndentGuides  bool
	ShowWhitespace    bool
	CaretGlide        bool
	DisableCaretBlink bool
	DefaultOverlays   bool
	TestID            string

	// Optional interaction hooks.
	OnLinkClick   func(model.DocumentLink)
	OnDefinition  func(offset int, pos buffer.Pos)
	OnContextMenu func(offset int, pos buffer.Pos, localX, localY float32)
	OnGutterClick func(line int, mods input.Modifiers)
	OnHover       func(offset int, pos buffer.Pos, localX, localY float32)

	// Headless part renderers for mounted widgets and overlays.
	RenderBlock       func(c *ui.Ctx, b model.Block)
	RenderReplacement func(c *ui.Ctx, r model.Replacement)
	RenderFindBar     func(c *ui.Ctx, p *FindBarParts)
	RenderGoToBar     func(c *ui.Ctx, p *GoToBarParts)
	RenderCompletion  func(c *ui.Ctx, p *CompletionParts)
	RenderHover       func(c *ui.Ctx, p *HoverParts)
}

type editorCtrl struct {
	st    *model.State
	opts  EditorOpts
	theme Theme
	ts    *text.System
	cache *lineShapeCache

	ownScroll ui.ScrollState
	scroll    *ui.ScrollState

	rootRef    ui.Ref
	canvasRef  ui.Ref
	overlayRef ui.Ref

	rev           ui.State[uint64]
	mountRangeRev ui.State[uint64]
	lastMountLo   int
	lastMountHi   int

	blinkResetSeq uint64
	lastStateRev  uint64
	lastBufVer    uint64

	viewportW float32
	viewportH float32
	gutterW   float32
	minimapW  float32
	charW     float32
	lineH     float32
	contentW  float32
	contentH  float32

	dragActive  bool
	dragAnchor  int
	dragMode    uint8 // 0=char, 1=word, 2=line
	minimapDrag bool
	hoverLine   int
	ime         editorIME
	access      editorAccess

	// Reusable scratch slices for zero-alloc viewport painting.
	tokScratch  []syntax.Token
	spanScratch []ui.TextColorSpan
}

func (ctrl *editorCtrl) init(st *model.State, opts EditorOpts, ts *text.System, dark bool) {
	if ctrl.cache == nil {
		ctrl.cache = newLineShapeCache(defaultShapeCacheCap)
		ctrl.hoverLine = -1
		ctrl.ime.ctrl = ctrl
		ctrl.access.ctrl = ctrl
	}
	ctrl.st = st
	ctrl.opts = opts
	ctrl.ts = ts
	ctrl.theme = resolveTheme(opts.Theme, dark)
	if opts.Controller != nil {
		opts.Controller.bind(ctrl)
	}
	if opts.Scroll != nil {
		ctrl.scroll = opts.Scroll
	} else {
		ctrl.scroll = &ctrl.ownScroll
	}
	ctrl.charW, ctrl.lineH = ctrl.cache.syncMetrics(ts, ctrl.theme.Font)
	ctrl.updateLayoutMetrics()
}

func (ctrl *editorCtrl) scrollOffset() (float32, float32) {
	if ctrl.scroll == nil {
		return 0, 0
	}
	return ctrl.scroll.Offset()
}

func (ctrl *editorCtrl) wrapCols() int {
	if ctrl.st == nil || !ctrl.st.Options.SoftWrap {
		return 0
	}
	if ctrl.st.Options.WrapColumn > 0 {
		return ctrl.st.Options.WrapColumn
	}
	avail := ctrl.viewportW - ctrl.gutterW - ctrl.minimapW - codePadLeft*2
	if avail <= ctrl.charW*4 {
		return 0
	}
	return max(int(avail/ctrl.charW), 8)
}

func (ctrl *editorCtrl) displayMap() *model.DisplayMap {
	if ctrl.st == nil {
		return nil
	}
	return ctrl.st.Display(ctrl.lineH, ctrl.wrapCols())
}

func (ctrl *editorCtrl) updateLayoutMetrics() {
	if ctrl.st == nil {
		return
	}
	snap := ctrl.st.Snapshot()
	// Gutter width scales cleanly with line-count digits + fold chevron column.
	if ctrl.st.Options.LineNumbers == model.LineNumbersOff && ctrl.st.Options.NoFolding && len(ctrl.st.GutterMarks) == 0 {
		ctrl.gutterW = 0
	} else {
		digits := max(len(fmt.Sprintf("%d", max(snap.LineCount(), 1))), 3)
		foldW := float32(16)
		if ctrl.st.Options.NoFolding {
			foldW = 6
		}
		ctrl.gutterW = float32(digits)*ctrl.charW + 20 + foldW
	}

	if ctrl.opts.ShowMinimap {
		mw := ctrl.opts.MinimapWidth
		if mw <= 0 {
			mw = defaultMinimapW
		}
		ctrl.minimapW = mw
	} else if len(ctrl.st.ScrollMarks) > 0 {
		ctrl.minimapW = 10
	} else {
		ctrl.minimapW = 0
	}

	dm := ctrl.displayMap()
	extraH := ctrl.lineH * 2
	if !ctrl.st.Options.DisableScrollBeyondLastLine && ctrl.viewportH > ctrl.lineH {
		extraH = max(extraH, ctrl.viewportH-ctrl.lineH)
	}
	totalH := dm.TotalHeight() + extraH
	if totalH < ctrl.viewportH {
		totalH = ctrl.viewportH
	}
	ctrl.contentH = totalH

	// Estimate horizontal content extent from visible lines + viewport width.
	maxW := max(ctrl.viewportW-ctrl.gutterW-ctrl.minimapW, 200)
	if !ctrl.st.Options.SoftWrap {
		_, sy := ctrl.scrollOffset()
		first, last := dm.VisibleRows(sy, sy+max(ctrl.viewportH, ctrl.lineH*30))
		for i := first; i < last; i++ {
			r := dm.Row(i)
			if r.Kind != model.RowText {
				continue
			}
			line := snap.Line(r.BufferLine)
			w := ctrl.cache.xForByteCol(ctrl.ts, line, len(line), ctrl.theme.Font) + codePadLeft*4
			if w > maxW {
				maxW = w
			}
		}
	}
	ctrl.contentW = ctrl.gutterW + maxW + ctrl.minimapW
}

func (ctrl *editorCtrl) notifyChanged(revealCaret bool) {
	if ctrl.st == nil {
		return
	}
	ctrl.st.Sync()
	ctrl.blinkResetSeq++
	ctrl.updateLayoutMetrics()
	if revealCaret {
		ctrl.revealPrimaryCaret()
	}
	ctrl.lastStateRev = ctrl.st.Rev()
	ctrl.lastBufVer = ctrl.st.Buffer.Version()
	ctrl.rev.Set(ctrl.rev.Peek() + 1)
	ctrl.canvasRef.RequestDraw()
	ctrl.overlayRef.RequestDraw()
}

func (ctrl *editorCtrl) revealPrimaryCaret() {
	if ctrl.st == nil || ctrl.scroll == nil || ctrl.viewportH <= 0 {
		return
	}
	x, y, ok := ctrl.primaryCaretDocPos()
	if !ok {
		return
	}
	sx, sy := ctrl.scrollOffset()
	marginY := float32(ctrl.st.Options.ScrollMargin) * ctrl.lineH
	if marginY > ctrl.viewportH*0.35 {
		marginY = ctrl.viewportH * 0.35
	}
	newY := sy
	if y < sy+marginY {
		newY = max(y-marginY, 0)
	} else if y+ctrl.lineH > sy+ctrl.viewportH-marginY {
		newY = max(y+ctrl.lineH-ctrl.viewportH+marginY, 0)
	}

	codeW := max(ctrl.viewportW-ctrl.gutterW-ctrl.minimapW, 40)
	marginX := ctrl.charW * 4
	newX := sx
	if !ctrl.st.Options.SoftWrap {
		if x < sx+marginX {
			newX = max(x-marginX, 0)
		} else if x > sx+codeW-marginX {
			newX = max(x-codeW+marginX, 0)
		}
	} else {
		newX = 0
	}
	if newX != sx || newY != sy {
		ctrl.scroll.ScrollTo(newX, newY)
	}
}

// primaryCaretDocPos returns the caret position relative to code origin
// (x=0 at left edge of code text, y=0 at top of document).
func (ctrl *editorCtrl) primaryCaretDocPos() (x, y float32, ok bool) {
	if ctrl.st == nil {
		return 0, 0, false
	}
	snap := ctrl.st.Snapshot()
	head := ctrl.st.PrimarySelection().Head
	return ctrl.docPosForByteOffset(snap, head)
}

func (ctrl *editorCtrl) docPosForByteOffset(snap buffer.Snapshot, off int) (x, y float32, ok bool) {
	dm := ctrl.displayMap()
	if dm == nil || dm.RowCount() == 0 {
		return codePadLeft, 0, true
	}
	pos := snap.ByteToPos(off)
	rowIdx := dm.BufferLineToRow(pos.Line)
	if rowIdx < 0 || rowIdx >= dm.RowCount() {
		return codePadLeft, 0, true
	}
	// If soft-wrapped, advance to the wrapped segment containing pos.Col.
	row := dm.Row(rowIdx)
	for rowIdx+1 < dm.RowCount() {
		next := dm.Row(rowIdx + 1)
		if next.Kind == model.RowText && next.BufferLine == pos.Line && pos.Col >= next.WrapStart {
			rowIdx++
			row = next
		} else {
			break
		}
	}
	line := snap.Line(row.BufferLine)
	lineStart := snap.LineStart(row.BufferLine)
	segStart := min(row.WrapStart, len(line))
	segEnd := min(row.WrapEnd, len(line))
	seg := line[segStart:segEnd]
	relCol := max(min(pos.Col-segStart, len(seg)), 0)
	indentPx := float32(row.WrapIndent) * ctrl.charW
	px := codePadLeft + indentPx + ctrl.segXForCol(lineStart+segStart, seg, relCol)
	return px, row.Y, true
}

// segXForCol returns the visual X offset for relCol within seg, accounting for
// any inline model.Replacement widgets (both zero-width inserts like color
// swatches before #RRGGBB and span replacements).
func (ctrl *editorCtrl) segXForCol(segByteStart int, seg string, relCol int) float32 {
	relCol = max(min(relCol, len(seg)), 0)
	reps := ctrl.st.Replacements()
	if len(reps) == 0 {
		return ctrl.cache.xForByteCol(ctrl.ts, seg, relCol, ctrl.theme.Font)
	}
	segByteEnd := segByteStart + len(seg)
	var x float32
	cur := 0
	for _, rep := range reps {
		if rep.Start < segByteStart || rep.Start > segByteEnd {
			continue
		}
		rs := rep.Start - segByteStart
		re := min(max(rep.End-segByteStart, rs), len(seg))
		if rs < cur {
			continue
		}
		if relCol < rs {
			return x + ctrl.cache.xForByteCol(ctrl.ts, seg[cur:rs], relCol-cur, ctrl.theme.Font)
		}
		if rs > cur {
			x += ctrl.cache.xForByteCol(ctrl.ts, seg[cur:rs], rs-cur, ctrl.theme.Font)
		}
		if rs == re {
			// Zero-width prefix widget (e.g. color swatch before "#61AFEF"):
			// placing caret at rs sits immediately after the widget on the literal char.
			x += max(rep.Width, 0)
			cur = rs
			if relCol == rs {
				return x
			}
			continue
		}
		// Span replacement [rs, re):
		if relCol <= rs {
			return x
		}
		if relCol < re {
			return x + max(rep.Width, 0)*0.5
		}
		x += max(rep.Width, 0)
		cur = re
	}
	if relCol > cur {
		x += ctrl.cache.xForByteCol(ctrl.ts, seg[cur:], relCol-cur, ctrl.theme.Font)
	}
	return x
}

// segColForX maps visual X within seg back to a UTF-8 byte column, mirroring segXForCol.
func (ctrl *editorCtrl) segColForX(segByteStart int, seg string, targetX float32) int {
	if targetX <= 0 || seg == "" {
		return 0
	}
	reps := ctrl.st.Replacements()
	if len(reps) == 0 {
		return ctrl.cache.byteColForX(ctrl.ts, seg, targetX, ctrl.theme.Font)
	}
	segByteEnd := segByteStart + len(seg)
	var x float32
	cur := 0
	for _, rep := range reps {
		if rep.Start < segByteStart || rep.Start > segByteEnd {
			continue
		}
		rs := rep.Start - segByteStart
		re := min(max(rep.End-segByteStart, rs), len(seg))
		if rs < cur {
			continue
		}
		if rs > cur {
			part := seg[cur:rs]
			pw := ctrl.cache.xForByteCol(ctrl.ts, part, len(part), ctrl.theme.Font)
			if targetX < x+pw {
				return cur + ctrl.cache.byteColForX(ctrl.ts, part, targetX-x, ctrl.theme.Font)
			}
			x += pw
		}
		rw := max(rep.Width, 0)
		if targetX < x+rw {
			if rs == re {
				return rs
			}
			if targetX < x+rw*0.5 {
				return rs
			}
			return re
		}
		x += rw
		cur = re
	}
	if cur < len(seg) {
		return cur + ctrl.cache.byteColForX(ctrl.ts, seg[cur:], targetX-x, ctrl.theme.Font)
	}
	return len(seg)
}

func (ctrl *editorCtrl) localRectForByteRange(b0, b1 int) (geom.RectF, bool) {
	if ctrl.st == nil {
		return geom.RectF{}, false
	}
	snap := ctrl.st.Snapshot()
	x0, y0, ok := ctrl.docPosForByteOffset(snap, b0)
	if !ok {
		return geom.RectF{}, false
	}
	w := float32(2)
	if b1 > b0 {
		x1, y1, ok1 := ctrl.docPosForByteOffset(snap, b1)
		if ok1 && y1 == y0 && x1 > x0 {
			w = x1 - x0
		}
	}
	sx, sy := ctrl.scrollOffset()
	return geom.RectF{
		X: float64(ctrl.gutterW + x0 - sx),
		Y: float64(y0 - sy),
		W: float64(w),
		H: float64(ctrl.lineH),
	}, true
}

func (ctrl *editorCtrl) byteOffsetForLocalPoint(localX, localY float32) (int, bool) {
	if ctrl.st == nil {
		return 0, false
	}
	snap := ctrl.st.Snapshot()
	dm := ctrl.displayMap()
	if dm == nil || dm.RowCount() == 0 {
		return 0, true
	}
	sx, sy := ctrl.scrollOffset()
	docY := max(localY+sy, 0)
	rowIdx := dm.RowAtY(docY)
	row := dm.Row(rowIdx)
	if row.Kind == model.RowBlock {
		// Snap to anchor line start.
		line := min(max(row.BufferLine, 0), snap.LineCount()-1)
		return snap.LineStart(line), true
	}
	line := snap.Line(row.BufferLine)
	lineStart := snap.LineStart(row.BufferLine)
	segStart := min(row.WrapStart, len(line))
	segEnd := min(row.WrapEnd, len(line))
	seg := line[segStart:segEnd]
	indentPx := float32(row.WrapIndent) * ctrl.charW
	docX := localX - ctrl.gutterW + sx - codePadLeft - indentPx
	relCol := ctrl.segColForX(lineStart+segStart, seg, docX)
	return snap.PosToByte(buffer.Pos{Line: row.BufferLine, Col: segStart + relCol}), true
}

func (ctrl *editorCtrl) checkMountedRangeChange() {
	if ctrl.st == nil {
		return
	}
	if len(ctrl.st.Blocks()) == 0 && len(ctrl.st.Replacements()) == 0 {
		return
	}
	_, sy := ctrl.scrollOffset()
	dm := ctrl.displayMap()
	lo, hi := dm.VisibleRows(max(sy-ctrl.lineH*4, 0), sy+max(ctrl.viewportH, 300)+ctrl.lineH*4)
	if lo != ctrl.lastMountLo || hi != ctrl.lastMountHi {
		ctrl.lastMountLo, ctrl.lastMountHi = lo, hi
		ctrl.mountRangeRev.Set(ctrl.mountRangeRev.Peek() + 1)
	}
}

// Editor builds a headless-first, GPU-accelerated Etch code editor node bound
// to st. Scrolling and caret blinking/gliding run purely on Etch's L1 runtime
// without rebuilding L2 parent scopes.
func Editor(c *ui.Ctx, st *model.State, opts ...EditorOpts) ui.Node {
	var o EditorOpts
	if len(opts) > 0 {
		o = opts[0]
	}
	if st == nil {
		st = model.NewState(nil)
	}

	ctrl := ui.Use[editorCtrl](c)
	dark := c.Env().Dark
	ctrl.init(st, o, c.TextSystem(), dark)

	// Observe external mutations made directly to st or st.Buffer between builds.
	st.Sync()
	if st.Rev() != ctrl.lastStateRev || st.Buffer.Version() != ctrl.lastBufVer {
		ctrl.lastStateRev = st.Rev()
		ctrl.lastBufVer = st.Buffer.Version()
		ctrl.blinkResetSeq++
	}

	scrollAxes := ui.ScrollBoth
	if st.Options.SoftWrap {
		scrollAxes = ui.ScrollVertical
	}

	label := st.Options.Label
	if label == "" {
		label = "Code Editor"
	}

	root := ui.Box(c).
		Ref(&ctrl.rootRef).
		Clip(ui.ClipRect).
		Bg(ctrl.theme.Background).
		Focusable().
		Cursor(input.CursorText).
		TextInput(ui.TextInputOpts{
			Client:        &ctrl.ime,
			Purpose:       input.TextPurposeMultiline,
			NoInputMethod: st.Options.NoInputMethod,
		}).
		Access(ui.Access{
			Role:  input.RoleTextField,
			Label: label,
			States: func() input.AccessStates {
				var s input.AccessStates
				if st.Options.ReadOnly {
					s |= input.AccessReadOnly
				}
				return s
			}(),
		}).
		AccessVirtual(&ctrl.access).
		Input(ctrl.buildInput()).
		OnLayout(func(bounds, _ geom.RectF) {
			w, h := float32(bounds.W), float32(bounds.H)
			if math.Abs(float64(w-ctrl.viewportW)) > 0.5 || math.Abs(float64(h-ctrl.viewportH)) > 0.5 {
				prevW, prevH := ctrl.contentW, ctrl.contentH
				ctrl.viewportW = w
				ctrl.viewportH = h
				ctrl.updateLayoutMetrics()
				if math.Abs(float64(ctrl.contentW-prevW)) > 0.5 || math.Abs(float64(ctrl.contentH-prevH)) > 0.5 {
					ctrl.rev.Set(ctrl.rev.Peek() + 1)
				}
				ctrl.canvasRef.RequestDraw()
				ctrl.overlayRef.RequestDraw()
			}
		})
	if o.TestID != "" {
		root = root.TestID(o.TestID)
	}

	root.Body(func() {
		// Layer 1: Single-canvas code viewport (re-paints on scroll/edit with 0 L2 rebuilds).
		ui.Box(c).
			Ref(&ctrl.canvasRef).
			Absolute().
			Inset(ui.Edge{}).
			PassThrough().
			Draw(func(cv *ui.Canvas, rect geom.RectF) {
				ctrl.paintCodeViewport(cv, rect)
			})

		// Layer 2: L1 GPU-bound Scroll container holding virtual content spacer,
		// statically mounted L1 primary caret, and visible mounted blocks/replacements.
		ui.Scope(c, func(c *ui.Ctx) {
			_ = ctrl.rev.Get(c)
			_ = ctrl.mountRangeRev.Get(c)
			ctrl.updateLayoutMetrics()

			ui.Box(c).
				Absolute().
				Inset(ui.Edge{}).
				Scroll(ui.ScrollOpts{
					State: ctrl.scroll,
					Axes:  scrollAxes,
					OnOffset: func(_, _ float32) {
						ctrl.canvasRef.RequestDraw()
						ctrl.overlayRef.RequestDraw()
						ctrl.checkMountedRangeChange()
					},
				}).
				Body(func() {
					ui.Box(c).
						Size(ui.Px(ctrl.contentW), ui.Px(ctrl.contentH)).
						Body(func() {
							// Mounted interactive Blocks & inline Replacements in visible window.
							ctrl.renderVisibleMountedWidgets(c)

							// Statically mounted L1 primary caret (zero L2 rebuilds on blink or glide!).
							focused := ctrl.rootRef.IsFocused(c)
							if focused && !st.Options.ReadOnly {
								cx, cy, ok := ctrl.primaryCaretDocPos()
								if ok {
									reduceMotion := c.Env().Preferences.ReduceMotion
									blinkActive := !o.DisableCaretBlink && !reduceMotion && !ctrl.dragActive && st.PrimarySelection().Empty()
									blinkCh := ui.Tween(c, blinkActive, 1, 0, motion.TweenSpec{
										Duration:  2 * caretBlinkInterval,
										Repeat:    -1,
										CurveKind: motion.CurveStep,
									}, ctrl.blinkResetSeq)

									targetX := ctrl.gutterW + cx
									targetY := cy + 1
									caretW := float32(2)
									caretH := max(ctrl.lineH-2, 10)
									caretCol := ctrl.theme.Caret
									switch st.Options.CursorShape {
									case model.CursorBlock:
										caretW = max(ctrl.charW, 6)
										caretCol = ctrl.theme.Caret.WithAlpha(0.55)
									case model.CursorUnderline:
										caretW = max(ctrl.charW, 6)
										caretH = 2.5
										targetY = cy + ctrl.lineH - 3.5
									}

									caret := ui.Box(c).
										Absolute().
										PassThrough().
										Size(ui.Px(caretW), ui.Px(caretH)).
										Bg(caretCol)

									if o.CaretGlide && !reduceMotion {
										xCh := ui.Spring(c, targetX, ui.SpringSnappy())
										yCh := ui.Spring(c, targetY, ui.SpringSnappy())
										caret.Pos(0, 0).Bind().
											TranslateX(xCh).
											TranslateY(yCh).
											Opacity(blinkCh)
									} else {
										caret.Pos(targetX, targetY).Bind().Opacity(blinkCh)
									}
								}
							}
						})
				})
		})

		// Layer 3: Opaque chrome overlay (Gutter, Sticky Headers, Minimap, ScrollMarks).
		// Rendered after the scroll container so horizontally scrolled code and
		// mounted blocks/carets clip cleanly behind the gutter & minimap!
		ui.Box(c).
			Ref(&ctrl.overlayRef).
			Absolute().
			Inset(ui.Edge{}).
			PassThrough().
			Draw(func(cv *ui.Canvas, rect geom.RectF) {
				ctrl.paintChromeOverlay(cv, rect)
			})

		// Layer 4: Headless interactive overlays (Find/Replace, GoTo, Completion, Hover).
		ui.Scope(c, func(c *ui.Ctx) {
			_ = ctrl.rev.Get(c)
			ctrl.renderOverlays(c)
		})
	})

	return root
}

func isMacPlatform() bool {
	return runtime.GOOS == "darwin"
}

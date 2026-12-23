package view

import (
	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch/gfx/geom"
)

// RevealAlign selects vertical alignment when scrolling a line into view.
type RevealAlign uint8

const (
	RevealNearest RevealAlign = iota
	RevealTop
	RevealCenter
	RevealBottom
)

// EditorController is a zero-value embeddable handle exposing live viewport
// geometry queries and imperative scroll/focus/refresh commands for an Editor.
// Pass via EditorOpts{Controller: &ctrl}.
type EditorController struct {
	ctrl *editorCtrl
}

func (e *EditorController) bind(c *editorCtrl) {
	if e != nil {
		e.ctrl = c
	}
}

// VisibleLines returns the inclusive [first, last] 0-based buffer lines currently
// intersecting the editor viewport.
func (e *EditorController) VisibleLines() (first, last int) {
	if e == nil || e.ctrl == nil || e.ctrl.st == nil {
		return 0, 0
	}
	_, sy := e.ctrl.scrollOffset()
	dm := e.ctrl.displayMap()
	if dm == nil || dm.RowCount() == 0 {
		return 0, 0
	}
	r0, r1 := dm.VisibleRows(sy, sy+max(e.ctrl.viewportH, e.ctrl.lineH))
	if r0 >= r1 {
		return 0, 0
	}
	firstLine := -1
	lastLine := 0
	for i := r0; i < r1; i++ {
		r := dm.Row(i)
		if r.Kind == model.RowText {
			if firstLine < 0 {
				firstLine = r.BufferLine
			}
			lastLine = r.BufferLine
		}
	}
	if firstLine < 0 {
		return 0, 0
	}
	return firstLine, lastLine
}

// LineTop returns the document-space Y coordinate (in DIPs) of 0-based buffer line.
func (e *EditorController) LineTop(line int) float32 {
	if e == nil || e.ctrl == nil || e.ctrl.st == nil {
		return 0
	}
	dm := e.ctrl.displayMap()
	if dm == nil || dm.RowCount() == 0 {
		return 0
	}
	idx := dm.BufferLineToRow(line)
	if idx < 0 || idx >= dm.RowCount() {
		return 0
	}
	return dm.Row(idx).Y
}

// LineHeight returns the editor's active line height in DIPs.
func (e *EditorController) LineHeight() float32 {
	if e == nil || e.ctrl == nil {
		return 20
	}
	return e.ctrl.lineH
}

// ViewportHeight returns the last laid-out viewport height in DIPs.
func (e *EditorController) ViewportHeight() float32 {
	if e == nil || e.ctrl == nil {
		return 0
	}
	return e.ctrl.viewportH
}

// ScrollY returns the current vertical scroll offset in DIPs.
func (e *EditorController) ScrollY() float32 {
	if e == nil || e.ctrl == nil {
		return 0
	}
	_, sy := e.ctrl.scrollOffset()
	return sy
}

// SetScrollY sets the vertical scroll offset in DIPs without rebuilding parent scopes.
func (e *EditorController) SetScrollY(y float32) {
	if e == nil || e.ctrl == nil || e.ctrl.scroll == nil {
		return
	}
	if y < 0 {
		y = 0
	}
	sx, _ := e.ctrl.scrollOffset()
	e.ctrl.scroll.ScrollTo(sx, y)
	e.ctrl.canvasRef.RequestDraw()
	e.ctrl.overlayRef.RequestDraw()
}

// RevealLine scrolls 0-based buffer line into view with the requested alignment.
func (e *EditorController) RevealLine(line int, align RevealAlign) {
	if e == nil || e.ctrl == nil || e.ctrl.st == nil || e.ctrl.scroll == nil {
		return
	}
	top := e.LineTop(line)
	lh := e.ctrl.lineH
	vh := max(e.ctrl.viewportH, lh)
	sy := e.ScrollY()
	switch align {
	case RevealTop:
		e.SetScrollY(top)
	case RevealCenter:
		e.SetScrollY(max(top-(vh-lh)*0.5, 0))
	case RevealBottom:
		e.SetScrollY(max(top+lh-vh, 0))
	default:
		if top < sy {
			e.SetScrollY(top)
		} else if top+lh > sy+vh {
			e.SetScrollY(max(top+lh-vh, 0))
		}
	}
}

// TextRect returns the editor-local bounding rectangle for byte range r.
func (e *EditorController) TextRect(r buffer.Range) (geom.RectF, bool) {
	if e == nil || e.ctrl == nil {
		return geom.RectF{}, false
	}
	nr := r.Normalized()
	return e.ctrl.localRectForByteRange(nr.Start, nr.End)
}

// Focus gives keyboard focus to the bound Editor.
func (e *EditorController) Focus() {
	if e != nil && e.ctrl != nil {
		e.ctrl.rootRef.Focus()
	}
}

// Refresh notifies the Editor that its model.State or Buffer was mutated externally.
func (e *EditorController) Refresh() {
	if e != nil && e.ctrl != nil {
		e.ctrl.notifyChanged(false)
	}
}

package view

import (
	"fmt"

	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

// editorAccess exposes virtual line boxes for visible lines of the editor to
// platform accessibility trees without mounting one L2 Node per buffer line.
type editorAccess struct {
	ctrl *editorCtrl
}

var (
	_ ui.AccessProvider        = (*editorAccess)(nil)
	_ ui.AccessFocusedProvider = (*editorAccess)(nil)
)

func (a *editorAccess) visibleTextRows() []model.DisplayRow {
	if a == nil || a.ctrl == nil || a.ctrl.st == nil {
		return nil
	}
	_, sy := a.ctrl.scrollOffset()
	dm := a.ctrl.displayMap()
	first, last := dm.VisibleRows(sy, sy+max(a.ctrl.viewportH, a.ctrl.lineH*10))
	if first >= last {
		return nil
	}
	out := make([]model.DisplayRow, 0, last-first)
	for i := first; i < last; i++ {
		r := dm.Row(i)
		if r.Kind == model.RowText {
			out = append(out, r)
		}
	}
	return out
}

func (a *editorAccess) AccessChildCount() int {
	return len(a.visibleTextRows())
}

func (a *editorAccess) AccessChild(index int) ui.AccessChild {
	rows := a.visibleTextRows()
	if index < 0 || index >= len(rows) {
		return ui.AccessChild{}
	}
	row := rows[index]
	snap := a.ctrl.st.Snapshot()
	lineText := ""
	if row.BufferLine >= 0 && row.BufferLine < snap.LineCount() {
		lineText = snap.Line(row.BufferLine)
	}
	_, sy := a.ctrl.scrollOffset()
	y := float64(row.Y - sy)
	w := float64(max(a.ctrl.viewportW-a.ctrl.gutterW-a.ctrl.minimapW, 1))
	return ui.AccessChild{
		Access: ui.Access{
			Role:  input.RoleText,
			Label: fmt.Sprintf("Line %d", row.BufferLine+1),
			Value: lineText,
		},
		Bounds: geom.RectF{
			X: float64(a.ctrl.gutterW),
			Y: y,
			W: w,
			H: float64(max(row.Height, a.ctrl.lineH)),
		},
	}
}

func (a *editorAccess) AccessFocusedChild() (int, bool) {
	if a == nil || a.ctrl == nil || a.ctrl.st == nil {
		return 0, false
	}
	snap := a.ctrl.st.Snapshot()
	caretLine := snap.ByteToPos(a.ctrl.st.PrimarySelection().Head).Line
	rows := a.visibleTextRows()
	for i, r := range rows {
		if r.BufferLine == caretLine {
			return i, true
		}
	}
	return 0, false
}

func (a *editorAccess) AccessAction(index int, action input.AccessActionKind, _ input.AccessActionEvent) bool {
	if action != input.AccessFocus && action != input.AccessPress {
		return false
	}
	rows := a.visibleTextRows()
	if index < 0 || index >= len(rows) {
		return false
	}
	snap := a.ctrl.st.Snapshot()
	off := snap.LineStart(rows[index].BufferLine)
	a.ctrl.st.SetSelections(model.Caret(off))
	a.ctrl.notifyChanged(true)
	return true
}

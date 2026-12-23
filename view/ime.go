package view

import (
	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/sys/input"
)

// editorIME adapts a headless model.State to Etch's sys/input.TextInputClient
// using exact O(log N) UTF-16 <-> UTF-8 conversions from buffer.Snapshot.
type editorIME struct {
	ctrl *editorCtrl
}

var _ input.TextInputClient = (*editorIME)(nil)

func (im *editorIME) state() *model.State {
	if im == nil || im.ctrl == nil {
		return nil
	}
	return im.ctrl.st
}

func (im *editorIME) TextForRange(r input.TextRange) (string, input.TextRange) {
	st := im.state()
	if st == nil {
		return "", input.TextRange{}
	}
	snap := st.Snapshot()
	n16 := snap.UTF16Len()
	nr := input.NormalizeTextRange(r)
	if nr.Start > n16 {
		nr.Start = n16
	}
	if nr.End > n16 {
		nr.End = n16
	}
	b0 := snap.UTF16ToByte(nr.Start)
	b1 := snap.UTF16ToByte(nr.End)
	return snap.Slice(b0, b1), nr
}

func (im *editorIME) Selection() input.TextSelection {
	st := im.state()
	if st == nil {
		return input.TextSelection{}
	}
	snap := st.Snapshot()
	sel := st.PrimarySelection()
	start := snap.ByteToUTF16(sel.Start())
	end := snap.ByteToUTF16(sel.End())
	return input.TextSelection{
		Range:    input.TextRange{Start: start, End: end},
		Reversed: sel.Head < sel.Anchor,
	}
}

func (im *editorIME) MarkedRange() (input.TextRange, bool) {
	st := im.state()
	if st == nil {
		return input.TextRange{}, false
	}
	mr, ok := st.MarkedRange()
	if !ok {
		return input.TextRange{}, false
	}
	snap := st.Snapshot()
	return input.TextRange{
		Start: snap.ByteToUTF16(mr.Start),
		End:   snap.ByteToUTF16(mr.End),
	}, true
}

func (im *editorIME) ReplaceText(r *input.TextRange, text string) {
	st := im.state()
	if st == nil || st.Options.ReadOnly {
		return
	}
	snap := st.Snapshot()
	var start, end int
	if r != nil {
		nr := input.NormalizeTextRange(*r)
		start = snap.UTF16ToByte(nr.Start)
		end = snap.UTF16ToByte(nr.End)
	} else if mr, ok := st.MarkedRange(); ok {
		start, end = mr.Start, mr.End
	} else {
		sel := st.PrimarySelection()
		start, end = sel.Start(), sel.End()
	}
	st.SetMarkedRange(buffer.Range{}, false)
	st.SetSelections(model.Selection{Anchor: start, Head: end})
	st.InsertText(text)
	im.ctrl.notifyChanged(true)
}

func (im *editorIME) SetMarkedText(r *input.TextRange, text string, sel input.TextRange) {
	st := im.state()
	if st == nil || st.Options.ReadOnly {
		return
	}
	snap := st.Snapshot()
	var start, end int
	if r != nil {
		nr := input.NormalizeTextRange(*r)
		start = snap.UTF16ToByte(nr.Start)
		end = snap.UTF16ToByte(nr.End)
	} else if mr, ok := st.MarkedRange(); ok {
		start, end = mr.Start, mr.End
	} else {
		cur := st.PrimarySelection()
		start, end = cur.Start(), cur.End()
	}

	_ = st.Buffer.Edit(buffer.Edit{Start: start, End: end, Text: text})
	st.Sync()

	if len(text) == 0 {
		st.SetMarkedRange(buffer.Range{}, false)
		st.SetSelections(model.Caret(start))
	} else {
		st.SetMarkedRange(buffer.Range{Start: start, End: start + len(text)}, true)
		selStartByte := input.UTF16ByteOffset(text, sel.Start)
		selEndByte := input.UTF16ByteOffset(text, sel.End)
		st.SetSelections(model.Selection{
			Anchor: start + selStartByte,
			Head:   start + selEndByte,
		})
	}
	im.ctrl.notifyChanged(true)
}

func (im *editorIME) UnmarkText() {
	st := im.state()
	if st == nil {
		return
	}
	st.SetMarkedRange(buffer.Range{}, false)
	im.ctrl.notifyChanged(false)
}

func (im *editorIME) BoundsForRange(r input.TextRange) (geom.RectF, input.TextRange, bool) {
	st := im.state()
	if st == nil || im.ctrl == nil {
		return geom.RectF{}, r, false
	}
	snap := st.Snapshot()
	nr := input.NormalizeTextRange(r)
	b0 := snap.UTF16ToByte(nr.Start)
	b1 := snap.UTF16ToByte(nr.End)
	rect, ok := im.ctrl.localRectForByteRange(b0, b1)
	return rect, nr, ok
}

func (im *editorIME) IndexForPoint(x, y float64) (int, bool) {
	st := im.state()
	if st == nil || im.ctrl == nil {
		return 0, false
	}
	off, ok := im.ctrl.byteOffsetForLocalPoint(float32(x), float32(y))
	if !ok {
		return 0, false
	}
	return st.Snapshot().ByteToUTF16(off), true
}

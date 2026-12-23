package view

import (
	"unicode"
	"unicode/utf8"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch/sys/input"
	"ekesti.dev/etch/ui"
)

func (ctrl *editorCtrl) buildInput() ui.Input {
	return ui.Input{
		OnPointerDown: func(ev *ui.InputEvent) {
			ctrl.handlePointerDown(ev)
		},
		OnPointerMove: func(ev *ui.InputEvent) {
			ctrl.handlePointerMove(ev)
		},
		OnPointerUp: func(ev *ui.InputEvent) {
			ctrl.handlePointerUp(ev)
		},
		OnPointerCancel: func(ev *ui.InputEvent) {
			ctrl.dragActive = false
			ctrl.minimapDrag = false
			ev.ReleaseCapture()
		},
		OnKeyDown: func(ev *ui.InputEvent) {
			ctrl.handleKeyDown(ev)
		},
		OnTextInput: func(ev *ui.InputEvent) {
			ctrl.handleTextInput(ev)
		},
	}
}

func (ctrl *editorCtrl) handlePointerDown(ev *ui.InputEvent) {
	if ctrl.st == nil {
		return
	}
	if ev.Button == input.ButtonSecondary {
		ctrl.rootRef.Focus()
		if ctrl.opts.OnContextMenu != nil {
			if off, ok := ctrl.byteOffsetForLocalPoint(ev.LocalX, ev.LocalY); ok {
				ctrl.opts.OnContextMenu(off, ctrl.st.Snapshot().ByteToPos(off), ev.LocalX, ev.LocalY)
				ev.StopPropagation()
			}
		}
		return
	}
	if ev.Button != input.ButtonPrimary {
		return
	}
	ctrl.rootRef.Focus()
	ev.SetCapture()

	// 1. Minimap click/drag.
	if ctrl.opts.ShowMinimap && ctrl.minimapW > 0 && ev.LocalX >= ctrl.viewportW-ctrl.minimapW {
		ctrl.minimapDrag = true
		ctrl.jumpMinimap(ev.LocalY)
		ev.StopPropagation()
		return
	}

	// 2. Gutter click (fold chevron or line selection).
	if ctrl.gutterW > 0 && ev.LocalX < ctrl.gutterW {
		_, sy := ctrl.scrollOffset()
		dm := ctrl.displayMap()
		rowIdx := dm.RowAtY(max(ev.LocalY+sy, 0))
		if rowIdx >= 0 && rowIdx < dm.RowCount() {
			row := dm.Row(rowIdx)
			line := row.BufferLine
			// Fold chevron zone is rightmost 16px of gutter.
			if !ctrl.st.Options.NoFolding && ev.LocalX >= ctrl.gutterW-18 {
				if ctrl.st.ToggleFoldAt(line) {
					ctrl.notifyChanged(false)
					ev.StopPropagation()
					return
				}
			}
			if ctrl.opts.OnGutterClick != nil {
				ctrl.opts.OnGutterClick(line, ev.Mods)
			}
			// Select full line.
			snap := ctrl.st.Snapshot()
			s, e := snap.LineRange(line)
			if e < snap.Len() {
				e++ // include trailing '\n'
			}
			ctrl.st.SetSelections(model.Selection{Anchor: s, Head: e})
			ctrl.notifyChanged(false)
		}
		ev.StopPropagation()
		return
	}

	// 3. Code viewport click.
	off, ok := ctrl.byteOffsetForLocalPoint(ev.LocalX, ev.LocalY)
	if !ok {
		return
	}

	// Forward pointer down to OnInput (e.g., modal hook).
	if ctrl.st.OnInput != nil {
		mev := model.InputEvent{
			Kind:   model.InputPointerDown,
			Mods:   toModelMods(ev.Mods),
			Clicks: ev.Clicks,
			X:      ev.LocalX,
			Y:      ev.LocalY,
		}
		if ctrl.st.OnInput(mev) {
			ctrl.notifyChanged(true)
			ev.StopPropagation()
			return
		}
	}

	// Alt/Option+Click: add a multi-cursor caret.
	if ev.Mods&input.ModAlt != 0 {
		sels := append(ctrl.st.Selections(), model.Caret(off))
		ctrl.st.SetSelections(sels...)
		ctrl.notifyChanged(false)
		ev.StopPropagation()
		return
	}

	// Cmd/Ctrl+Click: DocumentLink -> OnDefinition -> fallback multi-cursor caret.
	primaryMod := input.ModCtrl
	if isMacPlatform() {
		primaryMod = input.ModSuper
	}
	if ev.Mods&primaryMod != 0 {
		for _, dl := range ctrl.st.DocumentLinks {
			if off >= dl.Start && off < dl.End {
				if ctrl.opts.OnLinkClick != nil {
					ctrl.opts.OnLinkClick(dl)
				}
				ev.StopPropagation()
				return
			}
		}
		if ctrl.opts.OnDefinition != nil {
			ctrl.opts.OnDefinition(off, ctrl.st.Snapshot().ByteToPos(off))
			ev.StopPropagation()
			return
		}
		sels := append(ctrl.st.Selections(), model.Caret(off))
		ctrl.st.SetSelections(sels...)
		ctrl.notifyChanged(false)
		ev.StopPropagation()
		return
	}

	ctrl.dragActive = true
	ctrl.dragAnchor = off
	snap := ctrl.st.Snapshot()

	switch {
	case ev.Clicks >= 3:
		ctrl.dragMode = 2
		pos := snap.ByteToPos(off)
		s, e := snap.LineRange(pos.Line)
		if e < snap.Len() {
			e++
		}
		ctrl.st.SetSelections(model.Selection{Anchor: s, Head: e})
	case ev.Clicks == 2:
		ctrl.dragMode = 1
		s, e := wordBoundsAt(snap, off)
		ctrl.st.SetSelections(model.Selection{Anchor: s, Head: e})
	default:
		ctrl.dragMode = 0
		if ev.Mods&input.ModShift != 0 {
			cur := ctrl.st.PrimarySelection()
			ctrl.st.SetSelections(model.Selection{Anchor: cur.Anchor, Head: off})
		} else {
			ctrl.st.SetSelections(model.Caret(off))
		}
	}
	ctrl.notifyChanged(true)
	ev.StopPropagation()
}

func (ctrl *editorCtrl) handlePointerMove(ev *ui.InputEvent) {
	if ctrl.st == nil {
		return
	}
	if ctrl.minimapDrag {
		ctrl.jumpMinimap(ev.LocalY)
		ev.StopPropagation()
		return
	}
	if ctrl.dragActive {
		off, ok := ctrl.byteOffsetForLocalPoint(ev.LocalX, ev.LocalY)
		if !ok {
			return
		}
		snap := ctrl.st.Snapshot()
		switch ctrl.dragMode {
		case 2:
			aLine := snap.ByteToPos(ctrl.dragAnchor).Line
			bLine := snap.ByteToPos(off).Line
			lo, hi := min(aLine, bLine), max(aLine, bLine)
			s, _ := snap.LineRange(lo)
			_, e := snap.LineRange(hi)
			if e < snap.Len() {
				e++
			}
			ctrl.st.SetSelections(model.Selection{Anchor: s, Head: e})
		case 1:
			as, ae := wordBoundsAt(snap, ctrl.dragAnchor)
			bs, be := wordBoundsAt(snap, off)
			if off >= ctrl.dragAnchor {
				ctrl.st.SetSelections(model.Selection{Anchor: as, Head: be})
			} else {
				ctrl.st.SetSelections(model.Selection{Anchor: ae, Head: bs})
			}
		default:
			ctrl.st.SetSelections(model.Selection{Anchor: ctrl.dragAnchor, Head: off})
		}
		ctrl.notifyChanged(true)
		ev.StopPropagation()
		return
	}

	if ctrl.opts.OnHover != nil && ev.LocalX >= ctrl.gutterW && ev.LocalX < ctrl.viewportW-ctrl.minimapW {
		if off, ok := ctrl.byteOffsetForLocalPoint(ev.LocalX, ev.LocalY); ok {
			pos := ctrl.st.Snapshot().ByteToPos(off)
			ctrl.opts.OnHover(off, pos, ev.LocalX, ev.LocalY)
		}
	}
}

func (ctrl *editorCtrl) handlePointerUp(ev *ui.InputEvent) {
	if ctrl.dragActive || ctrl.minimapDrag {
		ctrl.dragActive = false
		ctrl.minimapDrag = false
		ev.ReleaseCapture()
		ev.StopPropagation()
	}
}

func (ctrl *editorCtrl) jumpMinimap(localY float32) {
	if ctrl.scroll == nil || ctrl.viewportH <= 0 || ctrl.contentH <= 0 {
		return
	}
	frac := max(min(localY/ctrl.viewportH, 1), 0)
	targetY := max(frac*ctrl.contentH-ctrl.viewportH*0.5, 0)
	sx, _ := ctrl.scrollOffset()
	ctrl.scroll.ScrollTo(sx, targetY)
	ctrl.canvasRef.RequestDraw()
	ctrl.overlayRef.RequestDraw()
}

func (ctrl *editorCtrl) handleKeyDown(ev *ui.InputEvent) {
	if ctrl.st == nil {
		return
	}
	keyName := mapInputKey(ev.Key)
	if keyName == "" {
		return
	}

	// Completion navigation intercepts Up/Down/Enter/Tab/Escape while open.
	if ctrl.st.Completion.Open {
		switch keyName {
		case "Down":
			ctrl.st.Completion.Move(1)
			ctrl.notifyChanged(false)
			ev.StopPropagation()
			ev.PreventDefault()
			return
		case "Up":
			ctrl.st.Completion.Move(-1)
			ctrl.notifyChanged(false)
			ev.StopPropagation()
			ev.PreventDefault()
			return
		case "Enter", "Tab":
			if ctrl.st.AcceptCompletion() {
				ctrl.notifyChanged(true)
				ev.StopPropagation()
				ev.PreventDefault()
				return
			}
		case "Escape":
			ctrl.st.Completion.Dismiss()
			ctrl.notifyChanged(false)
			ev.StopPropagation()
			ev.PreventDefault()
			return
		}
	}

	mev := model.InputEvent{
		Kind: model.InputKeyDown,
		Key:  keyName,
		Mods: toModelMods(ev.Mods),
		Text: ev.Text,
	}
	if ctrl.st.HandleInput(mev, isMacPlatform()) {
		ctrl.notifyChanged(true)
		ev.StopPropagation()
		ev.PreventDefault()
	}
}

func (ctrl *editorCtrl) handleTextInput(ev *ui.InputEvent) {
	if ctrl.st == nil || ev.Text == "" {
		return
	}
	if mr, ok := ctrl.st.MarkedRange(); ok {
		ctrl.st.SetMarkedRange(buffer.Range{}, false)
		ctrl.st.SetSelections(model.Selection{Anchor: mr.Start, Head: mr.End})
		if ctrl.st.InsertText(ev.Text) {
			ctrl.notifyChanged(true)
			ev.StopPropagation()
			ev.PreventDefault()
		}
		return
	}
	mev := model.InputEvent{
		Kind: model.InputText,
		Text: ev.Text,
		Mods: toModelMods(ev.Mods),
	}
	if ctrl.st.HandleInput(mev, isMacPlatform()) {
		ctrl.notifyChanged(true)
		ev.StopPropagation()
		ev.PreventDefault()
	}
}

func toModelMods(m input.Modifiers) model.ModMask {
	var out model.ModMask
	if m&input.ModShift != 0 {
		out |= model.ModShift
	}
	if m&input.ModCtrl != 0 {
		out |= model.ModCtrl
	}
	if m&input.ModAlt != 0 {
		out |= model.ModAlt
	}
	if m&input.ModSuper != 0 {
		out |= model.ModSuper
	}
	return out
}

func mapInputKey(k input.Key) string {
	switch k {
	case input.KeyLeft:
		return "Left"
	case input.KeyRight:
		return "Right"
	case input.KeyUp:
		return "Up"
	case input.KeyDown:
		return "Down"
	case input.KeyHome:
		return "Home"
	case input.KeyEnd:
		return "End"
	case input.KeyPageUp:
		return "PageUp"
	case input.KeyPageDown:
		return "PageDown"
	case input.KeyEnter:
		return "Enter"
	case input.KeyTab:
		return "Tab"
	case input.KeyBackspace:
		return "Backspace"
	case input.KeyDelete:
		return "Delete"
	case input.KeyEscape:
		return "Escape"
	case input.KeySpace:
		return "Space"
	case input.KeyBracketLeft:
		return "["
	case input.KeyBracketRight:
		return "]"
	case input.KeySlash:
		return "/"
	case input.KeyMinus:
		return "-"
	case input.KeyEqual:
		return "="
	case input.KeyComma:
		return ","
	case input.KeyPeriod:
		return "."
	case input.KeySemicolon:
		return ";"
	}
	if k >= input.KeyA && k <= input.KeyZ {
		return string(rune('a' + (k - input.KeyA)))
	}
	if k >= input.Key0 && k <= input.Key9 {
		return string(rune('0' + (k - input.Key0)))
	}
	return ""
}

func wordBoundsAt(snap buffer.Snapshot, off int) (int, int) {
	pos := snap.ByteToPos(off)
	lineStart := snap.LineStart(pos.Line)
	line := snap.Line(pos.Line)
	if line == "" {
		return lineStart, lineStart
	}
	col := min(pos.Col, len(line))
	if col == len(line) && col > 0 {
		_, sz := utf8.DecodeLastRuneInString(line)
		col -= sz
	}
	r, sz := utf8.DecodeRuneInString(line[col:])
	isWord := func(ch rune) bool { return ch == '_' || unicode.IsLetter(ch) || unicode.IsDigit(ch) }
	target := isWord(r)
	s := col
	for s > 0 {
		pr, psz := utf8.DecodeLastRuneInString(line[:s])
		if isWord(pr) != target {
			break
		}
		s -= psz
	}
	e := col + sz
	for e < len(line) {
		nr, nsz := utf8.DecodeRuneInString(line[e:])
		if isWord(nr) != target {
			break
		}
		e += nsz
	}
	return lineStart + s, lineStart + e
}

package view

import (
	"fmt"
	"math"
	"strings"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch/gfx/geom"
	"ekesti.dev/etch/ui"
)

// paintCodeViewport renders only the visible display rows in [scrollY, scrollY+viewportH]
// onto a single GPU canvas. Runs directly at 120 Hz via RequestDraw without L2 rebuilds.
func (ctrl *editorCtrl) paintCodeViewport(cv *ui.Canvas, rect geom.RectF) {
	if ctrl.st == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	snap := ctrl.st.Snapshot()
	dm := ctrl.displayMap()
	if dm == nil {
		return
	}

	sx, sy := ctrl.scrollOffset()
	codeX := float32(rect.X) + ctrl.gutterW
	codeY := float32(rect.Y)
	codeW := max(float32(rect.W)-ctrl.gutterW-ctrl.minimapW, 0)
	codeH := float32(rect.H)
	if codeW <= 0 {
		return
	}

	cv.PushClip(geom.RectF{
		X: float64(codeX),
		Y: float64(codeY),
		W: float64(codeW),
		H: float64(codeH),
	})
	defer cv.PopClip()

	// Column wrap guides (e.g., 80 / 100 / 120 character rulers).
	for _, guideCol := range ctrl.st.Options.WrapGuides {
		if guideCol <= 0 {
			continue
		}
		gx := float32(math.Round(float64(codeX + codePadLeft + float32(guideCol)*ctrl.charW - sx)))
		if gx >= codeX && gx < codeX+codeW {
			cv.FillRect(geom.RectF{
				X: float64(gx),
				Y: float64(codeY),
				W: 1,
				H: float64(codeH),
			}, ctrl.theme.IndentGuide)
		}
	}

	first, last := dm.VisibleRows(sy, sy+codeH)
	primaryPos := snap.ByteToPos(ctrl.st.PrimarySelection().Head)
	sels := ctrl.st.Selections()
	openBr, closeBr, hasBracket := ctrl.st.MatchedBrackets(snap)
	markedRange, hasMarked := ctrl.st.MarkedRange()

	// Precompute find matches visible check.
	findMatches := ctrl.st.Find.Matches
	findActive := ctrl.st.Find.Active

	for i := first; i < last; i++ {
		row := dm.Row(i)
		rowY := codeY + row.Y - sy
		if row.Kind == model.RowBlock {
			continue
		}

		lineIdx := row.BufferLine
		lineStart := snap.LineStart(lineIdx)
		lineText := snap.Line(lineIdx)
		segStart := min(row.WrapStart, len(lineText))
		segEnd := min(row.WrapEnd, len(lineText))
		segText := lineText[segStart:segEnd]
		segByteStart := lineStart + segStart
		segByteEnd := lineStart + segEnd
		indentPx := float32(row.WrapIndent) * ctrl.charW
		textX := codeX + codePadLeft + indentPx - sx

		// 1. Active line highlight.
		if ctrl.st.Options.HighlightActiveLine && lineIdx == primaryPos.Line {
			cv.FillRect(geom.RectF{
				X: float64(codeX),
				Y: float64(rowY),
				W: float64(codeW),
				H: float64(row.Height),
			}, ctrl.theme.ActiveLineBg)
		}

		// 2. Semantic LineBackgrounds.
		for _, lb := range ctrl.st.LineBackgrounds {
			if lineIdx >= lb.First && lineIdx <= lb.Last {
				cv.FillRect(geom.RectF{
					X: float64(codeX),
					Y: float64(rowY),
					W: float64(codeW),
					H: float64(row.Height),
				}, ctrl.theme.RoleColor(lb.Role, lb.RGBA))
			}
		}

		// Helper to compute pixel [x0, x1) for a byte range intersecting this row segment.
		rangePixels := func(b0, b1 int) (float32, float32, bool) {
			if b1 <= segByteStart || b0 > segByteEnd {
				return 0, 0, false
			}
			c0 := max(b0-segByteStart, 0)
			c1 := min(b1-segByteStart, len(segText))
			x0 := textX + ctrl.segXForCol(segByteStart, segText, c0)
			x1 := textX + ctrl.segXForCol(segByteStart, segText, c1)
			if b1 > segByteEnd && row.WrapEnd >= len(lineText) {
				// Extend slightly past EOL to show newline selection.
				x1 += ctrl.charW * 0.5
			}
			if x1 <= x0 {
				return 0, 0, false
			}
			return x0, x1, true
		}

		// 3. Semantic TextBackgrounds.
		for _, tb := range ctrl.st.TextBackgrounds {
			if x0, x1, ok := rangePixels(tb.Start, tb.End); ok {
				cv.FillRoundedRect(geom.RectF{
					X: float64(x0),
					Y: float64(rowY + 1),
					W: float64(x1 - x0),
					H: float64(max(row.Height-2, 4)),
				}, [4]float32{2, 2, 2, 2}, ctrl.theme.RoleColor(tb.Role, tb.RGBA))
			}
		}

		// 4. Find match highlights.
		if ctrl.st.Find.Open && len(findMatches) > 0 {
			for mi, m := range findMatches {
				if m.End <= segByteStart {
					continue
				}
				if m.Start > segByteEnd {
					break
				}
				if x0, x1, ok := rangePixels(m.Start, m.End); ok {
					col := ctrl.theme.FindMatchBg
					if mi == findActive {
						col = ctrl.theme.FindActiveBg
					}
					cv.FillRoundedRect(geom.RectF{
						X: float64(x0),
						Y: float64(rowY + 1),
						W: float64(x1 - x0),
						H: float64(max(row.Height-2, 4)),
					}, [4]float32{2, 2, 2, 2}, col)
				}
			}
		}

		// 5. Matched bracket pair highlights.
		if hasBracket {
			for _, br := range [2]buffer.Range{openBr, closeBr} {
				if x0, x1, ok := rangePixels(br.Start, br.End); ok {
					r := geom.RectF{
						X: float64(x0),
						Y: float64(rowY + 1),
						W: float64(max(x1-x0, ctrl.charW)),
						H: float64(max(row.Height-2, 4)),
					}
					cv.FillRect(r, ctrl.theme.BracketMatchBg)
					cv.Border(r, [4]float32{2, 2, 2, 2}, 1, ctrl.theme.BracketMatchEdge)
				}
			}
		}

		// 6. Multi-cursor selections.
		for _, sel := range sels {
			if sel.Empty() {
				continue
			}
			if x0, x1, ok := rangePixels(sel.Start(), sel.End()); ok {
				cv.FillRect(geom.RectF{
					X: float64(x0),
					Y: float64(rowY),
					W: float64(x1 - x0),
					H: float64(row.Height),
				}, ctrl.theme.SelectionBg)
			}
		}

		// 7. Indent guides.
		if !ctrl.opts.HideIndentGuides && row.WrapIndex == 0 && len(lineText) > 0 {
			ctrl.paintIndentGuides(cv, lineText, textX, rowY, row.Height)
		}

		// 8. Syntax-colored text line via Canvas.DrawTextColored (splitting around inline Replacements).
		if segText != "" {
			ctrl.tokScratch = ctrl.st.LineTokens(snap, lineIdx, ctrl.tokScratch[:0])
			if segStart > 0 {
				adj := ctrl.tokScratch[:0]
				for _, t := range ctrl.tokScratch {
					ts, te := int(t.Start), int(t.End)
					if te <= segStart || ts >= segEnd {
						continue
					}
					adj = append(adj, syntax.Token{
						Start: uint32(max(ts-segStart, 0)),
						End:   uint32(min(te-segStart, len(segText))),
						Kind:  t.Kind,
					})
				}
				ctrl.tokScratch = adj
			}
			textY := rowY + max((row.Height-ctrl.theme.Font.FontSize()*1.2)*0.5, 0)
			ctrl.paintSegTextWithReplacements(cv, segByteStart, segText, ctrl.tokScratch, textX, textY)
		}

		// 9. Optional invisible whitespace indicators (All / Selection / Trailing).
		wsMode := ctrl.st.Options.Whitespace
		if wsMode == model.WhitespaceNone && ctrl.opts.ShowWhitespace {
			wsMode = model.WhitespaceAll
		}
		if wsMode != model.WhitespaceNone && segText != "" {
			ctrl.paintWhitespaceMode(cv, wsMode, segByteStart, segText, sels, textX, rowY, row.Height)
		}

		// 10. Inline DocumentLink underlines.
		for _, dl := range ctrl.st.DocumentLinks {
			if x0, x1, ok := rangePixels(dl.Start, dl.End); ok {
				uy := rowY + row.Height - 2
				cv.Line([2]float32{x0, uy}, [2]float32{x1, uy}, 1, ctrl.theme.Link)
			}
		}

		// 11. Diagnostic squiggles.
		for _, diag := range ctrl.st.Diagnostics {
			if x0, x1, ok := rangePixels(diag.Start, diag.End); ok {
				paintSquiggle(cv, x0, max(x1, x0+ctrl.charW), rowY+row.Height-2, ctrl.theme.SeverityColor(diag.Severity))
			}
		}

		// 12. IME marked composition underline.
		if hasMarked {
			if x0, x1, ok := rangePixels(markedRange.Start, markedRange.End); ok {
				uy := rowY + row.Height - 1.5
				cv.Line([2]float32{x0, uy}, [2]float32{x1, uy}, 1.5, ctrl.theme.MarkedUnderline)
			}
		}

		// End-of-line virtual decorations (only on last wrapped row of buffer line).
		if row.WrapEnd >= len(lineText) {
			eolX := textX + ctrl.segXForCol(segByteStart, segText, len(segText))

			// 13. Inline inlays on this line.
			for _, inl := range ctrl.st.Inlays() {
				if inl.Offset >= segByteStart && inl.Offset <= segByteEnd {
					ix := textX + ctrl.segXForCol(segByteStart, segText, inl.Offset-segByteStart)
					if inl.Offset == segByteEnd {
						ix = eolX + 6
						eolX += float32(len(inl.Text))*ctrl.charW*0.85 + 14
					}
					ctrl.paintPill(cv, ix, rowY+2, max(row.Height-4, 12), inl.Text, ctrl.theme.InlayBg, ctrl.theme.InlayFg)
				}
			}

			// 14. Fold ellipsis pill ("··· N lines").
			if row.FoldedEnd > lineIdx {
				hidden := row.FoldedEnd - lineIdx
				badge := fmt.Sprintf("... %d", hidden)
				ctrl.paintPill(cv, eolX+8, rowY+2, max(row.Height-4, 12), badge, ctrl.theme.FoldBadgeBg, ctrl.theme.FoldBadgeFg)
				eolX += float32(len(badge))*ctrl.charW + 20
			}

			// 15. TrailingText (e.g., inline git blame / diagnostic summary).
			for _, tt := range ctrl.st.TrailingTexts {
				if tt.Line == lineIdx && tt.Text != "" {
					if lay := ctrl.cache.get(ctrl.ts, tt.Text, ctrl.theme.Font); lay != nil {
						ty := rowY + max((row.Height-ctrl.theme.Font.FontSize()*1.2)*0.5, 0)
						cv.DrawText(eolX+16, ty, lay, ctrl.theme.RoleColor(tt.Role, tt.RGBA))
					}
				}
			}
		}
	}

	// 16. Secondary carets (primary caret is the L1 statically mounted node).
	if len(sels) > 1 && !ctrl.st.Options.ReadOnly {
		primary := ctrl.st.PrimarySelection()
		for _, sel := range sels {
			if sel == primary {
				continue
			}
			cx, cy, ok := ctrl.docPosForByteOffset(snap, sel.Head)
			if !ok {
				continue
			}
			y := codeY + cy - sy
			if y+ctrl.lineH < codeY || y > codeY+codeH {
				continue
			}
			cw := float32(2)
			ch := max(ctrl.lineH-2, 10)
			cyOff := float32(1)
			col := ctrl.theme.Caret.WithAlpha(0.85)
			switch ctrl.st.Options.CursorShape {
			case model.CursorBlock:
				cw = max(ctrl.charW, 6)
				col = ctrl.theme.Caret.WithAlpha(0.45)
			case model.CursorUnderline:
				cw = max(ctrl.charW, 6)
				ch = 2.5
				cyOff = ctrl.lineH - 3.5
			}
			cv.FillRect(geom.RectF{
				X: float64(codeX + cx - sx),
				Y: float64(y + cyOff),
				W: float64(cw),
				H: float64(ch),
			}, col)
		}
	}
}

// paintChromeOverlay paints the opaque gutter, sticky headers, minimap, and
// overview scroll marks above the scrolled code layer.
func (ctrl *editorCtrl) paintChromeOverlay(cv *ui.Canvas, rect geom.RectF) {
	if ctrl.st == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	snap := ctrl.st.Snapshot()
	dm := ctrl.displayMap()
	if dm == nil {
		return
	}

	sx, sy := ctrl.scrollOffset()
	rx, ry := float32(rect.X), float32(rect.Y)
	rw, rh := float32(rect.W), float32(rect.H)

	// 1. Opaque Gutter (line numbers, fold chevrons, semantic GutterMarks).
	if ctrl.gutterW > 0 {
		cv.PushClip(geom.RectF{X: float64(rx), Y: float64(ry), W: float64(ctrl.gutterW), H: float64(rh)})
		cv.FillRect(geom.RectF{X: float64(rx), Y: float64(ry), W: float64(ctrl.gutterW), H: float64(rh)}, ctrl.theme.GutterBg)
		cv.Line(
			[2]float32{rx + ctrl.gutterW - 0.5, ry},
			[2]float32{rx + ctrl.gutterW - 0.5, ry + rh},
			1, ctrl.theme.GutterBorder,
		)

		first, last := dm.VisibleRows(sy, sy+rh)
		primaryLine := snap.ByteToPos(ctrl.st.PrimarySelection().Head).Line

		// Index gutter marks by line for O(1) lookup.
		var markByLine map[int][]model.GutterMark
		if len(ctrl.st.GutterMarks) > 0 {
			markByLine = make(map[int][]model.GutterMark, len(ctrl.st.GutterMarks))
			for _, m := range ctrl.st.GutterMarks {
				markByLine[m.Line] = append(markByLine[m.Line], m)
			}
		}

		numStyle := ctrl.theme.Font
		numStyle.Size = max(ctrl.theme.Font.FontSize()-1, 10)

		for i := first; i < last; i++ {
			row := dm.Row(i)
			if row.Kind != model.RowText || row.WrapIndex > 0 {
				continue
			}
			lineIdx := row.BufferLine
			rowY := ry + row.Y - sy

			// Semantic gutter marks (git diff bars, deleted triangles, bookmarks, dots).
			if marks := markByLine[lineIdx]; len(marks) > 0 {
				for _, m := range marks {
					col := ctrl.theme.RoleColor(m.Role, m.RGBA)
					switch m.Kind {
					case model.GutterMarkBar:
						cv.FillRect(geom.RectF{
							X: float64(rx + 2),
							Y: float64(rowY + 1),
							W: 3,
							H: float64(max(row.Height-2, 4)),
						}, col)
					case model.GutterMarkDeletedTriangle:
						cv.FillRect(geom.RectF{
							X: float64(rx + 1),
							Y: float64(rowY),
							W: 6,
							H: 2.5,
						}, col)
					default:
						cv.FillCircle(rx+7, rowY+row.Height*0.5, 3.5, col)
					}
				}
			}

			// Line numbers.
			if ctrl.st.Options.LineNumbers != model.LineNumbersOff {
				num := lineIdx + 1
				if ctrl.st.Options.LineNumbers == model.LineNumbersRelative && lineIdx != primaryLine {
					num = int(math.Abs(float64(lineIdx - primaryLine)))
				}
				s := fmt.Sprintf("%d", num)
				col := ctrl.theme.GutterFg
				if lineIdx == primaryLine {
					col = ctrl.theme.GutterActiveFg
				}
				if lay := ctrl.cache.get(ctrl.ts, s, numStyle); lay != nil {
					w := float32(len(s)) * ctrl.charW * 0.92
					foldPad := float32(16)
					if ctrl.st.Options.NoFolding {
						foldPad = 6
					}
					nx := rx + ctrl.gutterW - foldPad - w - 4
					ny := rowY + max((row.Height-numStyle.FontSize()*1.2)*0.5, 0)
					cv.DrawText(nx, ny, lay, col)
				}
			}

			// Fold chevron.
			if !ctrl.st.Options.NoFolding && (row.FoldedEnd > lineIdx || ctrl.st.HasFoldableAt(lineIdx)) {
				cx := rx + ctrl.gutterW - 9
				cy := rowY + row.Height*0.5
				col := ctrl.theme.GutterFg
				if row.FoldedEnd > lineIdx {
					// Right-pointing chevron (collapsed).
					col = ctrl.theme.GutterActiveFg
					cv.Line([2]float32{cx - 2, cy - 3.5}, [2]float32{cx + 2, cy}, 1.3, col)
					cv.Line([2]float32{cx + 2, cy}, [2]float32{cx - 2, cy + 3.5}, 1.3, col)
				} else {
					// Down-pointing chevron (expanded).
					cv.Line([2]float32{cx - 3.5, cy - 1.5}, [2]float32{cx, cy + 2}, 1.3, col)
					cv.Line([2]float32{cx, cy + 2}, [2]float32{cx + 3.5, cy - 1.5}, 1.3, col)
				}
			}
		}
		cv.PopClip()
	}

	// 2. Sticky Headers pinned at top of viewport.
	if ctrl.opts.StickyHeaders > 0 && sy > ctrl.lineH*0.5 {
		topRow := dm.RowAtY(sy)
		if topRow >= 0 && topRow < dm.RowCount() {
			topLine := dm.Row(topRow).BufferLine
			headers := ctrl.st.StickyHeaders(topLine, ctrl.opts.StickyHeaders)
			if len(headers) > 0 {
				stickyH := float32(len(headers)) * ctrl.lineH
				cv.FillRect(geom.RectF{
					X: float64(rx),
					Y: float64(ry),
					W: float64(rw - ctrl.minimapW),
					H: float64(stickyH),
				}, ctrl.theme.StickyBg)
				for idx, hl := range headers {
					hy := ry + float32(idx)*ctrl.lineH
					lineText := snap.Line(hl)
					if lay := ctrl.cache.get(ctrl.ts, lineText, ctrl.theme.Font); lay != nil {
						ctrl.tokScratch = ctrl.st.LineTokens(snap, hl, ctrl.tokScratch[:0])
						ctrl.spanScratch = tokensToColorSpans(lineText, ctrl.tokScratch, &ctrl.theme, ctrl.spanScratch[:0])
						ty := hy + max((ctrl.lineH-ctrl.theme.Font.FontSize()*1.2)*0.5, 0)
						cv.DrawTextColored(rx+ctrl.gutterW+codePadLeft-sx, ty, lay, ctrl.theme.Foreground, ctrl.spanScratch)
					}
				}
				cv.Line(
					[2]float32{rx, ry + stickyH - 0.5},
					[2]float32{rx + rw - ctrl.minimapW, ry + stickyH - 0.5},
					1, ctrl.theme.StickyBorder,
				)
			}
		}
	}

	// 3. Minimap & Overview ScrollMarks.
	if ctrl.minimapW > 0 {
		mx := rx + rw - ctrl.minimapW
		cv.FillRect(geom.RectF{
			X: float64(mx),
			Y: float64(ry),
			W: float64(ctrl.minimapW),
			H: float64(rh),
		}, ctrl.theme.MinimapBg)
		cv.Line([2]float32{mx + 0.5, ry}, [2]float32{mx + 0.5, ry + rh}, 1, ctrl.theme.GutterBorder)

		totalLines := max(snap.LineCount(), 1)
		if ctrl.opts.ShowMinimap && ctrl.minimapW >= 24 {
			// Sample lines evenly across the file for O(viewportH) minimap rendering.
			maxBars := min(int(rh/3), totalLines)
			if maxBars > 0 {
				step := float32(totalLines) / float32(maxBars)
				barScale := (ctrl.minimapW - 12) / 80.0
				for bi := 0; bi < maxBars; bi++ {
					li := min(int(float32(bi)*step), totalLines-1)
					line := snap.Line(li)
					trimmed := strings.TrimLeft(line, " \t")
					if trimmed == "" {
						continue
					}
					lead := float32(len(line)-len(trimmed)) * barScale
					w := min(float32(len(trimmed))*barScale, ctrl.minimapW-12-lead)
					if w < 2 {
						w = 2
					}
					by := ry + (float32(li)/float32(totalLines))*rh
					cv.FillRect(geom.RectF{
						X: float64(mx + 4 + min(lead, ctrl.minimapW-16)),
						Y: float64(by),
						W: float64(w),
						H: 1.5,
					}, ctrl.theme.Foreground.WithAlpha(0.28))
				}
			}
			// Viewport lens indicator.
			if ctrl.contentH > 0 {
				vpY := ry + (sy/ctrl.contentH)*rh
				vpH := max((rh/ctrl.contentH)*rh, 18)
				cv.FillRect(geom.RectF{
					X: float64(mx),
					Y: float64(vpY),
					W: float64(ctrl.minimapW),
					H: float64(min(vpH, rh)),
				}, ctrl.theme.MinimapViewport)
			}
		}

		// Overview ScrollMark ticks (errors, warnings, search matches, diff hunks).
		for _, sm := range ctrl.st.ScrollMarks {
			ty := ry + (float32(sm.Line)/float32(totalLines))*rh
			cv.FillRect(geom.RectF{
				X: float64(mx + ctrl.minimapW - 6),
				Y: float64(ty),
				W: 5,
				H: 2.5,
			}, ctrl.theme.RoleColor(sm.Role, sm.RGBA))
		}
	}
}

func (ctrl *editorCtrl) paintIndentGuides(cv *ui.Canvas, line string, textX, rowY, rowH float32) {
	tabSize := max(ctrl.st.Options.TabSize, 2)
	vcol := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			vcol++
		case '\t':
			vcol += tabSize - (vcol % tabSize)
		default:
			goto done
		}
	}
done:
	for col := tabSize; col < vcol; col += tabSize {
		gx := textX + float32(col)*ctrl.charW
		cv.Line([2]float32{gx, rowY}, [2]float32{gx, rowY + rowH}, 1, ctrl.theme.IndentGuide)
	}
}

func (ctrl *editorCtrl) paintSegTextWithReplacements(cv *ui.Canvas, segByteStart int, segText string, toks []syntax.Token, textX, textY float32) {
	reps := ctrl.st.Replacements()
	segByteEnd := segByteStart + len(segText)
	hasOnSeg := false
	for _, rep := range reps {
		if rep.Start >= segByteStart && rep.Start <= segByteEnd {
			hasOnSeg = true
			break
		}
	}
	if !hasOnSeg {
		if lay := ctrl.cache.get(ctrl.ts, segText, ctrl.theme.Font); lay != nil {
			ctrl.spanScratch = tokensToColorSpans(segText, toks, &ctrl.theme, ctrl.spanScratch[:0])
			cv.DrawTextColored(textX, textY, lay, ctrl.theme.Foreground, ctrl.spanScratch)
		}
		return
	}

	drawPiece := func(pStart, pEnd int, x float32) float32 {
		if pEnd <= pStart {
			return x
		}
		part := segText[pStart:pEnd]
		if lay := ctrl.cache.get(ctrl.ts, part, ctrl.theme.Font); lay != nil {
			var sub []syntax.Token
			for _, t := range toks {
				ts, te := int(t.Start), int(t.End)
				if te <= pStart || ts >= pEnd {
					continue
				}
				sub = append(sub, syntax.Token{
					Start: uint32(max(ts-pStart, 0)),
					End:   uint32(min(te-pStart, len(part))),
					Kind:  t.Kind,
				})
			}
			ctrl.spanScratch = tokensToColorSpans(part, sub, &ctrl.theme, ctrl.spanScratch[:0])
			cv.DrawTextColored(x, textY, lay, ctrl.theme.Foreground, ctrl.spanScratch)
		}
		return x + ctrl.cache.xForByteCol(ctrl.ts, part, len(part), ctrl.theme.Font)
	}

	x := textX
	cur := 0
	for _, rep := range reps {
		if rep.Start < segByteStart || rep.Start > segByteEnd {
			continue
		}
		rs := rep.Start - segByteStart
		re := min(max(rep.End-segByteStart, rs), len(segText))
		if rs < cur {
			continue
		}
		x = drawPiece(cur, rs, x)
		x += max(rep.Width, 0)
		cur = re
	}
	drawPiece(cur, len(segText), x)
}

func (ctrl *editorCtrl) paintWhitespaceMode(cv *ui.Canvas, mode model.WhitespaceMode, segByteStart int, seg string, sels []model.Selection, textX, rowY, rowH float32) {
	midY := rowY + rowH*0.5
	trailingStart := len(seg)
	if mode == model.WhitespaceTrailing {
		for trailingStart > 0 && (seg[trailingStart-1] == ' ' || seg[trailingStart-1] == '\t') {
			trailingStart--
		}
		if trailingStart == len(seg) {
			return
		}
	}
	inSelection := func(b int) bool {
		for _, sel := range sels {
			if !sel.Empty() && b >= sel.Start() && b < sel.End() {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(seg); i++ {
		if seg[i] != ' ' && seg[i] != '\t' {
			continue
		}
		if mode == model.WhitespaceTrailing && i < trailingStart {
			continue
		}
		if mode == model.WhitespaceSelection && !inSelection(segByteStart+i) {
			continue
		}
		if seg[i] == ' ' {
			x := textX + ctrl.segXForCol(segByteStart, seg, i) + ctrl.charW*0.5
			cv.FillCircle(x, midY, 1.1, ctrl.theme.Whitespace)
		} else if seg[i] == '\t' {
			x0 := textX + ctrl.segXForCol(segByteStart, seg, i) + 2
			x1 := textX + ctrl.segXForCol(segByteStart, seg, i+1) - 3
			if x1 > x0+2 {
				cv.Line([2]float32{x0, midY}, [2]float32{x1, midY}, 1, ctrl.theme.Whitespace)
			}
		}
	}
}

func (ctrl *editorCtrl) paintPill(cv *ui.Canvas, x, y, h float32, label string, bg, fg ui.Color) {
	if label == "" {
		return
	}
	pillStyle := ctrl.theme.Font
	pillStyle.Size = max(ctrl.theme.Font.FontSize()-1.5, 9)
	w := float32(len(label))*ctrl.charW*0.86 + 10
	cv.FillRoundedRect(geom.RectF{
		X: float64(x),
		Y: float64(y),
		W: float64(w),
		H: float64(h),
	}, [4]float32{4, 4, 4, 4}, bg)
	if lay := ctrl.cache.get(ctrl.ts, label, pillStyle); lay != nil {
		ty := y + max((h-pillStyle.FontSize()*1.2)*0.5, 0)
		cv.DrawText(x+5, ty, lay, fg)
	}
}

func paintSquiggle(cv *ui.Canvas, x0, x1, y float32, col ui.Color) {
	const step = float32(3.5)
	const amp = float32(1.4)
	up := true
	for x := x0; x < x1; x += step {
		nx := min(x+step, x1)
		y0, y1 := y, y-amp
		if !up {
			y0, y1 = y-amp, y
		}
		cv.Line([2]float32{x, y0}, [2]float32{nx, y1}, 1.1, col)
		up = !up
	}
}

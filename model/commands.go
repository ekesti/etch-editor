package model

import (
	"slices"
	"strings"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
)

// Command identifies a built-in headless editor action.
type Command uint16

const (
	CmdNone Command = iota
	// Navigation
	CmdMoveLeft
	CmdMoveRight
	CmdMoveUp
	CmdMoveDown
	CmdMoveWordLeft
	CmdMoveWordRight
	CmdMoveLineStart
	CmdMoveLineEnd
	CmdMoveDocStart
	CmdMoveDocEnd
	CmdPageUp
	CmdPageDown
	CmdMatchBracket
	// Selection extension
	CmdSelectLeft
	CmdSelectRight
	CmdSelectUp
	CmdSelectDown
	CmdSelectWordLeft
	CmdSelectWordRight
	CmdSelectLineStart
	CmdSelectLineEnd
	CmdSelectDocStart
	CmdSelectDocEnd
	CmdSelectAll
	CmdSelectWord
	CmdSelectLine
	CmdSelectLarger
	CmdSelectSmaller
	// Multi-cursor
	CmdAddCursorAbove
	CmdAddCursorBelow
	CmdSelectNextOccurrence
	CmdSelectAllOccurrences
	CmdCancel // dismiss overlay / collapse multi-cursor / clear selection
	// Editing
	CmdBackspace
	CmdDeleteForward
	CmdDeleteWordBackward
	CmdDeleteWordForward
	CmdDeleteLine
	CmdInsertNewline
	CmdIndent
	CmdOutdent
	CmdToggleLineComment
	CmdDuplicateLineDown
	CmdDuplicateLineUp
	CmdMoveLinesUp
	CmdMoveLinesDown
	CmdUndo
	CmdRedo
	CmdCut
	CmdCopy
	CmdPaste
	// Folding
	CmdFold
	CmdUnfold
	CmdToggleFold
	CmdFoldRecursive
	CmdUnfoldRecursive
	CmdFoldAll
	CmdUnfoldAll
	CmdFoldImports
	CmdFoldLevel1
	CmdFoldLevel2
	CmdFoldLevel3
	CmdFoldLevel4
	CmdFoldLevel5
	// Overlays & navigation bars
	CmdOpenFind
	CmdOpenReplace
	CmdFindNext
	CmdFindPrev
	CmdOpenGoToLine
	CmdTriggerCompletion
	CmdTriggerHover
	CmdToggleWordWrap
)

// Run executes a built-in Command on st and returns whether the command was handled.
func (st *State) Run(cmd Command) bool {
	st.Sync()
	switch cmd {
	case CmdMoveLeft:
		st.moveHorizontal(-1, false, false)
	case CmdMoveRight:
		st.moveHorizontal(1, false, false)
	case CmdSelectLeft:
		st.moveHorizontal(-1, false, true)
	case CmdSelectRight:
		st.moveHorizontal(1, false, true)
	case CmdMoveWordLeft:
		st.moveHorizontal(-1, true, false)
	case CmdMoveWordRight:
		st.moveHorizontal(1, true, false)
	case CmdSelectWordLeft:
		st.moveHorizontal(-1, true, true)
	case CmdSelectWordRight:
		st.moveHorizontal(1, true, true)
	case CmdMoveUp:
		st.moveVertical(-1, false)
	case CmdMoveDown:
		st.moveVertical(1, false)
	case CmdSelectUp:
		st.moveVertical(-1, true)
	case CmdSelectDown:
		st.moveVertical(1, true)
	case CmdPageUp:
		st.moveVertical(-20, false)
	case CmdPageDown:
		st.moveVertical(20, false)
	case CmdMoveLineStart:
		st.moveLineBoundary(false, false)
	case CmdMoveLineEnd:
		st.moveLineBoundary(true, false)
	case CmdSelectLineStart:
		st.moveLineBoundary(false, true)
	case CmdSelectLineEnd:
		st.moveLineBoundary(true, true)
	case CmdMoveDocStart:
		st.moveDocBoundary(false, false)
	case CmdMoveDocEnd:
		st.moveDocBoundary(true, false)
	case CmdSelectDocStart:
		st.moveDocBoundary(false, true)
	case CmdSelectDocEnd:
		st.moveDocBoundary(true, true)
	case CmdMatchBracket:
		return st.jumpToMatchingBracket()
	case CmdSelectAll:
		snap := st.Buffer.Snapshot()
		st.sels = []Selection{{Anchor: 0, Head: snap.Len(), GoalCol: -1}}
		st.primary = 0
		st.bumpRev()
	case CmdSelectWord:
		st.selectWordAtCursors()
	case CmdSelectLine:
		st.selectLineAtCursors()
	case CmdAddCursorAbove:
		st.addCursorVertical(-1)
	case CmdAddCursorBelow:
		st.addCursorVertical(1)
	case CmdSelectNextOccurrence:
		return st.selectNextOccurrence()
	case CmdSelectAllOccurrences:
		return st.selectAllOccurrences()
	case CmdCancel:
		return st.cancel()
	case CmdBackspace:
		return st.deleteBackward(false)
	case CmdDeleteForward:
		return st.deleteForward(false)
	case CmdDeleteWordBackward:
		return st.deleteBackward(true)
	case CmdDeleteWordForward:
		return st.deleteForward(true)
	case CmdDeleteLine:
		return st.deleteLines()
	case CmdInsertNewline:
		return st.InsertNewline()
	case CmdIndent:
		return st.indentSelection(false)
	case CmdOutdent:
		return st.indentSelection(true)
	case CmdToggleLineComment:
		return st.toggleLineComment()
	case CmdDuplicateLineDown:
		return st.duplicateLines(false)
	case CmdDuplicateLineUp:
		return st.duplicateLines(true)
	case CmdMoveLinesUp:
		return st.moveLines(-1)
	case CmdMoveLinesDown:
		return st.moveLines(1)
	case CmdUndo:
		return st.Undo()
	case CmdRedo:
		return st.Redo()
	case CmdCopy:
		return st.Copy()
	case CmdCut:
		return st.Cut()
	case CmdPaste:
		return st.Paste()
	case CmdFold:
		return st.FoldAt(st.CursorPos().Line)
	case CmdUnfold:
		return st.UnfoldAt(st.CursorPos().Line)
	case CmdToggleFold:
		return st.ToggleFoldAt(st.CursorPos().Line)
	case CmdFoldRecursive:
		return st.FoldRecursiveAt(st.CursorPos().Line)
	case CmdUnfoldRecursive:
		return st.UnfoldRecursiveAt(st.CursorPos().Line)
	case CmdFoldAll:
		return st.FoldAll()
	case CmdUnfoldAll:
		return st.UnfoldAll()
	case CmdFoldImports:
		return st.FoldImports()
	case CmdFoldLevel1, CmdFoldLevel2, CmdFoldLevel3, CmdFoldLevel4, CmdFoldLevel5:
		return st.FoldLevel(int(cmd-CmdFoldLevel1) + 1)
	case CmdOpenFind:
		st.OpenFind(false)
	case CmdOpenReplace:
		st.OpenFind(true)
	case CmdFindNext:
		return st.FindNext()
	case CmdFindPrev:
		return st.FindPrev()
	case CmdOpenGoToLine:
		st.GoToLine.Open = true
		st.GoToLine.Input = ""
		st.bumpRev()
	case CmdTriggerCompletion:
		st.Completion.Requested = true
		st.bumpRev()
	case CmdTriggerHover:
		st.Hover.Requested = true
		st.Hover.Offset = st.sels[st.primary].Head
		st.bumpRev()
	case CmdSelectLarger:
		return st.selectLarger()
	case CmdSelectSmaller:
		return st.selectSmaller()
	case CmdToggleWordWrap:
		st.Options.SoftWrap = !st.Options.SoftWrap
		st.displayDirty = true
		st.bumpRev()
	default:
		return false
	}
	return true
}

// InsertText inserts text at every active cursor (replacing selections), with
// optional auto-closing brackets when inserting a single opening bracket char.
func (st *State) InsertText(text string) bool {
	if st.Options.ReadOnly || len(text) == 0 {
		return false
	}
	st.Sync()
	snap := st.Buffer.Snapshot()

	// Auto-close brackets or skip over closing bracket when typing a single char.
	if st.Options.AutoCloseBrackets && len(text) == 1 && !st.hasMarked {
		if pair, isOpen, isClose := st.findAutoBracket(text[0]); isOpen || isClose {
			if isOpen && st.allSelectionsEmpty() {
				// Insert open+close and place caret between them.
				before := st.selectionRanges()
				edits := make([]buffer.Edit, len(st.sels))
				for i, s := range st.sels {
					edits[i] = buffer.Edit{Start: s.Start(), End: s.End(), Text: pair.Open + pair.Close}
				}
				after := make([]buffer.Range, len(st.sels))
				delta := 0
				for i, s := range st.sels {
					caretOff := s.Start() + delta + len(pair.Open)
					after[i] = buffer.Range{Start: caretOff, End: caretOff}
					delta += len(pair.Open) + len(pair.Close) - (s.End() - s.Start())
				}
				st.applyBufferEdit(edits, before, after)
				return true
			}
			if isOpen && !st.allSelectionsEmpty() {
				// Wrap non-empty selections in open...close!
				before := st.selectionRanges()
				edits := make([]buffer.Edit, len(st.sels))
				after := make([]buffer.Range, len(st.sels))
				delta := 0
				for i, s := range st.sels {
					inner := snap.Slice(s.Start(), s.End())
					edits[i] = buffer.Edit{Start: s.Start(), End: s.End(), Text: pair.Open + inner + pair.Close}
					a := s.Start() + delta + len(pair.Open)
					after[i] = buffer.Range{Start: a, End: a + len(inner)}
					delta += len(pair.Open) + len(pair.Close)
				}
				st.applyBufferEdit(edits, before, after)
				return true
			}
			if isClose && st.allSelectionsEmpty() && st.allCaretsBeforeByte(snap, text[0]) {
				// Overtype existing closing bracket cleanly.
				for i := range st.sels {
					st.sels[i].Anchor++
					st.sels[i].Head++
					st.sels[i].GoalCol = -1
				}
				st.bumpRev()
				return true
			}
		}
	}

	before := st.selectionRanges()
	edits := make([]buffer.Edit, len(st.sels))
	after := make([]buffer.Range, len(st.sels))
	delta := 0
	for i, s := range st.sels {
		edits[i] = buffer.Edit{Start: s.Start(), End: s.End(), Text: text}
		off := s.Start() + delta + len(text)
		after[i] = buffer.Range{Start: off, End: off}
		delta += len(text) - (s.End() - s.Start())
	}
	st.applyBufferEdit(edits, before, after)
	return true
}

// InsertNewline inserts a newline with language-aware auto-indentation at every cursor.
func (st *State) InsertNewline() bool {
	if st.Options.ReadOnly {
		return false
	}
	st.Sync()
	snap := st.Buffer.Snapshot()
	indenter := st.Language().Indenter
	if indenter == nil {
		indenter = syntax.BraceIndenter{}
	}
	before := st.selectionRanges()
	edits := make([]buffer.Edit, len(st.sels))
	after := make([]buffer.Range, len(st.sels))
	delta := 0
	for i, s := range st.sels {
		pos := snap.ByteToPos(s.Start())
		indent := indenter.IndentForNewline(snap, pos.Line, st.Options.TabSize, st.Options.UseTabs)
		ins := "\n" + indent
		edits[i] = buffer.Edit{Start: s.Start(), End: s.End(), Text: ins}
		off := s.Start() + delta + len(ins)
		after[i] = buffer.Range{Start: off, End: off}
		delta += len(ins) - (s.End() - s.Start())
	}
	st.applyBufferEdit(edits, before, after)
	return true
}

// Undo reverts the last Buffer transaction and restores its recorded selections.
func (st *State) Undo() bool {
	if st.Options.ReadOnly {
		return false
	}
	st.Sync()
	ok, sels := st.Buffer.Undo()
	if !ok {
		return false
	}
	st.syncedVer = st.Buffer.Version()
	snap := st.Buffer.Snapshot()
	if len(sels) > 0 {
		next := make([]Selection, len(sels))
		for i, r := range sels {
			next[i] = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
		}
		st.sels, st.primary = normalizeSelections(snap, next, len(next)-1)
	} else {
		st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	}
	if st.highlighter != nil {
		st.highlighter.Sync(snap, nil)
	}
	st.displayDirty = true
	st.bumpRev()
	if st.OnChange != nil {
		st.OnChange(snap.Version())
	}
	return true
}

// Redo reapplies the last undone Buffer transaction and restores its selections.
func (st *State) Redo() bool {
	if st.Options.ReadOnly {
		return false
	}
	st.Sync()
	ok, sels := st.Buffer.Redo()
	if !ok {
		return false
	}
	st.syncedVer = st.Buffer.Version()
	snap := st.Buffer.Snapshot()
	if len(sels) > 0 {
		next := make([]Selection, len(sels))
		for i, r := range sels {
			next[i] = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
		}
		st.sels, st.primary = normalizeSelections(snap, next, len(next)-1)
	} else {
		st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	}
	if st.highlighter != nil {
		st.highlighter.Sync(snap, nil)
	}
	st.displayDirty = true
	st.bumpRev()
	if st.OnChange != nil {
		st.OnChange(snap.Version())
	}
	return true
}

// SelectedText returns the concatenated text of all active selections (joined by "\n").
func (st *State) SelectedText() string {
	snap := st.Snapshot()
	if len(st.sels) == 1 {
		return snap.Slice(st.sels[0].Start(), st.sels[0].End())
	}
	parts := make([]string, len(st.sels))
	for i, s := range st.sels {
		parts[i] = snap.Slice(s.Start(), s.End())
	}
	return strings.Join(parts, "\n")
}

// Copy writes the selected text (or current line if all selections are empty) via WriteClipboard.
func (st *State) Copy() bool {
	if st.WriteClipboard == nil {
		return false
	}
	snap := st.Snapshot()
	if st.allSelectionsEmpty() {
		ln := snap.ByteToPos(st.sels[st.primary].Head).Line
		st.WriteClipboard(snap.Line(ln) + "\n")
		return true
	}
	st.WriteClipboard(st.SelectedText())
	return true
}

// Cut copies the selected text (or current line) and deletes it.
func (st *State) Cut() bool {
	if st.Options.ReadOnly {
		return false
	}
	st.Copy()
	if st.allSelectionsEmpty() {
		return st.deleteLines()
	}
	return st.deleteBackward(false)
}

// Paste reads text from ReadClipboard and inserts it (distributing lines across
// multi-cursors when line count matches cursor count, matching VS Code & Zed).
func (st *State) Paste() bool {
	if st.Options.ReadOnly || st.ReadClipboard == nil {
		return false
	}
	clip := st.ReadClipboard()
	if clip == "" {
		return false
	}
	st.Sync()
	if len(st.sels) > 1 {
		lines := strings.Split(strings.ReplaceAll(clip, "\r\n", "\n"), "\n")
		if len(lines) == len(st.sels) {
			before := st.selectionRanges()
			edits := make([]buffer.Edit, len(st.sels))
			after := make([]buffer.Range, len(st.sels))
			delta := 0
			for i, s := range st.sels {
				edits[i] = buffer.Edit{Start: s.Start(), End: s.End(), Text: lines[i]}
				off := s.Start() + delta + len(lines[i])
				after[i] = buffer.Range{Start: off, End: off}
				delta += len(lines[i]) - (s.End() - s.Start())
			}
			st.applyBufferEdit(edits, before, after)
			return true
		}
	}
	return st.InsertText(clip)
}

func (st *State) applyBufferEdit(edits []buffer.Edit, before, after []buffer.Range) {
	v0 := st.Buffer.Version()
	newVer := st.Buffer.EditWithSelections(edits, before, after)
	if newVer == v0 {
		return
	}
	snap := st.Buffer.Snapshot()
	changes, ok := st.Buffer.ChangesSince(v0)
	st.syncedVer = newVer
	if len(after) > 0 {
		next := make([]Selection, len(after))
		for i, r := range after {
			next[i] = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
		}
		st.sels, st.primary = normalizeSelections(snap, next, len(next)-1)
	} else if ok {
		for i := range st.sels {
			st.sels[i].Anchor = buffer.TranslateOffset(st.sels[i].Anchor, changes, true)
			st.sels[i].Head = buffer.TranslateOffset(st.sels[i].Head, changes, true)
			st.sels[i].GoalCol = -1
		}
		st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	}
	if ok {
		st.shiftFolds(changes)
		if st.Snippet != nil {
			st.Snippet.Translate(changes)
		}
		if st.highlighter != nil {
			st.highlighter.Sync(snap, changes)
		}
	}
	st.displayDirty = true
	st.bumpRev()
	if st.OnChange != nil {
		st.OnChange(newVer)
	}
	if st.OnScrollReveal != nil {
		st.OnScrollReveal(snap.ByteToPos(st.sels[st.primary].Head))
	}
}

func (st *State) selectionRanges() []buffer.Range {
	out := make([]buffer.Range, len(st.sels))
	for i, s := range st.sels {
		out[i] = buffer.Range{Start: s.Anchor, End: s.Head}
	}
	return out
}

func (st *State) allSelectionsEmpty() bool {
	for _, s := range st.sels {
		if !s.Empty() {
			return false
		}
	}
	return true
}

func (st *State) allCaretsBeforeByte(snap buffer.Snapshot, b byte) bool {
	for _, s := range st.sels {
		if s.Head >= snap.Len() || snap.ByteAt(s.Head) != b {
			return false
		}
	}
	return true
}

func (st *State) findAutoBracket(b byte) (pair syntax.BracketPair, isOpen, isClose bool) {
	pairs := st.Language().Brackets
	if len(pairs) == 0 {
		pairs = syntax.DefaultBrackets()
	}
	for _, p := range pairs {
		if len(p.Open) == 1 && len(p.Close) == 1 {
			if p.Open[0] == b {
				return p, true, p.Close[0] == b
			}
			if p.Close[0] == b {
				return p, false, true
			}
		}
	}
	return syntax.BracketPair{}, false, false
}

func (st *State) moveHorizontal(dir int, byWord, extend bool) {
	snap := st.Buffer.Snapshot()
	for i := range st.sels {
		s := &st.sels[i]
		if !extend && !s.Empty() {
			if dir < 0 {
				s.Head = s.Start()
			} else {
				s.Head = s.End()
			}
			s.Anchor = s.Head
			s.GoalCol = -1
			continue
		}
		if dir < 0 {
			if byWord {
				s.Head = prevWordOffset(snap, s.Head)
			} else {
				s.Head = prevRuneOffset(snap, s.Head)
			}
		} else {
			if byWord {
				s.Head = nextWordOffset(snap, s.Head)
			} else {
				s.Head = nextRuneOffset(snap, s.Head)
			}
		}
		if !extend {
			s.Anchor = s.Head
		}
		s.GoalCol = -1
	}
	st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	st.unfoldContainingCarets(snap)
	st.bumpRev()
	st.revealPrimary(snap)
}

func (st *State) moveVertical(deltaLines int, extend bool) {
	snap := st.Buffer.Snapshot()
	lc := snap.LineCount()
	for i := range st.sels {
		s := &st.sels[i]
		pos := snap.ByteToPos(s.Head)
		goal := s.GoalCol
		if goal < 0 {
			goal = pos.Col
		}
		targetLine := max(0, min(lc-1, pos.Line+deltaLines))
		// Skip over folded interiors cleanly.
		targetLine = st.skipFoldedLine(targetLine, deltaLines)
		s.Head = snap.PosToByte(buffer.Pos{Line: targetLine, Col: goal})
		if !extend {
			s.Anchor = s.Head
		}
		s.GoalCol = goal
	}
	st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	st.bumpRev()
	st.revealPrimary(snap)
}

func (st *State) skipFoldedLine(line, dir int) int {
	for _, f := range st.folds {
		if line > f.StartLine && line <= f.EndLine {
			if dir > 0 {
				return min(st.Buffer.LineCount()-1, f.EndLine+1)
			}
			return f.StartLine
		}
	}
	return line
}

func (st *State) moveLineBoundary(toEnd, extend bool) {
	snap := st.Buffer.Snapshot()
	for i := range st.sels {
		s := &st.sels[i]
		pos := snap.ByteToPos(s.Head)
		lStart, lEnd := snap.LineRange(pos.Line)
		if toEnd {
			s.Head = lEnd
		} else {
			// Smart Home: toggle between first non-whitespace and column 0.
			line := snap.Line(pos.Line)
			firstNonWS := 0
			for firstNonWS < len(line) && (line[firstNonWS] == ' ' || line[firstNonWS] == '\t') {
				firstNonWS++
			}
			if pos.Col == firstNonWS {
				s.Head = lStart
			} else {
				s.Head = lStart + firstNonWS
			}
		}
		if !extend {
			s.Anchor = s.Head
		}
		s.GoalCol = -1
	}
	st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	st.bumpRev()
	st.revealPrimary(snap)
}

func (st *State) moveDocBoundary(toEnd, extend bool) {
	snap := st.Buffer.Snapshot()
	target := 0
	if toEnd {
		target = snap.Len()
	}
	if extend {
		s := st.sels[st.primary]
		s.Head = target
		s.GoalCol = -1
		st.sels = []Selection{s}
	} else {
		st.sels = []Selection{Caret(target)}
	}
	st.primary = 0
	st.bumpRev()
	st.revealPrimary(snap)
}

func (st *State) jumpToMatchingBracket() bool {
	snap := st.Buffer.Snapshot()
	op, cl, ok := st.MatchedBrackets(snap)
	if !ok {
		return false
	}
	cur := st.sels[st.primary].Head
	target := cl.Start
	if cur == cl.Start || cur == cl.End {
		target = op.Start
	}
	st.sels = []Selection{Caret(target)}
	st.primary = 0
	st.unfoldContainingCarets(snap)
	st.bumpRev()
	st.revealPrimary(snap)
	return true
}

func (st *State) selectWordAtCursors() {
	snap := st.Buffer.Snapshot()
	for i := range st.sels {
		r := wordRangeAt(snap, st.sels[i].Head)
		st.sels[i] = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
	}
	st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	st.bumpRev()
}

func (st *State) selectLineAtCursors() {
	snap := st.Buffer.Snapshot()
	for i := range st.sels {
		pos := snap.ByteToPos(st.sels[i].Head)
		start, end := snap.LineRange(pos.Line)
		if end < snap.Len() {
			end++ // include '\n'
		}
		st.sels[i] = Selection{Anchor: start, Head: end, GoalCol: -1}
	}
	st.sels, st.primary = normalizeSelections(snap, st.sels, st.primary)
	st.bumpRev()
}

func (st *State) addCursorVertical(dir int) {
	snap := st.Buffer.Snapshot()
	lc := snap.LineCount()
	base := st.sels[st.primary]
	pos := snap.ByteToPos(base.Head)
	goal := base.GoalCol
	if goal < 0 {
		goal = pos.Col
	}
	targetLine := pos.Line + dir
	if targetLine < 0 || targetLine >= lc {
		return
	}
	off := snap.PosToByte(buffer.Pos{Line: targetLine, Col: goal})
	st.sels = append(st.sels, Selection{Anchor: off, Head: off, GoalCol: goal})
	st.sels, st.primary = normalizeSelections(snap, st.sels, len(st.sels)-1)
	st.bumpRev()
}

func (st *State) selectNextOccurrence() bool {
	snap := st.Buffer.Snapshot()
	prim := st.sels[st.primary]
	if prim.Empty() {
		r := wordRangeAt(snap, prim.Head)
		if r.Empty() {
			return false
		}
		st.sels[st.primary] = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
		st.bumpRev()
		return true
	}
	needle := snap.Slice(prim.Start(), prim.End())
	if needle == "" {
		return false
	}
	full := snap.String()
	lastEnd := st.sels[len(st.sels)-1].End()
	idx := strings.Index(full[lastEnd:], needle)
	var matchStart int
	if idx >= 0 {
		matchStart = lastEnd + idx
	} else {
		// Wrap around from start.
		idx = strings.Index(full[:st.sels[0].Start()], needle)
		if idx < 0 {
			return false
		}
		matchStart = idx
	}
	for _, s := range st.sels {
		if s.Start() == matchStart && s.End() == matchStart+len(needle) {
			return false
		}
	}
	st.sels = append(st.sels, Selection{Anchor: matchStart, Head: matchStart + len(needle), GoalCol: -1})
	st.sels, st.primary = normalizeSelections(snap, st.sels, len(st.sels)-1)
	st.bumpRev()
	st.revealPrimary(snap)
	return true
}

func (st *State) selectAllOccurrences() bool {
	snap := st.Buffer.Snapshot()
	prim := st.sels[st.primary]
	if prim.Empty() {
		r := wordRangeAt(snap, prim.Head)
		if r.Empty() {
			return false
		}
		prim = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
	}
	needle := snap.Slice(prim.Start(), prim.End())
	if needle == "" {
		return false
	}
	full := snap.String()
	var sels []Selection
	pos := 0
	for {
		idx := strings.Index(full[pos:], needle)
		if idx < 0 {
			break
		}
		s := pos + idx
		sels = append(sels, Selection{Anchor: s, Head: s + len(needle), GoalCol: -1})
		pos = s + len(needle)
	}
	if len(sels) == 0 {
		return false
	}
	st.sels, st.primary = normalizeSelections(snap, sels, 0)
	st.bumpRev()
	return true
}

func (st *State) cancel() bool {
	handled := false
	if st.Completion.Open {
		st.Completion.Dismiss()
		handled = true
	}
	if st.Hover.Open {
		st.Hover.Dismiss()
		handled = true
	}
	if st.Find.Open {
		st.Find.Open = false
		handled = true
	}
	if st.GoToLine.Open {
		st.GoToLine.Open = false
		handled = true
	}
	if st.Snippet != nil {
		st.Snippet = nil
		handled = true
	}
	if handled {
		st.bumpRev()
		return true
	}
	if len(st.sels) > 1 {
		st.sels = []Selection{st.sels[st.primary]}
		st.primary = 0
		st.bumpRev()
		return true
	}
	if !st.sels[0].Empty() {
		h := st.sels[0].Head
		st.sels[0] = Caret(h)
		st.bumpRev()
		return true
	}
	return false
}

func (st *State) deleteBackward(byWord bool) bool {
	if st.Options.ReadOnly {
		return false
	}
	snap := st.Buffer.Snapshot()
	before := st.selectionRanges()
	edits := make([]buffer.Edit, 0, len(st.sels))
	after := make([]buffer.Range, len(st.sels))
	delta := 0
	for i, s := range st.sels {
		start, end := s.Start(), s.End()
		if start == end {
			if byWord {
				start = prevWordOffset(snap, start)
			} else {
				start = prevRuneOffset(snap, start)
			}
		}
		if start < end {
			edits = append(edits, buffer.Edit{Start: start, End: end, Text: ""})
		}
		off := start + delta
		after[i] = buffer.Range{Start: off, End: off}
		delta -= (end - start)
	}
	if len(edits) == 0 {
		return false
	}
	st.applyBufferEdit(edits, before, after)
	return true
}

func (st *State) deleteForward(byWord bool) bool {
	if st.Options.ReadOnly {
		return false
	}
	snap := st.Buffer.Snapshot()
	before := st.selectionRanges()
	edits := make([]buffer.Edit, 0, len(st.sels))
	after := make([]buffer.Range, len(st.sels))
	delta := 0
	for i, s := range st.sels {
		start, end := s.Start(), s.End()
		if start == end {
			if byWord {
				end = nextWordOffset(snap, end)
			} else {
				end = nextRuneOffset(snap, end)
			}
		}
		if start < end {
			edits = append(edits, buffer.Edit{Start: start, End: end, Text: ""})
		}
		off := start + delta
		after[i] = buffer.Range{Start: off, End: off}
		delta -= (end - start)
	}
	if len(edits) == 0 {
		return false
	}
	st.applyBufferEdit(edits, before, after)
	return true
}

func (st *State) selectedLines(snap buffer.Snapshot) []int {
	seen := make(map[int]struct{}, len(st.sels))
	var lines []int
	for _, s := range st.sels {
		l0 := snap.ByteToPos(s.Start()).Line
		endPos := snap.ByteToPos(s.End())
		l1 := endPos.Line
		if !s.Empty() && endPos.Col == 0 && l1 > l0 {
			l1--
		}
		for ln := l0; ln <= l1; ln++ {
			if _, ok := seen[ln]; !ok {
				seen[ln] = struct{}{}
				lines = append(lines, ln)
			}
		}
	}
	slices.Sort(lines)
	return lines
}

func (st *State) deleteLines() bool {
	if st.Options.ReadOnly {
		return false
	}
	snap := st.Buffer.Snapshot()
	lines := st.selectedLines(snap)
	if len(lines) == 0 {
		return false
	}
	before := st.selectionRanges()
	var edits []buffer.Edit
	lc := snap.LineCount()
	for _, ln := range lines {
		start, end := snap.LineRange(ln)
		if ln+1 < lc {
			end++ // delete trailing '\n'
		} else if start > 0 {
			start-- // last line: delete preceding '\n'
		}
		edits = append(edits, buffer.Edit{Start: start, End: end, Text: ""})
	}
	st.Buffer.Transact("Delete Line", func() {
		st.applyBufferEdit(edits, before, nil)
	})
	return true
}

func (st *State) indentString() string {
	if st.Options.UseTabs {
		return "\t"
	}
	return strings.Repeat(" ", max(1, st.Options.TabSize))
}

func (st *State) indentSelection(outdent bool) bool {
	if st.Options.ReadOnly {
		return false
	}
	snap := st.Buffer.Snapshot()
	// Single empty selection + Tab (not outdent) inserts indent string at caret.
	if !outdent && len(st.sels) == 1 && st.sels[0].Empty() {
		return st.InsertText(st.indentString())
	}
	lines := st.selectedLines(snap)
	if len(lines) == 0 {
		return false
	}
	before := st.selectionRanges()
	ind := st.indentString()
	var edits []buffer.Edit
	for _, ln := range lines {
		lStart, _ := snap.LineRange(ln)
		if !outdent {
			edits = append(edits, buffer.Edit{Start: lStart, End: lStart, Text: ind})
			continue
		}
		line := snap.Line(ln)
		rm := 0
		if len(line) > 0 && line[0] == '\t' {
			rm = 1
		} else {
			for rm < len(line) && rm < st.Options.TabSize && line[rm] == ' ' {
				rm++
			}
		}
		if rm > 0 {
			edits = append(edits, buffer.Edit{Start: lStart, End: lStart + rm, Text: ""})
		}
	}
	if len(edits) == 0 {
		return false
	}
	name := "Indent"
	if outdent {
		name = "Outdent"
	}
	st.Buffer.Transact(name, func() {
		st.applyBufferEdit(edits, before, nil)
	})
	return true
}

func (st *State) toggleLineComment() bool {
	if st.Options.ReadOnly {
		return false
	}
	prefix := st.Language().LineComment
	if prefix == "" {
		return false
	}
	snap := st.Buffer.Snapshot()
	lines := st.selectedLines(snap)
	if len(lines) == 0 {
		return false
	}
	allCommented := true
	minIndent := -1
	for _, ln := range lines {
		text := snap.Line(ln)
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		ws := len(text) - len(strings.TrimLeft(text, " \t"))
		if minIndent < 0 || ws < minIndent {
			minIndent = ws
		}
		if !strings.HasPrefix(trimmed, prefix) {
			allCommented = false
		}
	}
	if minIndent < 0 {
		minIndent = 0
	}
	before := st.selectionRanges()
	var edits []buffer.Edit
	for _, ln := range lines {
		lStart, _ := snap.LineRange(ln)
		text := snap.Line(ln)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if allCommented {
			ws := len(text) - len(strings.TrimLeft(text, " \t"))
			rmLen := len(prefix)
			if ws+rmLen < len(text) && text[ws+rmLen] == ' ' {
				rmLen++
			}
			edits = append(edits, buffer.Edit{Start: lStart + ws, End: lStart + ws + rmLen, Text: ""})
		} else {
			insAt := min(minIndent, len(text))
			edits = append(edits, buffer.Edit{Start: lStart + insAt, End: lStart + insAt, Text: prefix + " "})
		}
	}
	if len(edits) == 0 {
		return false
	}
	st.Buffer.Transact("Toggle Comment", func() {
		st.applyBufferEdit(edits, before, nil)
	})
	return true
}

func (st *State) duplicateLines(up bool) bool {
	if st.Options.ReadOnly {
		return false
	}
	snap := st.Buffer.Snapshot()
	lines := st.selectedLines(snap)
	if len(lines) == 0 {
		return false
	}
	first, last := lines[0], lines[len(lines)-1]
	blockStart, _ := snap.LineRange(first)
	_, blockEnd := snap.LineRange(last)
	block := snap.Slice(blockStart, blockEnd)
	before := st.selectionRanges()
	var edit buffer.Edit
	if up {
		edit = buffer.Edit{Start: blockStart, End: blockStart, Text: block + "\n"}
	} else {
		edit = buffer.Edit{Start: blockEnd, End: blockEnd, Text: "\n" + block}
	}
	st.Buffer.Transact("Duplicate Line", func() {
		st.applyBufferEdit([]buffer.Edit{edit}, before, nil)
	})
	return true
}

func (st *State) moveLines(dir int) bool {
	if st.Options.ReadOnly {
		return false
	}
	snap := st.Buffer.Snapshot()
	lines := st.selectedLines(snap)
	if len(lines) == 0 {
		return false
	}
	first, last := lines[0], lines[len(lines)-1]
	lc := snap.LineCount()
	if (dir < 0 && first == 0) || (dir > 0 && last >= lc-1) {
		return false
	}
	before := st.selectionRanges()
	blockStart, _ := snap.LineRange(first)
	_, blockEnd := snap.LineRange(last)
	block := snap.Slice(blockStart, blockEnd)
	var edit buffer.Edit
	var selDelta int
	if dir < 0 {
		prevStart, prevEnd := snap.LineRange(first - 1)
		prevText := snap.Slice(prevStart, prevEnd)
		edit = buffer.Edit{Start: prevStart, End: blockEnd, Text: block + "\n" + prevText}
		selDelta = -(len(prevText) + 1)
	} else {
		nextStart, nextEnd := snap.LineRange(last + 1)
		nextText := snap.Slice(nextStart, nextEnd)
		edit = buffer.Edit{Start: blockStart, End: nextEnd, Text: nextText + "\n" + block}
		selDelta = len(nextText) + 1
	}
	after := make([]buffer.Range, len(st.sels))
	for i, s := range st.sels {
		after[i] = buffer.Range{Start: s.Anchor + selDelta, End: s.Head + selDelta}
	}
	st.Buffer.Transact("Move Lines", func() {
		st.applyBufferEdit([]buffer.Edit{edit}, before, after)
	})
	return true
}

func (st *State) revealPrimary(snap buffer.Snapshot) {
	if st.OnScrollReveal != nil {
		st.OnScrollReveal(snap.ByteToPos(st.sels[st.primary].Head))
	}
}

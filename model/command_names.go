package model

import (
	"strings"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
)

// selectLarger expands the primary selection using the language's SyntaxSelector
// (falling back to syntax.BracketSelector) and pushes the previous selection
// onto selStack so CmdSelectSmaller can reverse it step by step.
func (st *State) selectLarger() bool {
	snap := st.Snapshot()
	cur := st.PrimarySelection()
	selector := st.Language().Selector
	if selector == nil {
		selector = syntax.BracketSelector{Pairs: st.Language().Brackets}
	}
	next, ok := selector.Expand(snap, buffer.Range{Start: cur.Start(), End: cur.End()})
	if !ok {
		return false
	}
	st.selStack = append(st.selStack, cur)
	st.sels = []Selection{{Anchor: next.Start, Head: next.End}}
	st.primary = 0
	st.unfoldContainingCarets(snap)
	st.bumpRev()
	return true
}

// selectSmaller pops the previous selection pushed by selectLarger.
func (st *State) selectSmaller() bool {
	if len(st.selStack) == 0 {
		return false
	}
	prev := st.selStack[len(st.selStack)-1]
	st.selStack = st.selStack[:len(st.selStack)-1]
	snap := st.Snapshot()
	st.sels, st.primary = normalizeSelections(snap, []Selection{prev}, 0)
	st.bumpRev()
	return true
}

var commandNames = map[Command]string{
	CmdMoveLeft:             "moveLeft",
	CmdMoveRight:            "moveRight",
	CmdMoveUp:               "moveUp",
	CmdMoveDown:             "moveDown",
	CmdMoveWordLeft:         "moveWordLeft",
	CmdMoveWordRight:        "moveWordRight",
	CmdMoveLineStart:        "moveLineStart",
	CmdMoveLineEnd:          "moveLineEnd",
	CmdMoveDocStart:         "moveDocStart",
	CmdMoveDocEnd:           "moveDocEnd",
	CmdPageUp:               "pageUp",
	CmdPageDown:             "pageDown",
	CmdMatchBracket:         "matchBracket",
	CmdSelectLeft:           "selectLeft",
	CmdSelectRight:          "selectRight",
	CmdSelectUp:             "selectUp",
	CmdSelectDown:           "selectDown",
	CmdSelectWordLeft:       "selectWordLeft",
	CmdSelectWordRight:      "selectWordRight",
	CmdSelectLineStart:      "selectLineStart",
	CmdSelectLineEnd:        "selectLineEnd",
	CmdSelectDocStart:       "selectDocStart",
	CmdSelectDocEnd:         "selectDocEnd",
	CmdSelectAll:            "selectAll",
	CmdSelectWord:           "selectWord",
	CmdSelectLine:           "selectLine",
	CmdSelectLarger:         "selectLarger",
	CmdSelectSmaller:        "selectSmaller",
	CmdAddCursorAbove:       "addCursorAbove",
	CmdAddCursorBelow:       "addCursorBelow",
	CmdSelectNextOccurrence: "selectNextOccurrence",
	CmdSelectAllOccurrences: "selectAllOccurrences",
	CmdCancel:               "cancel",
	CmdBackspace:            "backspace",
	CmdDeleteForward:        "deleteForward",
	CmdDeleteWordBackward:   "deleteWordBackward",
	CmdDeleteWordForward:    "deleteWordForward",
	CmdDeleteLine:           "deleteLine",
	CmdInsertNewline:        "insertNewline",
	CmdIndent:               "indent",
	CmdOutdent:              "outdent",
	CmdToggleLineComment:    "toggleLineComment",
	CmdDuplicateLineDown:    "duplicateLineDown",
	CmdDuplicateLineUp:      "duplicateLineUp",
	CmdMoveLinesUp:          "moveLinesUp",
	CmdMoveLinesDown:        "moveLinesDown",
	CmdUndo:                 "undo",
	CmdRedo:                 "redo",
	CmdCut:                  "cut",
	CmdCopy:                 "copy",
	CmdPaste:                "paste",
	CmdFold:                 "fold",
	CmdUnfold:               "unfold",
	CmdToggleFold:           "toggleFold",
	CmdFoldRecursive:        "foldRecursive",
	CmdUnfoldRecursive:      "unfoldRecursive",
	CmdFoldAll:              "foldAll",
	CmdUnfoldAll:            "unfoldAll",
	CmdFoldImports:          "foldImports",
	CmdFoldLevel1:           "foldLevel1",
	CmdFoldLevel2:           "foldLevel2",
	CmdFoldLevel3:           "foldLevel3",
	CmdFoldLevel4:           "foldLevel4",
	CmdFoldLevel5:           "foldLevel5",
	CmdOpenFind:             "openFind",
	CmdOpenReplace:          "openReplace",
	CmdFindNext:             "findNext",
	CmdFindPrev:             "findPrev",
	CmdOpenGoToLine:         "openGoToLine",
	CmdTriggerCompletion:    "triggerCompletion",
	CmdTriggerHover:         "triggerHover",
	CmdToggleWordWrap:       "toggleWordWrap",
}

var nameToCommand map[string]Command

func init() {
	nameToCommand = make(map[string]Command, len(commandNames))
	for cmd, name := range commandNames {
		nameToCommand[strings.ToLower(name)] = cmd
	}
}

// String returns the canonical command name (e.g., "selectLarger", "foldAll").
func (c Command) String() string {
	if s, ok := commandNames[c]; ok {
		return s
	}
	return ""
}

// CommandNamed resolves a case-insensitive command name to its Command value
// (supporting user-configurable keybindings).
func CommandNamed(name string) (Command, bool) {
	cmd, ok := nameToCommand[strings.ToLower(strings.TrimSpace(name))]
	return cmd, ok
}

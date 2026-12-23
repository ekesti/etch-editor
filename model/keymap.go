package model

import "strings"

// InputKind classifies headless input events forwarded to OnInput / Keymap
// (enabling Vim modal engines like See's internal/modal without importing UI packages).
type InputKind uint8

const (
	InputKeyDown InputKind = iota
	InputText
	InputPointerDown
	InputPointerMove
	InputPointerUp
)

// ModMask is a UI-independent modifier bitmask.
type ModMask uint8

const (
	ModShift ModMask = 1 << iota
	ModCtrl
	ModAlt
	ModSuper // Cmd on macOS, Win on Windows/Linux
)

// InputEvent is a UI-independent input event delivered to State.OnInput before
// default keymap dispatch.
type InputEvent struct {
	Kind   InputKind
	Key    string // canonical key name, e.g. "Left", "Right", "Up", "Down", "Enter", "Tab", "Backspace", "Delete", "Escape", "Home", "End", "PageUp", "PageDown", "a".."z", "[", "]"
	Mods   ModMask
	Text   string
	Clicks int
	X, Y   float32
}

// KeyChord identifies a normalized key + modifier combination.
type KeyChord struct {
	Key  string
	Mods ModMask
}

// Keymap maps KeyChords to editor Commands.
type Keymap struct {
	bindings map[KeyChord]Command
}

// NewKeymap creates an empty Keymap.
func NewKeymap() *Keymap {
	return &Keymap{bindings: map[KeyChord]Command{}}
}

// Bind associates chord with cmd.
func (k *Keymap) Bind(key string, mods ModMask, cmd Command) {
	k.bindings[KeyChord{Key: normalizeKeyName(key), Mods: mods}] = cmd
}

// Lookup returns the Command bound to (key, mods).
func (k *Keymap) Lookup(key string, mods ModMask) (Command, bool) {
	if k == nil {
		return CmdNone, false
	}
	cmd, ok := k.bindings[KeyChord{Key: normalizeKeyName(key), Mods: mods}]
	return cmd, ok
}

func normalizeKeyName(k string) string {
	if len(k) == 1 {
		return strings.ToLower(k)
	}
	return k
}

// DefaultKeymap returns standard desktop code-editor bindings (macOS or Win/Linux).
func DefaultKeymap(isMac bool) *Keymap {
	km := NewKeymap()
	primary := ModCtrl
	wordMod := ModCtrl
	if isMac {
		primary = ModSuper
		wordMod = ModAlt
	}

	// Navigation & selection
	km.Bind("Left", 0, CmdMoveLeft)
	km.Bind("Right", 0, CmdMoveRight)
	km.Bind("Up", 0, CmdMoveUp)
	km.Bind("Down", 0, CmdMoveDown)
	km.Bind("Left", ModShift, CmdSelectLeft)
	km.Bind("Right", ModShift, CmdSelectRight)
	km.Bind("Up", ModShift, CmdSelectUp)
	km.Bind("Down", ModShift, CmdSelectDown)
	km.Bind("Left", wordMod, CmdMoveWordLeft)
	km.Bind("Right", wordMod, CmdMoveWordRight)
	km.Bind("Left", wordMod|ModShift, CmdSelectWordLeft)
	km.Bind("Right", wordMod|ModShift, CmdSelectWordRight)
	km.Bind("Home", 0, CmdMoveLineStart)
	km.Bind("End", 0, CmdMoveLineEnd)
	km.Bind("Home", ModShift, CmdSelectLineStart)
	km.Bind("End", ModShift, CmdSelectLineEnd)
	km.Bind("PageUp", 0, CmdPageUp)
	km.Bind("PageDown", 0, CmdPageDown)
	if isMac {
		km.Bind("Left", ModSuper, CmdMoveLineStart)
		km.Bind("Right", ModSuper, CmdMoveLineEnd)
		km.Bind("Left", ModSuper|ModShift, CmdSelectLineStart)
		km.Bind("Right", ModSuper|ModShift, CmdSelectLineEnd)
		km.Bind("Up", ModSuper, CmdMoveDocStart)
		km.Bind("Down", ModSuper, CmdMoveDocEnd)
		km.Bind("Up", ModSuper|ModShift, CmdSelectDocStart)
		km.Bind("Down", ModSuper|ModShift, CmdSelectDocEnd)
	} else {
		km.Bind("Home", ModCtrl, CmdMoveDocStart)
		km.Bind("End", ModCtrl, CmdMoveDocEnd)
		km.Bind("Home", ModCtrl|ModShift, CmdSelectDocStart)
		km.Bind("End", ModCtrl|ModShift, CmdSelectDocEnd)
	}

	// Editing
	km.Bind("Backspace", 0, CmdBackspace)
	km.Bind("Delete", 0, CmdDeleteForward)
	km.Bind("Backspace", wordMod, CmdDeleteWordBackward)
	km.Bind("Delete", wordMod, CmdDeleteWordForward)
	km.Bind("Enter", 0, CmdInsertNewline)
	km.Bind("Tab", 0, CmdIndent)
	km.Bind("Tab", ModShift, CmdOutdent)
	km.Bind("Escape", 0, CmdCancel)

	km.Bind("a", primary, CmdSelectAll)
	km.Bind("d", primary, CmdSelectNextOccurrence)
	km.Bind("l", primary, CmdSelectLine)
	km.Bind("z", primary, CmdUndo)
	km.Bind("z", primary|ModShift, CmdRedo)
	if !isMac {
		km.Bind("y", primary, CmdRedo)
	}
	km.Bind("x", primary, CmdCut)
	km.Bind("c", primary, CmdCopy)
	km.Bind("v", primary, CmdPaste)
	km.Bind("/", primary, CmdToggleLineComment)
	km.Bind("k", primary|ModShift, CmdDeleteLine)
	km.Bind("Up", ModAlt, CmdMoveLinesUp)
	km.Bind("Down", ModAlt, CmdMoveLinesDown)
	km.Bind("Up", ModAlt|ModShift, CmdDuplicateLineUp)
	km.Bind("Down", ModAlt|ModShift, CmdDuplicateLineDown)
	km.Bind("Up", primary|ModAlt, CmdAddCursorAbove)
	km.Bind("Down", primary|ModAlt, CmdAddCursorBelow)

	// Folding & Find/GoTo
	km.Bind("[", primary|ModAlt, CmdFold)
	km.Bind("]", primary|ModAlt, CmdUnfold)
	km.Bind("f", primary, CmdOpenFind)
	km.Bind("h", primary, CmdOpenReplace)
	km.Bind("g", ModCtrl, CmdOpenGoToLine)
	km.Bind(" ", ModCtrl, CmdTriggerCompletion)
	return km
}

// HandleInput routes a headless InputEvent through State.OnInput first (modal
// interception), then active snippet tabstops, then Keymap / text insertion.
func (st *State) HandleInput(ev InputEvent, isMac bool) bool {
	if st.OnInput != nil && st.OnInput(ev) {
		return true
	}
	switch ev.Kind {
	case InputText:
		if ev.Text != "" {
			return st.InsertText(ev.Text)
		}
		return false
	case InputKeyDown:
		// Snippet tabstop navigation takes priority on Tab / Shift+Tab / Escape.
		if st.Snippet != nil {
			if ev.Key == "Tab" && ev.Mods == 0 {
				return st.NextSnippetTabstop()
			}
			if ev.Key == "Tab" && ev.Mods == ModShift {
				return st.PrevSnippetTabstop()
			}
			if ev.Key == "Escape" && ev.Mods == 0 {
				st.Snippet = nil
				st.bumpRev()
				return true
			}
		}
		km := st.Keymap
		if km == nil {
			km = DefaultKeymap(isMac)
		}
		if cmd, ok := km.Lookup(ev.Key, ev.Mods); ok {
			return st.Run(cmd)
		}
	}
	return false
}

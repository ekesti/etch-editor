package buffer

import (
	"cmp"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	defaultMaxUndo       = 512
	defaultChangeLogSize = 256
	defaultCoalesceDelay = 500 * time.Millisecond
)

// Pos is a 0-based position in normalized buffer text: Line index and Col byte
// offset within that line.
type Pos struct {
	Line int
	Col  int
}

// Less reports whether p precedes q.
func (p Pos) Less(q Pos) bool {
	return p.Line < q.Line || (p.Line == q.Line && p.Col < q.Col)
}

// Range is a half-open byte range [Start, End) in normalized buffer text.
type Range struct {
	Start int
	End   int
}

// Normalized returns Range with Start <= End.
func (r Range) Normalized() Range {
	if r.Start > r.End {
		return Range{Start: r.End, End: r.Start}
	}
	return r
}

// Empty reports whether the range has zero length.
func (r Range) Empty() bool { return r.Start == r.End }

// Edit describes a byte replacement [Start, End) -> Text.
type Edit struct {
	Start int
	End   int
	Text  string
}

// Change describes one normalized replacement recorded in the incremental change
// log. Old* coordinates refer to the text before this change; New* refer to the
// text after all changes in the batch up through this one.
type Change struct {
	OldStart    int
	OldEnd      int
	NewStart    int
	NewEnd      int
	OldLine     int
	OldEndLine  int
	NewLine     int
	NewEndLine  int
	EndingsOnly bool
	Loaded      bool
}

// EditEvent is delivered to Buffer.OnEdit subscribers outside the buffer mutex.
type EditEvent struct {
	FromVersion uint64
	ToVersion   uint64
	Changes     []Change
	Remote      bool
	Undo        bool
	Redo        bool
	Reset       bool
}

// Snapshot is an immutable, goroutine-safe, O(1)-copied view of a Buffer at a
// specific version. Safe for lock-free concurrent reads by background LSP,
// search, syntax, diff, and save goroutines while the UI thread continues editing.
type Snapshot struct {
	r       rope
	ends    lineEnds
	version uint64
}

// Version returns the monotonic version number of this snapshot.
func (s Snapshot) Version() uint64 { return s.version }

// Len returns the normalized UTF-8 byte length (lines separated by '\n').
func (s Snapshot) Len() int { return s.r.len() }

// RuneLen returns the total number of Unicode scalar values.
func (s Snapshot) RuneLen() int { return s.r.runeLen() }

// UTF16Len returns the total number of UTF-16 code units.
func (s Snapshot) UTF16Len() int { return s.r.utf16Len() }

// LineCount returns the number of lines (always >= 1, even for empty text).
func (s Snapshot) LineCount() int { return s.r.lineCount() }

// String returns the full normalized UTF-8 text.
func (s Snapshot) String() string { return s.r.slice(0, s.r.len()) }

// Slice returns normalized UTF-8 bytes in [start, end), clamped to valid bounds.
func (s Snapshot) Slice(start, end int) string { return s.r.slice(start, end) }

// LineStart returns the byte offset where 0-based line begins.
func (s Snapshot) LineStart(line int) int { return s.r.lineStartByte(line) }

// LineRange returns the byte range [start, end) of 0-based line excluding '\n'.
func (s Snapshot) LineRange(line int) (start, end int) { return s.r.lineRange(line) }

// Line returns the text of 0-based line excluding its trailing newline.
func (s Snapshot) Line(line int) string {
	start, end := s.r.lineRange(line)
	return s.r.slice(start, end)
}

// ByteAt returns the byte at off (panics if out of bounds).
func (s Snapshot) ByteAt(off int) byte { return s.r.byteAt(off) }

// ByteToPos converts a byte offset into 0-based (Line, Col) byte position.
func (s Snapshot) ByteToPos(off int) Pos { return s.r.byteToPos(off) }

// PosToByte converts 0-based (Line, Col) into a valid clamped UTF-8 byte offset.
func (s Snapshot) PosToByte(p Pos) int { return s.r.posToByte(p) }

// ClampUTF8 clamps off to [0, Len()] and snaps left to a valid UTF-8 rune start.
func (s Snapshot) ClampUTF8(off int) int { return s.r.clampUTF8(off) }

// ByteToUTF16 converts a UTF-8 byte offset to a UTF-16 code unit offset in O(log N).
func (s Snapshot) ByteToUTF16(off int) int { return s.r.byteToUTF16(off) }

// UTF16ToByte converts a UTF-16 code unit offset to a UTF-8 byte offset in O(log N).
func (s Snapshot) UTF16ToByte(u16 int) int { return s.r.utf16ToByte(u16) }

// ByteToRune converts a UTF-8 byte offset to a rune offset in O(log N).
func (s Snapshot) ByteToRune(off int) int { return s.r.byteToRune(off) }

// RuneToByte converts a rune offset to a UTF-8 byte offset in O(log N).
func (s Snapshot) RuneToByte(r int) int { return s.r.runeToByte(r) }

// PosToUTF16 converts a normalized Pos into 0-based (line, utf16Col) for LSP.
func (s Snapshot) PosToUTF16(p Pos) (line, utf16Col int) {
	lc := s.LineCount()
	if p.Line < 0 {
		return 0, 0
	}
	if p.Line >= lc {
		p.Line = lc - 1
	}
	start, end := s.r.lineRange(p.Line)
	target := start + max(0, min(p.Col, end-start))
	return p.Line, s.r.byteToUTF16(target) - s.r.byteToUTF16(start)
}

// UTF16ToPos converts 0-based (line, utf16Col) from LSP into a normalized Pos.
func (s Snapshot) UTF16ToPos(line, utf16Col int) Pos {
	lc := s.LineCount()
	if line < 0 {
		return Pos{}
	}
	if line >= lc {
		line = lc - 1
	}
	start, end := s.r.lineRange(line)
	if utf16Col <= 0 {
		return Pos{Line: line, Col: 0}
	}
	startU16 := s.r.byteToUTF16(start)
	endU16 := s.r.byteToUTF16(end)
	targetU16 := min(startU16+utf16Col, endU16)
	off := s.r.utf16ToByte(targetU16)
	return Pos{Line: line, Col: max(0, off-start)}
}

// LineEnding returns the dominant line ending of this snapshot.
func (s Snapshot) LineEnding() LineEnding { return s.ends.defaultEnding }

// LineEndingAt returns the preserved line ending of 0-based line.
func (s Snapshot) LineEndingAt(line int) LineEnding { return s.ends.at(line) }

// Equal reports whether two snapshots contain identical normalized text.
func (s Snapshot) Equal(other Snapshot) bool { return s.r.equal(other.r) }

// WriteTo writes the document to w restoring each line's exact preserved line ending.
func (s Snapshot) WriteTo(w io.Writer) (int64, error) {
	if len(s.ends.runs) == 0 {
		return s.r.writeRawTo(w)
	}
	var total int64
	line := 0
	err := walkLeaves(s.r.root, func(chunk string) error {
		pos := 0
		for pos < len(chunk) {
			nl := strings.IndexByte(chunk[pos:], '\n')
			if nl < 0 {
				n, err := io.WriteString(w, chunk[pos:])
				total += int64(n)
				return err
			}
			if nl > 0 {
				n, err := io.WriteString(w, chunk[pos:pos+nl])
				total += int64(n)
				if err != nil {
					return err
				}
			}
			n, err := io.WriteString(w, s.ends.at(line).String())
			total += int64(n)
			if err != nil {
				return err
			}
			line++
			pos += nl + 1
		}
		return nil
	})
	return total, err
}

// RawString returns the full text with preserved line endings.
func (s Snapshot) RawString() string {
	var sb strings.Builder
	sb.Grow(s.Len())
	_, _ = s.WriteTo(&sb)
	return sb.String()
}

// DetectIndent samples the leading indentation of up to 256 non-empty lines to
// infer whether the file uses tabs or spaces and the likely indent width.
func (s Snapshot) DetectIndent(defaultTab int) (useTabs bool, size int) {
	if defaultTab <= 0 {
		defaultTab = 4
	}
	tabLines := 0
	spaceLines := 0
	var deltas [9]int
	prevSpaces := 0
	lc := min(s.LineCount(), 512)
	sampled := 0
	for i := 0; i < lc && sampled < 256; i++ {
		line := s.Line(i)
		if len(line) == 0 {
			continue
		}
		if line[0] == '\t' {
			tabLines++
			sampled++
			prevSpaces = 0
			continue
		}
		if line[0] == ' ' {
			sp := 0
			for sp < len(line) && line[sp] == ' ' {
				sp++
			}
			if sp == len(line) {
				continue // whitespace-only line
			}
			spaceLines++
			sampled++
			diff := sp - prevSpaces
			if diff < 0 {
				diff = -diff
			}
			if diff >= 2 && diff <= 8 {
				deltas[diff]++
			} else if sp >= 2 && sp <= 8 {
				deltas[sp]++
			}
			prevSpaces = sp
			continue
		}
		prevSpaces = 0
	}
	if tabLines > spaceLines {
		return true, defaultTab
	}
	if spaceLines == 0 {
		return false, defaultTab
	}
	bestSize := defaultTab
	bestVotes := 0
	for _, cand := range []int{2, 4, 8, 3, 6} {
		if deltas[cand] > bestVotes {
			bestVotes = deltas[cand]
			bestSize = cand
		}
	}
	return false, bestSize
}

type undoStep struct {
	start        int
	oldText      string
	newText      string
	oldEnds      lineEnds
	newEnds      lineEnds
	endingsOnly  bool
	oldLineCount int
	newLineCount int
}

type undoTx struct {
	name       string
	steps      []undoStep
	beforeSels []Range
	afterSels  []Range
	at         time.Time
	coalesce   bool
}

type logEntry struct {
	version uint64
	changes []Change
}

type editListener struct {
	id uint64
	fn func(EditEvent)
}

// Buffer is a mutable, goroutine-safe text document with persistent Copy-on-Write
// rope storage, O(1) immutable Snapshots, line-ending preservation, grouped/named
// Undo/Redo, remote-edit rebasing, and incremental change deltas.
type Buffer struct {
	mu           sync.Mutex
	r            rope
	ends         lineEnds
	version      uint64
	savedRope    rope
	savedEnds    lineEnds
	resetCount   uint64
	maxUndo      int
	coalesceWait time.Duration
	nowFn        func() time.Time

	undo      []undoTx
	redo      []undoTx
	txDepth   int
	openTx    *undoTx
	changeLog []logEntry

	nextListenerID uint64
	listeners      []editListener
}

// New constructs a Buffer initialized to initial text, normalizing CRLF/CR to LF
// internally while preserving original per-line endings for WriteTo.
func New(initial string) *Buffer {
	norm, ends := normalizeEndings(initial)
	r := newRope(norm)
	return &Buffer{
		r:            r,
		ends:         ends,
		savedRope:    r,
		savedEnds:    ends.clone(),
		maxUndo:      defaultMaxUndo,
		coalesceWait: defaultCoalesceDelay,
		nowFn:        time.Now,
	}
}

// Snapshot returns an O(1) immutable Snapshot of the current buffer state.
func (b *Buffer) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Snapshot{r: b.r, ends: b.ends.clone(), version: b.version}
}

// Version returns the current monotonic buffer version.
func (b *Buffer) Version() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.version
}

// ResetCount returns how many times Reset/SetText replaced the whole buffer.
func (b *Buffer) ResetCount() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.resetCount
}

// Len returns the normalized UTF-8 byte length.
func (b *Buffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.r.len()
}

// LineCount returns the number of lines (always >= 1).
func (b *Buffer) LineCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.r.lineCount()
}

// Line returns 0-based line text without its trailing newline.
func (b *Buffer) Line(i int) string {
	return b.Snapshot().Line(i)
}

// String returns the full normalized text.
func (b *Buffer) String() string {
	return b.Snapshot().String()
}

// Bytes returns the full normalized UTF-8 text as a newly allocated byte slice.
func (b *Buffer) Bytes() []byte {
	return []byte(b.Snapshot().String())
}

// Slice returns normalized UTF-8 text in [start, end), clamped to valid bounds.
func (b *Buffer) Slice(start, end int) string {
	return b.Snapshot().Slice(start, end)
}

// Offset converts a 0-based (Line, Col) Pos into a clamped UTF-8 byte offset.
func (b *Buffer) Offset(p Pos) int {
	return b.Snapshot().PosToByte(p)
}

// Pos converts a byte offset into a 0-based (Line, Col) position.
func (b *Buffer) Pos(off int) Pos {
	return b.Snapshot().ByteToPos(off)
}

// LineEnding returns the dominant line ending.
func (b *Buffer) LineEnding() LineEnding {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ends.defaultEnding
}

// MarkSaved records the current buffer content and line endings as saved.
func (b *Buffer) MarkSaved() {
	b.mu.Lock()
	b.savedRope = b.r
	b.savedEnds = b.ends.clone()
	b.mu.Unlock()
}

// IsDirty reports whether the current text or line endings differ from the last
// MarkSaved (or initial New) state.
func (b *Buffer) IsDirty() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.r.equal(b.savedRope) || !b.ends.equal(b.savedEnds)
}

// Modified is an alias for IsDirty.
func (b *Buffer) Modified() bool { return b.IsDirty() }

// SetCoalesceWindow configures the auto-coalesce window for consecutive typing
// edits (default 500ms; <= 0 disables auto-coalescing).
func (b *Buffer) SetCoalesceWindow(d time.Duration) {
	b.mu.Lock()
	b.coalesceWait = d
	b.mu.Unlock()
}

// BreakUndoCoalesce prevents the next Edit from merging into the previous undo step.
func (b *Buffer) BreakUndoCoalesce() {
	b.mu.Lock()
	if n := len(b.undo); n > 0 {
		b.undo[n-1].coalesce = false
	}
	b.mu.Unlock()
}

// OnEdit subscribes fn to buffer edit events and returns an unsubscribe closure.
// Callbacks are always invoked outside Buffer's mutex.
func (b *Buffer) OnEdit(fn func(EditEvent)) (off func()) {
	if fn == nil {
		return func() {}
	}
	b.mu.Lock()
	b.nextListenerID++
	id := b.nextListenerID
	b.listeners = append(b.listeners, editListener{id: id, fn: fn})
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		for i := range b.listeners {
			if b.listeners[i].id == id {
				b.listeners = slices.Delete(b.listeners, i, i+1)
				break
			}
		}
		b.mu.Unlock()
	}
}

func (b *Buffer) emitEvent(ev EditEvent) {
	b.mu.Lock()
	if len(b.listeners) == 0 {
		b.mu.Unlock()
		return
	}
	subs := make([]func(EditEvent), len(b.listeners))
	for i := range b.listeners {
		subs[i] = b.listeners[i].fn
	}
	b.mu.Unlock()
	for _, fn := range subs {
		fn(ev)
	}
}

// Transact groups all Edit calls made during fn into a single named undo step.
// Nested Transact calls merge into the outermost transaction.
func (b *Buffer) Transact(name string, fn func()) {
	if fn == nil {
		return
	}
	b.mu.Lock()
	b.txDepth++
	if b.txDepth == 1 {
		b.openTx = &undoTx{name: name, at: b.nowFn()}
	} else if b.openTx != nil && b.openTx.name == "" && name != "" {
		b.openTx.name = name
	}
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		b.txDepth--
		if b.txDepth == 0 && b.openTx != nil {
			tx := *b.openTx
			b.openTx = nil
			if len(tx.steps) > 0 {
				b.pushUndoLocked(tx)
			}
		}
		b.mu.Unlock()
	}()
	fn()
}

// Edit applies one or more byte replacements atomically, records an undo entry,
// and returns the new buffer version.
func (b *Buffer) Edit(edits ...Edit) uint64 {
	return b.EditWithSelections(edits, nil, nil)
}

// EditWithSelections applies edits atomically and records before/after cursor
// selection ranges on the undo entry for restoration during Undo/Redo.
func (b *Buffer) EditWithSelections(edits []Edit, before, after []Range) uint64 {
	if len(edits) == 0 {
		return b.Version()
	}
	b.mu.Lock()
	fromVer := b.version
	steps, changes := b.applyEditsLocked(edits)
	if len(steps) == 0 {
		b.mu.Unlock()
		return fromVer
	}
	now := b.nowFn()
	b.redo = b.redo[:0]
	if b.openTx != nil {
		if len(b.openTx.steps) == 0 && len(before) > 0 {
			b.openTx.beforeSels = slices.Clone(before)
		}
		b.openTx.steps = append(b.openTx.steps, steps...)
		if len(after) > 0 {
			b.openTx.afterSels = slices.Clone(after)
		}
		b.openTx.at = now
	} else {
		canCoalesce := b.coalesceWait > 0 && (allStepsMatch(steps, isInsertStartStep) || allStepsMatch(steps, isPureBackspaceStep))
		if canCoalesce && len(b.undo) > 0 && b.tryCoalesceLocked(steps, after, now) {
			// Merged into previous undo transaction.
		} else {
			tx := undoTx{
				steps:      steps,
				beforeSels: slices.Clone(before),
				afterSels:  slices.Clone(after),
				at:         now,
				coalesce:   canCoalesce,
			}
			b.pushUndoLocked(tx)
		}
	}
	b.version++
	toVer := b.version
	b.recordChangesLocked(toVer, changes)
	b.mu.Unlock()

	b.emitEvent(EditEvent{
		FromVersion: fromVer,
		ToVersion:   toVer,
		Changes:     changes,
	})
	return toVer
}

// EditRemote applies edits WITHOUT creating an undo step and rebases existing
// undo/redo transaction offsets past the applied edits (ideal for live previews
// or remote collaborative changes).
func (b *Buffer) EditRemote(edits ...Edit) uint64 {
	if len(edits) == 0 {
		return b.Version()
	}
	b.mu.Lock()
	fromVer := b.version
	steps, changes := b.applyEditsLocked(edits)
	if len(steps) == 0 {
		b.mu.Unlock()
		return fromVer
	}
	rebaseHistoryLocked(b.undo, changes)
	rebaseHistoryLocked(b.redo, changes)
	if b.openTx != nil {
		rebaseTxLocked(b.openTx, changes)
	}
	b.version++
	toVer := b.version
	b.recordChangesLocked(toVer, changes)
	b.mu.Unlock()

	b.emitEvent(EditEvent{
		FromVersion: fromVer,
		ToVersion:   toVer,
		Changes:     changes,
		Remote:      true,
	})
	return toVer
}

// SetLineEnding converts all line endings in the buffer to e and records an
// undoable EndingsOnly step.
func (b *Buffer) SetLineEnding(e LineEnding) {
	b.mu.Lock()
	newLines := max(0, b.r.lineCount()-1)
	nextEnds := uniformLineEnds(newLines, e)
	if b.ends.equal(nextEnds) {
		b.mu.Unlock()
		return
	}
	fromVer := b.version
	oldEnds := b.ends.clone()
	b.ends = nextEnds
	step := undoStep{
		oldEnds:     oldEnds,
		newEnds:     nextEnds.clone(),
		endingsOnly: true,
	}
	b.redo = b.redo[:0]
	if b.openTx != nil {
		b.openTx.steps = append(b.openTx.steps, step)
	} else {
		b.pushUndoLocked(undoTx{
			name:  "Change Line Ending",
			steps: []undoStep{step},
			at:    b.nowFn(),
		})
	}
	b.version++
	toVer := b.version
	ch := []Change{{EndingsOnly: true}}
	b.recordChangesLocked(toVer, ch)
	b.mu.Unlock()

	b.emitEvent(EditEvent{
		FromVersion: fromVer,
		ToVersion:   toVer,
		Changes:     ch,
	})
}

// Reset replaces the entire buffer content, clearing undo/redo and change log
// history and bumping ResetCount.
func (b *Buffer) Reset(text string) uint64 {
	norm, ends := normalizeEndings(text)
	b.mu.Lock()
	fromVer := b.version
	wasEmpty := b.r.len() == 0
	oldLen := b.r.len()
	oldLines := b.r.lineCount() - 1
	b.r = newRope(norm)
	b.ends = ends
	b.undo = nil
	b.redo = nil
	b.openTx = nil
	b.txDepth = 0
	b.changeLog = nil
	b.resetCount++
	b.version++
	toVer := b.version
	ch := []Change{{
		OldStart:   0,
		OldEnd:     oldLen,
		NewStart:   0,
		NewEnd:     b.r.len(),
		OldLine:    0,
		OldEndLine: oldLines,
		NewLine:    0,
		NewEndLine: b.r.lineCount() - 1,
		Loaded:     wasEmpty,
	}}
	b.mu.Unlock()

	b.emitEvent(EditEvent{
		FromVersion: fromVer,
		ToVersion:   toVer,
		Changes:     ch,
		Reset:       true,
	})
	return toVer
}

// CanUndo reports whether an undo transaction is available.
func (b *Buffer) CanUndo() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.undo) > 0
}

// CanRedo reports whether a redo transaction is available.
func (b *Buffer) CanRedo() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.redo) > 0
}

// UndoName returns the display name of the next undo transaction (if named).
func (b *Buffer) UndoName() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.undo) == 0 {
		return ""
	}
	return b.undo[len(b.undo)-1].name
}

// RedoName returns the display name of the next redo transaction (if named).
func (b *Buffer) RedoName() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.redo) == 0 {
		return ""
	}
	return b.redo[len(b.redo)-1].name
}

// Undo reverts the most recent undo transaction and returns whether an undo
// occurred along with its recorded pre-edit selections (if any).
func (b *Buffer) Undo() (bool, []Range) {
	b.mu.Lock()
	if len(b.undo) == 0 {
		b.mu.Unlock()
		return false, nil
	}
	tx := b.undo[len(b.undo)-1]
	b.undo = b.undo[:len(b.undo)-1]
	fromVer := b.version
	var changes []Change
	for i := len(tx.steps) - 1; i >= 0; i-- {
		st := tx.steps[i]
		if st.endingsOnly {
			b.ends = st.oldEnds.clone()
			changes = append(changes, Change{EndingsOnly: true})
			continue
		}
		start := max(0, min(st.start, b.r.len()))
		end := max(start, min(start+len(st.newText), b.r.len()))
		oldLine := b.r.byteToPos(start).Line
		oldEndLine := b.r.byteToPos(end).Line
		oldNewlines := oldEndLine - oldLine
		newNewlines := strings.Count(st.oldText, "\n")

		b.r = b.r.replace(start, end, st.oldText)
		b.ends = b.ends.splice(oldLine, oldNewlines, newNewlines, st.oldEnds, false)
		changes = append(changes, Change{
			OldStart:   start,
			OldEnd:     end,
			NewStart:   start,
			NewEnd:     start + len(st.oldText),
			OldLine:    oldLine,
			OldEndLine: oldEndLine,
			NewLine:    oldLine,
			NewEndLine: oldLine + newNewlines,
		})
	}
	tx.coalesce = false
	b.redo = append(b.redo, tx)
	b.version++
	toVer := b.version
	b.recordChangesLocked(toVer, changes)
	sels := slices.Clone(tx.beforeSels)
	b.mu.Unlock()

	b.emitEvent(EditEvent{
		FromVersion: fromVer,
		ToVersion:   toVer,
		Changes:     changes,
		Undo:        true,
	})
	return true, sels
}

// Redo reapplies the most recently undone transaction and returns whether a redo
// occurred along with its recorded post-edit selections (if any).
func (b *Buffer) Redo() (bool, []Range) {
	b.mu.Lock()
	if len(b.redo) == 0 {
		b.mu.Unlock()
		return false, nil
	}
	tx := b.redo[len(b.redo)-1]
	b.redo = b.redo[:len(b.redo)-1]
	fromVer := b.version
	var changes []Change
	for _, st := range tx.steps {
		if st.endingsOnly {
			b.ends = st.newEnds.clone()
			changes = append(changes, Change{EndingsOnly: true})
			continue
		}
		start := max(0, min(st.start, b.r.len()))
		end := max(start, min(start+len(st.oldText), b.r.len()))
		oldLine := b.r.byteToPos(start).Line
		oldEndLine := b.r.byteToPos(end).Line
		oldNewlines := oldEndLine - oldLine
		newNewlines := strings.Count(st.newText, "\n")

		b.r = b.r.replace(start, end, st.newText)
		b.ends = b.ends.splice(oldLine, oldNewlines, newNewlines, st.newEnds, true)
		changes = append(changes, Change{
			OldStart:   start,
			OldEnd:     end,
			NewStart:   start,
			NewEnd:     start + len(st.newText),
			OldLine:    oldLine,
			OldEndLine: oldEndLine,
			NewLine:    oldLine,
			NewEndLine: oldLine + newNewlines,
		})
	}
	b.pushUndoLocked(tx)
	b.version++
	toVer := b.version
	b.recordChangesLocked(toVer, changes)
	sels := slices.Clone(tx.afterSels)
	b.mu.Unlock()

	b.emitEvent(EditEvent{
		FromVersion: fromVer,
		ToVersion:   toVer,
		Changes:     changes,
		Redo:        true,
	})
	return true, sels
}

// ChangesSince returns the chronological list of Changes applied since
// fromVersion. Returns (nil, true) if already at current version, or (nil, false)
// if fromVersion has been evicted from the change log or invalidated by Reset.
func (b *Buffer) ChangesSince(fromVersion uint64) ([]Change, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if fromVersion == b.version {
		return nil, true
	}
	if fromVersion > b.version || len(b.changeLog) == 0 {
		return nil, false
	}
	firstVer := b.changeLog[0].version
	if fromVersion+1 < firstVer {
		return nil, false
	}
	var out []Change
	for _, entry := range b.changeLog {
		if entry.version > fromVersion {
			out = append(out, entry.changes...)
		}
	}
	return out, true
}

// TranslateOffset maps a byte offset across a chronological sequence of Changes.
// When biasRight is true, an insertion directly at off pushes off past the
// inserted text; when false, off stays before the insertion.
func TranslateOffset(off int, changes []Change, biasRight bool) int {
	for _, ch := range changes {
		if ch.EndingsOnly {
			continue
		}
		oldStart := ch.NewStart // sequential changes operate on post-previous-change coords
		oldEnd := oldStart + (ch.OldEnd - ch.OldStart)
		delta := (ch.NewEnd - ch.NewStart) - (ch.OldEnd - ch.OldStart)
		switch {
		case off < oldStart:
			// Unaffected.
		case off == oldStart && oldStart == oldEnd:
			if biasRight {
				off += delta
			}
		case off >= oldEnd:
			off += delta
		default:
			// Inside deleted/replaced span: clamp to start or end of replacement.
			if biasRight {
				off = ch.NewEnd
			} else {
				off = ch.NewStart
			}
		}
	}
	return off
}

func (b *Buffer) applyEditsLocked(edits []Edit) ([]undoStep, []Change) {
	total := b.r.len()
	sorted := make([]Edit, len(edits))
	for i, e := range edits {
		s := max(0, min(e.Start, total))
		en := max(s, min(e.End, total))
		s = b.r.clampUTF8(s)
		en = b.r.clampUTF8(en)
		sorted[i] = Edit{Start: s, End: en, Text: e.Text}
	}
	slices.SortStableFunc(sorted, func(a, b Edit) int {
		if c := cmp.Compare(a.Start, b.Start); c != 0 {
			return c
		}
		return cmp.Compare(a.End, b.End)
	})

	// Drop/clamp overlapping ranges cleanly so callers never panic.
	valid := sorted[:0]
	for _, e := range sorted {
		if len(valid) > 0 {
			prev := valid[len(valid)-1]
			if e.Start < prev.End {
				e.Start = prev.End
				if e.End < e.Start {
					e.End = e.Start
				}
			}
		}
		if e.Start == e.End && len(e.Text) == 0 {
			continue
		}
		valid = append(valid, e)
	}
	if len(valid) == 0 {
		return nil, nil
	}

	steps := make([]undoStep, 0, len(valid))
	changes := make([]Change, 0, len(valid))
	byteDelta := 0
	lineDelta := 0

	for _, e := range valid {
		normIns, insEnds := normalizeEndings(e.Text)
		curStart := e.Start + byteDelta
		curEnd := e.End + byteDelta
		oldText := b.r.slice(curStart, curEnd)
		oldStartLine := b.r.byteToPos(curStart).Line
		oldEndLine := b.r.byteToPos(curEnd).Line
		oldNewlines := oldEndLine - oldStartLine
		newNewlines := strings.Count(normIns, "\n")

		// Capture old per-line endings for exact undo restoration.
		oldSegEnds := sliceLineEnds(b.ends, oldStartLine, oldNewlines)

		b.r = b.r.replace(curStart, curEnd, normIns)
		b.ends = b.ends.splice(oldStartLine, oldNewlines, newNewlines, insEnds, true)

		newSegEnds := sliceLineEnds(b.ends, oldStartLine, newNewlines)
		steps = append(steps, undoStep{
			start:        curStart,
			oldText:      oldText,
			newText:      normIns,
			oldEnds:      oldSegEnds,
			newEnds:      newSegEnds,
			oldLineCount: oldNewlines,
			newLineCount: newNewlines,
		})
		changes = append(changes, Change{
			OldStart:   e.Start,
			OldEnd:     e.End,
			NewStart:   curStart,
			NewEnd:     curStart + len(normIns),
			OldLine:    oldStartLine - lineDelta,
			OldEndLine: oldEndLine - lineDelta,
			NewLine:    oldStartLine,
			NewEndLine: oldStartLine + newNewlines,
		})
		byteDelta += len(normIns) - (curEnd - curStart)
		lineDelta += newNewlines - oldNewlines
	}
	return steps, changes
}

func sliceLineEnds(le lineEnds, startLine, count int) lineEnds {
	if count <= 0 || len(le.runs) == 0 {
		return lineEnds{defaultEnding: le.defaultEnding}
	}
	endLine := startLine + count
	var runs []endingRun
	for _, r := range le.runs {
		if r.end <= startLine {
			continue
		}
		if r.start >= endLine {
			break
		}
		lo := max(r.start, startLine) - startLine
		hi := min(r.end, endLine) - startLine
		runs = append(runs, endingRun{start: lo, end: hi, ending: r.ending})
	}
	return lineEnds{defaultEnding: le.defaultEnding, runs: runs}
}

func isInsertStartStep(st undoStep) bool {
	return !st.endingsOnly && len(st.newText) > 0 && !strings.ContainsAny(st.newText, "\n\t ") && utf8.RuneCountInString(st.newText) == 1
}

func isPureInsertStep(st undoStep) bool {
	return len(st.oldText) == 0 && isInsertStartStep(st)
}

func isPureBackspaceStep(st undoStep) bool {
	return !st.endingsOnly && len(st.newText) == 0 && len(st.oldText) > 0 && !strings.ContainsAny(st.oldText, "\n") && utf8.RuneCountInString(st.oldText) == 1
}

func allStepsMatch(steps []undoStep, fn func(undoStep) bool) bool {
	if len(steps) == 0 {
		return false
	}
	for _, st := range steps {
		if !fn(st) {
			return false
		}
	}
	return true
}

func (b *Buffer) tryCoalesceLocked(steps []undoStep, after []Range, now time.Time) bool {
	last := &b.undo[len(b.undo)-1]
	if !last.coalesce || len(last.steps) != len(steps) || now.Sub(last.at) > b.coalesceWait {
		return false
	}
	// Contiguous typing forward across 1 or more cursors (including continuing
	// immediately after an initial single-rune replacement of selected text).
	if allStepsMatch(steps, isPureInsertStep) {
		cumDelta := 0
		for i := range steps {
			prev := &last.steps[i]
			if prev.endingsOnly || len(prev.newText) == 0 || steps[i].start != prev.start+len(prev.newText)+cumDelta {
				return false
			}
			cumDelta += len(steps[i].newText)
		}
		cumDelta = 0
		for i := range steps {
			prev := &last.steps[i]
			prev.start += cumDelta
			prev.newText += steps[i].newText
			cumDelta += len(steps[i].newText)
		}
		last.at = now
		if len(after) > 0 {
			last.afterSels = slices.Clone(after)
		}
		return true
	}
	// Contiguous backspace backward across 1 or more cursors.
	if allStepsMatch(steps, isPureBackspaceStep) {
		cumDel := 0
		for i := range steps {
			prev := &last.steps[i]
			if prev.endingsOnly || len(prev.newText) != 0 || len(prev.oldText) == 0 || steps[i].start+len(steps[i].oldText)+cumDel != prev.start {
				return false
			}
			cumDel += len(steps[i].oldText)
		}
		for i := range steps {
			prev := &last.steps[i]
			prev.start = steps[i].start
			prev.oldText = steps[i].oldText + prev.oldText
		}
		last.at = now
		if len(after) > 0 {
			last.afterSels = slices.Clone(after)
		}
		return true
	}
	return false
}

func (b *Buffer) pushUndoLocked(tx undoTx) {
	b.undo = append(b.undo, tx)
	if b.maxUndo > 0 && len(b.undo) > b.maxUndo {
		excess := len(b.undo) - b.maxUndo
		copy(b.undo, b.undo[excess:])
		clear(b.undo[len(b.undo)-excess:])
		b.undo = b.undo[:b.maxUndo]
	}
}

func (b *Buffer) recordChangesLocked(ver uint64, changes []Change) {
	b.changeLog = append(b.changeLog, logEntry{version: ver, changes: slices.Clone(changes)})
	if len(b.changeLog) > defaultChangeLogSize {
		copy(b.changeLog, b.changeLog[1:])
		b.changeLog = b.changeLog[:defaultChangeLogSize]
	}
}

func rebaseHistoryLocked(hist []undoTx, changes []Change) {
	for i := range hist {
		rebaseTxLocked(&hist[i], changes)
	}
}

func rebaseTxLocked(tx *undoTx, changes []Change) {
	tx.coalesce = false
	for i := range tx.steps {
		if tx.steps[i].endingsOnly {
			continue
		}
		tx.steps[i].start = TranslateOffset(tx.steps[i].start, changes, true)
	}
	for i := range tx.beforeSels {
		tx.beforeSels[i].Start = TranslateOffset(tx.beforeSels[i].Start, changes, false)
		tx.beforeSels[i].End = TranslateOffset(tx.beforeSels[i].End, changes, false)
	}
	for i := range tx.afterSels {
		tx.afterSels[i].Start = TranslateOffset(tx.afterSels[i].Start, changes, true)
		tx.afterSels[i].End = TranslateOffset(tx.afterSels[i].End, changes, true)
	}
}

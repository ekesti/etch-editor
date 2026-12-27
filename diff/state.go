package diff

import (
	"slices"
	"strings"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
)

// Mode selects how DiffView presents changes.
type Mode uint8

const (
	// ModeSplit displays old and new documents side-by-side with aligned spacers.
	ModeSplit Mode = iota
	// ModeUnified displays deletions and additions interleaved in a single column.
	ModeUnified
)

// RowKind classifies a single aligned visual row in a DiffState.
type RowKind uint8

const (
	RowUnchanged RowKind = iota
	RowAdded
	RowDeleted
	RowModified
	RowSeparator
	RowBlock
)

// SeparatorInfo describes a collapsed unchanged gap or patch hunk header.
type SeparatorInfo struct {
	ID         int    // stable separator index within the current diff version
	OldStart   int    // 0-based start line in old buffer
	OldEnd     int    // 0-based end line in old buffer (exclusive)
	NewStart   int    // 0-based start line in new buffer
	NewEnd     int    // 0-based end line in new buffer (exclusive)
	Hidden     int    // number of collapsed unchanged lines (0 for patch header)
	First      bool   // before first hunk
	Last       bool   // after last hunk
	Header     string // optional patch header ("@@ -a,b +c,d @@ ...")
	ExpandStep int
}

// DiffSide identifies which side of a diff an annotation or line belongs to.
type DiffSide uint8

const (
	SideNew DiffSide = iota
	SideOld
)

// LineRange identifies an inclusive 0-based line selection on one side of a diff
// (e.g., for multi-line PR review comments).
type LineRange struct {
	Side  DiffSide
	Start int
	End   int
}

// Normalized returns r with Start <= End.
func (r LineRange) Normalized() LineRange {
	if r.Start > r.End {
		r.Start, r.End = r.End, r.Start
	}
	return r
}

// Flag places a semantic marker/badge on a specific diff line.
type Flag struct {
	Side  DiffSide
	Line  int
	Label string
	Role  model.StyleRole
	RGBA  uint32
}

// ScrollMark places a tick mark on the DiffView overview scrollbar.
type ScrollMark struct {
	Row  int
	Role model.StyleRole
}

// ReviewBlock is an arbitrary caller-owned inter-line block (such as a code
// review comment thread) anchored to a line on either side of the diff.
type ReviewBlock struct {
	ID     string
	Side   DiffSide
	Line   int     // 0-based buffer line on Side
	Height float32 // logical height in px
	Data   any     // caller-owned payload rendered by view.DiffViewOpts.RenderBlock
}

// DiffRow is a single visual row in the aligned diff layout.
type DiffRow struct {
	Kind      RowKind
	HunkIndex int // index into DiffState.Hunks(), or -1 if unchanged/separator
	OldLine   int // 0-based line index in Old buffer, or -1 for spacer/addition-only
	NewLine   int // 0-based line index in New buffer, or -1 for spacer/deletion-only
	// Display line numbers (1-based). Usually OldLine+1 / NewLine+1, or patch line
	// numbers when loaded via SetPatch.
	OldLineNum int
	NewLineNum int

	OldSpans  []InlineSpan
	NewSpans  []InlineSpan
	Separator *SeparatorInfo
	Block     *ReviewBlock
}

// DiffState is the headless, UI-independent controller for a two-buffer diff or
// unified patch view.
type DiffState struct {
	Old       *buffer.Buffer
	New       *buffer.Buffer
	OldEditor *model.State
	NewEditor *model.State

	Mode             Mode
	InlineMode       InlineMode
	Editable         bool
	EditableOriginal bool
	IgnoreWhitespace bool
	ContextLines     int
	ExpansionLines   int
	ExpandUnchanged  bool
	SplitRatio       float32

	SelectedRange *LineRange

	oldVer    uint64
	newVer    uint64
	dirty     bool
	version   uint64
	fromPatch bool

	hunks       []Hunk
	rows        []DiffRow
	blocks      []ReviewBlock
	flags       []Flag
	expanded    map[int]expandRange // keyed by unchanged gap OldStart
	patchOldNum []int               // optional 1-based display line numbers from SetPatch
	patchNewNum []int
	patchHeads  map[int]string // hunk index -> @@ header
}

type expandRange struct {
	top    int // extra lines shown at top of gap (expanding down from above hunk)
	bottom int // extra lines shown at bottom of gap (expanding up from below hunk)
	all    bool
}

// New creates a DiffState comparing oldBuf and newBuf.
func New(oldBuf, newBuf *buffer.Buffer, lang *syntax.Language) *DiffState {
	if oldBuf == nil {
		oldBuf = buffer.New("")
	}
	if newBuf == nil {
		newBuf = buffer.New("")
	}
	oldEd := model.NewState(oldBuf, model.Options{ReadOnly: true, TabSize: 4, HighlightActiveLine: true})
	oldEd.SetLanguage(lang)
	newEd := model.NewState(newBuf, model.Options{ReadOnly: true, TabSize: 4, HighlightActiveLine: true})
	newEd.SetLanguage(lang)

	ds := &DiffState{
		Old:            oldBuf,
		New:            newBuf,
		OldEditor:      oldEd,
		NewEditor:      newEd,
		Mode:           ModeSplit,
		ContextLines:   3,
		ExpansionLines: 100,
		SplitRatio:     0.5,
		dirty:          true,
		expanded:       make(map[int]expandRange),
	}
	ds.Sync()
	return ds
}

// NewFromPatch constructs a read-only DiffState directly from a parsed FilePatch
// (useful when rendering git/PR diffs without full file contents).
func NewFromPatch(fp FilePatch, lang *syntax.Language) *DiffState {
	ds := New(buffer.New(""), buffer.New(""), lang)
	ds.SetPatch(fp)
	return ds
}

// SetPatch loads a FilePatch into the DiffState, populating synthetic old/new
// buffers with exact 1-based patch line numbers and hunk headers.
func (d *DiffState) SetPatch(fp FilePatch) {
	var oldLines, newLines []string
	var oldNums, newNums []int
	var hunks []Hunk
	headers := make(map[int]string)

	for _, ph := range fp.Hunks {
		if ph.Header != "" {
			headers[len(hunks)] = ph.Header
		}
		i := 0
		for i < len(ph.Lines) {
			l := ph.Lines[i]
			if l.Kind == PatchContext {
				oldLines = append(oldLines, l.Text)
				oldNums = append(oldNums, l.OldLine)
				newLines = append(newLines, l.Text)
				newNums = append(newNums, l.NewLine)
				i++
				continue
			}
			oldStart := len(oldLines)
			newStart := len(newLines)
			for i < len(ph.Lines) && ph.Lines[i].Kind != PatchContext {
				pl := ph.Lines[i]
				if pl.Kind == PatchDelete {
					oldLines = append(oldLines, pl.Text)
					oldNums = append(oldNums, pl.OldLine)
				} else if pl.Kind == PatchAdd {
					newLines = append(newLines, pl.Text)
					newNums = append(newNums, pl.NewLine)
				}
				i++
			}
			hunks = append(hunks, Hunk{
				OldStart: oldStart,
				OldEnd:   len(oldLines),
				NewStart: newStart,
				NewEnd:   len(newLines),
				Header:   ph.Header,
			})
		}
	}

	d.Old = buffer.New(strings.Join(oldLines, "\n"))
	d.New = buffer.New(strings.Join(newLines, "\n"))
	var lang *syntax.Language
	if d.NewEditor != nil {
		lang = d.NewEditor.Language()
	}
	d.OldEditor = model.NewState(d.Old, model.Options{ReadOnly: true, TabSize: 4, HighlightActiveLine: true})
	d.OldEditor.SetLanguage(lang)
	d.NewEditor = model.NewState(d.New, model.Options{ReadOnly: true, TabSize: 4, HighlightActiveLine: true})
	d.NewEditor.SetLanguage(lang)

	d.fromPatch = true
	d.patchOldNum = oldNums
	d.patchNewNum = newNums
	d.patchHeads = headers
	d.hunks = hunks
	d.oldVer = d.Old.Version()
	d.newVer = d.New.Version()
	d.expanded = make(map[int]expandRange)
	d.dirty = false
	d.version++
	d.rebuildRows()
}

// SetMode switches between ModeSplit and ModeUnified.
func (d *DiffState) SetMode(m Mode) {
	if d.Mode == m {
		return
	}
	d.Mode = m
	d.version++
	d.rebuildRows()
}

// SetEditable enables or disables editing of the New side (and optionally Old side).
func (d *DiffState) SetEditable(editable, editableOriginal bool) {
	d.Editable = editable
	d.EditableOriginal = editableOriginal
	if d.NewEditor != nil {
		d.NewEditor.Options.ReadOnly = !editable
	}
	if d.OldEditor != nil {
		d.OldEditor.Options.ReadOnly = !editableOriginal
	}
}

// SetIgnoreWhitespace toggles whitespace-insensitive line diffing.
func (d *DiffState) SetIgnoreWhitespace(ignore bool) {
	if d.IgnoreWhitespace == ignore {
		return
	}
	d.IgnoreWhitespace = ignore
	d.dirty = true
	d.Sync()
}

// SetExpandUnchanged toggles showing all unchanged lines without collapsing.
func (d *DiffState) SetExpandUnchanged(expand bool) {
	if d.ExpandUnchanged == expand {
		return
	}
	d.ExpandUnchanged = expand
	d.version++
	d.rebuildRows()
}

// SetBlocks replaces the inter-line review blocks anchored to diff lines.
func (d *DiffState) SetBlocks(blocks []ReviewBlock) {
	d.blocks = slices.Clone(blocks)
	d.version++
	d.rebuildRows()
}

// SetInlineMode switches intra-line diff highlighting (InlineWord, InlineChar, InlineNone).
func (d *DiffState) SetInlineMode(m InlineMode) {
	if d.InlineMode == m {
		return
	}
	d.InlineMode = m
	d.version++
	d.rebuildRows()
}

// SetFlags replaces line-level review flags on either side of the diff.
func (d *DiffState) SetFlags(flags []Flag) {
	d.flags = slices.Clone(flags)
	d.version++
}

// Flags returns all configured diff line flags.
func (d *DiffState) Flags() []Flag { return d.flags }

// SetSelectedRange sets or clears the active multi-line diff gutter selection.
func (d *DiffState) SetSelectedRange(r *LineRange) {
	if r == nil {
		d.SelectedRange = nil
	} else {
		nr := r.Normalized()
		d.SelectedRange = &nr
	}
	d.version++
}

// ScrollMarks returns overview scrollbar ticks for all changed rows.
func (d *DiffState) ScrollMarks() []ScrollMark {
	d.Sync()
	var marks []ScrollMark
	for i, r := range d.rows {
		switch r.Kind {
		case RowAdded:
			marks = append(marks, ScrollMark{Row: i, Role: model.RoleAdded})
		case RowDeleted:
			marks = append(marks, ScrollMark{Row: i, Role: model.RoleDeleted})
		case RowModified:
			marks = append(marks, ScrollMark{Row: i, Role: model.RoleModified})
		}
	}
	return marks
}

// FormatHunkPatch returns a git-apply-compatible unified diff for hunk idx alone.
func (d *DiffState) FormatHunkPatch(oldPath, newPath string, hunkIdx int) string {
	d.Sync()
	if hunkIdx < 0 || hunkIdx >= len(d.hunks) {
		return ""
	}
	oldLines := splitSnapshotLines(d.Old.Snapshot())
	newLines := splitSnapshotLines(d.New.Snapshot())
	return FormatSingleHunkPatch(oldPath, newPath, oldLines, newLines, d.hunks[hunkIdx], d.ContextLines)
}

// Version returns a monotonic revision counter incremented whenever hunks or rows change.
func (d *DiffState) Version() uint64 { return d.version }

// Hunks returns the current diff hunks (synced with latest buffer versions).
func (d *DiffState) Hunks() []Hunk {
	d.Sync()
	return d.hunks
}

// Rows returns the current aligned visual rows (synced with latest buffer versions).
func (d *DiffState) Rows() []DiffRow {
	d.Sync()
	return d.rows
}

// Stats returns the total number of added and deleted lines across all hunks.
func (d *DiffState) Stats() (added, deleted int) {
	d.Sync()
	for _, h := range d.hunks {
		deleted += h.OldEnd - h.OldStart
		added += h.NewEnd - h.NewStart
	}
	return added, deleted
}

// Sync refreshes hunks and aligned rows if either buffer changed since last sync.
// Returns true if the diff changed.
func (d *DiffState) Sync() bool {
	if d.OldEditor != nil {
		d.OldEditor.Sync()
	}
	if d.NewEditor != nil {
		d.NewEditor.Sync()
	}
	if d.fromPatch && !d.dirty && d.Old.Version() == d.oldVer && d.New.Version() == d.newVer {
		return false
	}
	ov := d.Old.Version()
	nv := d.New.Version()
	if !d.dirty && ov == d.oldVer && nv == d.newVer {
		return false
	}

	d.fromPatch = false
	d.patchOldNum = nil
	d.patchNewNum = nil
	d.patchHeads = nil

	oldSnap := d.Old.Snapshot()
	newSnap := d.New.Snapshot()
	oldLines := splitSnapshotLines(oldSnap)
	newLines := splitSnapshotLines(newSnap)

	d.hunks = DiffLines(oldLines, newLines, Options{IgnoreWhitespace: d.IgnoreWhitespace})
	d.oldVer = ov
	d.newVer = nv
	d.dirty = false
	d.version++
	d.rebuildRows()
	return true
}

// ExpandSeparator expands a collapsed unchanged separator by its OldStart anchor.
// dir < 0 expands upward from the bottom of the gap; dir > 0 expands downward
// from the top of the gap; all == true expands the entire gap.
func (d *DiffState) ExpandSeparator(oldStart int, dir int, all bool) {
	step := d.ExpansionLines
	if step <= 0 {
		step = 100
	}
	ex := d.expanded[oldStart]
	if all {
		ex.all = true
	} else if dir < 0 {
		ex.bottom += step
	} else {
		ex.top += step
	}
	d.expanded[oldStart] = ex
	d.version++
	d.rebuildRows()
}

// hunkLineEdit computes the exact byte edit in dstSnap that replaces lines
// [dstStart, dstEnd) with lines [srcStart, srcEnd) from srcSnap while
// preserving trailing-newline semantics at EOF in both directions.
func hunkLineEdit(dstSnap, srcSnap buffer.Snapshot, dstStart, dstEnd, srcStart, srcEnd int) buffer.Edit {
	nDst := 0
	if dstSnap.Len() > 0 {
		nDst = dstSnap.LineCount()
	}
	nSrc := 0
	if srcSnap.Len() > 0 {
		nSrc = srcSnap.LineCount()
	}
	dstStart = max(0, min(dstStart, nDst))
	dstEnd = max(dstStart, min(dstEnd, nDst))
	srcStart = max(0, min(srcStart, nSrc))
	srcEnd = max(srcStart, min(srcEnd, nSrc))

	hasMid := srcStart < srcEnd
	if !hasMid {
		if dstStart == dstEnd {
			return buffer.Edit{}
		}
		if dstEnd < nDst {
			return buffer.Edit{
				Start: dstSnap.LineStart(dstStart),
				End:   dstSnap.LineStart(dstEnd),
			}
		}
		if dstStart == 0 {
			return buffer.Edit{Start: 0, End: dstSnap.Len()}
		}
		start := dstSnap.LineStart(dstStart)
		if start > 0 && dstSnap.ByteAt(start-1) == '\n' {
			start--
		}
		return buffer.Edit{Start: start, End: dstSnap.Len()}
	}

	midStart := srcSnap.LineStart(srcStart)
	_, midEnd := srcSnap.LineRange(srcEnd - 1)
	midText := srcSnap.Slice(midStart, midEnd)

	if dstEnd < nDst {
		return buffer.Edit{
			Start: dstSnap.LineStart(dstStart),
			End:   dstSnap.LineStart(dstEnd),
			Text:  midText + "\n",
		}
	}
	if dstStart == 0 {
		return buffer.Edit{Start: 0, End: dstSnap.Len(), Text: midText}
	}
	if dstStart < nDst {
		return buffer.Edit{
			Start: dstSnap.LineStart(dstStart),
			End:   dstSnap.Len(),
			Text:  midText,
		}
	}
	return buffer.Edit{
		Start: dstSnap.Len(),
		End:   dstSnap.Len(),
		Text:  "\n" + midText,
	}
}

// RevertHunk restores the old lines of hunk idx into the New buffer as a single
// named undo step ("revert"). Returns false if idx is out of range or read-only.
func (d *DiffState) RevertHunk(idx int) bool {
	d.Sync()
	if idx < 0 || idx >= len(d.hunks) {
		return false
	}
	if d.NewEditor != nil && d.NewEditor.Options.ReadOnly {
		return false
	}
	h := d.hunks[idx]
	edit := hunkLineEdit(d.New.Snapshot(), d.Old.Snapshot(), h.NewStart, h.NewEnd, h.OldStart, h.OldEnd)

	d.New.Transact("revert", func() {
		_ = d.New.Edit(edit)
	})
	d.Sync()
	return true
}

// AcceptHunk copies the new lines of hunk idx into the Old buffer as a single
// named undo step ("accept").
func (d *DiffState) AcceptHunk(idx int) bool {
	d.Sync()
	if idx < 0 || idx >= len(d.hunks) {
		return false
	}
	h := d.hunks[idx]
	edit := hunkLineEdit(d.Old.Snapshot(), d.New.Snapshot(), h.OldStart, h.OldEnd, h.NewStart, h.NewEnd)

	d.Old.Transact("accept", func() {
		_ = d.Old.Edit(edit)
	})
	d.Sync()
	return true
}

// NextHunkRow returns the row index of the first row of the next hunk strictly
// after fromRow (wrapping around to the first hunk). Returns -1 if no hunks.
func (d *DiffState) NextHunkRow(fromRow int) int {
	d.Sync()
	first := -1
	prevHunk := -1
	for i, r := range d.rows {
		if r.HunkIndex >= 0 && r.HunkIndex != prevHunk {
			if first < 0 {
				first = i
			}
			if i > fromRow {
				return i
			}
			prevHunk = r.HunkIndex
		}
	}
	return first
}

// PrevHunkRow returns the row index of the first row of the previous hunk
// strictly before fromRow (wrapping around to the last hunk). Returns -1 if no hunks.
func (d *DiffState) PrevHunkRow(fromRow int) int {
	d.Sync()
	var starts []int
	prevHunk := -1
	for i, r := range d.rows {
		if r.HunkIndex >= 0 && r.HunkIndex != prevHunk {
			starts = append(starts, i)
			prevHunk = r.HunkIndex
		}
	}
	if len(starts) == 0 {
		return -1
	}
	for i := len(starts) - 1; i >= 0; i-- {
		if starts[i] < fromRow {
			return starts[i]
		}
	}
	return starts[len(starts)-1]
}

func (d *DiffState) rebuildRows() {
	oldSnap := d.Old.Snapshot()
	newSnap := d.New.Snapshot()
	oldLines := splitSnapshotLines(oldSnap)
	newLines := splitSnapshotLines(newSnap)
	nOld := len(oldLines)
	nNew := len(newLines)

	oldNum := func(line int) int {
		if line < 0 {
			return 0
		}
		if d.fromPatch && line < len(d.patchOldNum) {
			return d.patchOldNum[line]
		}
		return line + 1
	}
	newNum := func(line int) int {
		if line < 0 {
			return 0
		}
		if d.fromPatch && line < len(d.patchNewNum) {
			return d.patchNewNum[line]
		}
		return line + 1
	}

	ctx := d.ContextLines
	if ctx < 0 {
		ctx = 0
	}
	step := d.ExpansionLines
	if step <= 0 {
		step = 100
	}

	var rows []DiffRow
	sepID := 0

	appendBlocks := func(side DiffSide, line int) {
		if line < 0 || len(d.blocks) == 0 {
			return
		}
		for i := range d.blocks {
			b := &d.blocks[i]
			if b.Side == side && b.Line == line {
				rows = append(rows, DiffRow{
					Kind:      RowBlock,
					HunkIndex: -1,
					OldLine:   -1,
					NewLine:   -1,
					Block:     b,
				})
			}
		}
	}

	emitUnchanged := func(o0, n0, count int, isFirst, isLast bool) {
		if count <= 0 {
			return
		}
		if d.ExpandUnchanged || d.fromPatch || len(d.hunks) == 0 {
			for k := 0; k < count; k++ {
				ol, nl := o0+k, n0+k
				rows = append(rows, DiffRow{
					Kind:       RowUnchanged,
					HunkIndex:  -1,
					OldLine:    ol,
					NewLine:    nl,
					OldLineNum: oldNum(ol),
					NewLineNum: newNum(nl),
				})
				appendBlocks(SideOld, ol)
				appendBlocks(SideNew, nl)
			}
			return
		}

		ex := d.expanded[o0]
		topKeep := 0
		if !isFirst {
			topKeep = ctx + ex.top
		}
		botKeep := 0
		if !isLast {
			botKeep = ctx + ex.bottom
		}
		if ex.all || topKeep+botKeep >= count {
			for k := 0; k < count; k++ {
				ol, nl := o0+k, n0+k
				rows = append(rows, DiffRow{
					Kind:       RowUnchanged,
					HunkIndex:  -1,
					OldLine:    ol,
					NewLine:    nl,
					OldLineNum: oldNum(ol),
					NewLineNum: newNum(nl),
				})
				appendBlocks(SideOld, ol)
				appendBlocks(SideNew, nl)
			}
			return
		}

		for k := 0; k < topKeep; k++ {
			ol, nl := o0+k, n0+k
			rows = append(rows, DiffRow{
				Kind:       RowUnchanged,
				HunkIndex:  -1,
				OldLine:    ol,
				NewLine:    nl,
				OldLineNum: oldNum(ol),
				NewLineNum: newNum(nl),
			})
			appendBlocks(SideOld, ol)
			appendBlocks(SideNew, nl)
		}

		hidden := count - topKeep - botKeep
		sep := &SeparatorInfo{
			ID:         sepID,
			OldStart:   o0,
			OldEnd:     o0 + count,
			NewStart:   n0,
			NewEnd:     n0 + count,
			Hidden:     hidden,
			First:      isFirst,
			Last:       isLast,
			ExpandStep: step,
		}
		sepID++
		rows = append(rows, DiffRow{
			Kind:      RowSeparator,
			HunkIndex: -1,
			OldLine:   -1,
			NewLine:   -1,
			Separator: sep,
		})

		for k := count - botKeep; k < count; k++ {
			ol, nl := o0+k, n0+k
			rows = append(rows, DiffRow{
				Kind:       RowUnchanged,
				HunkIndex:  -1,
				OldLine:    ol,
				NewLine:    nl,
				OldLineNum: oldNum(ol),
				NewLineNum: newNum(nl),
			})
			appendBlocks(SideOld, ol)
			appendBlocks(SideNew, nl)
		}
	}

	curOld, curNew := 0, 0
	for hi, h := range d.hunks {
		if d.fromPatch {
			if hdr, ok := d.patchHeads[hi]; ok && hdr != "" {
				sep := &SeparatorInfo{
					ID:     sepID,
					Header: hdr,
				}
				sepID++
				rows = append(rows, DiffRow{
					Kind:      RowSeparator,
					HunkIndex: -1,
					OldLine:   -1,
					NewLine:   -1,
					Separator: sep,
				})
			}
		}

		gap := h.OldStart - curOld
		if gap > 0 {
			emitUnchanged(curOld, curNew, gap, hi == 0, false)
		}

		oldCount := h.OldEnd - h.OldStart
		newCount := h.NewEnd - h.NewStart

		// Compute intra-line spans for paired lines according to InlineMode.
		pairCount := min(oldCount, newCount)
		oldSpans := make([][]InlineSpan, pairCount)
		newSpans := make([][]InlineSpan, pairCount)
		if d.InlineMode != InlineNone {
			for k := 0; k < pairCount; k++ {
				if d.InlineMode == InlineChar {
					oldSpans[k], newSpans[k] = DiffChars(oldLines[h.OldStart+k], newLines[h.NewStart+k])
				} else {
					oldSpans[k], newSpans[k] = DiffWords(oldLines[h.OldStart+k], newLines[h.NewStart+k])
				}
			}
		}

		if d.Mode == ModeSplit {
			total := max(oldCount, newCount)
			for k := 0; k < total; k++ {
				ol, nl := -1, -1
				var osp, nsp []InlineSpan
				kind := RowModified
				if k < oldCount {
					ol = h.OldStart + k
				}
				if k < newCount {
					nl = h.NewStart + k
				}
				if k < pairCount {
					osp = oldSpans[k]
					nsp = newSpans[k]
				}
				switch {
				case ol < 0:
					kind = RowAdded
				case nl < 0:
					kind = RowDeleted
				default:
					kind = RowModified
				}
				rows = append(rows, DiffRow{
					Kind:       kind,
					HunkIndex:  hi,
					OldLine:    ol,
					NewLine:    nl,
					OldLineNum: oldNum(ol),
					NewLineNum: newNum(nl),
					OldSpans:   osp,
					NewSpans:   nsp,
				})
				appendBlocks(SideOld, ol)
				appendBlocks(SideNew, nl)
			}
		} else {
			// ModeUnified: emit deleted lines first, then added lines.
			for k := 0; k < oldCount; k++ {
				ol := h.OldStart + k
				var osp []InlineSpan
				if k < pairCount {
					osp = oldSpans[k]
				}
				rows = append(rows, DiffRow{
					Kind:       RowDeleted,
					HunkIndex:  hi,
					OldLine:    ol,
					NewLine:    -1,
					OldLineNum: oldNum(ol),
					NewLineNum: 0,
					OldSpans:   osp,
				})
				appendBlocks(SideOld, ol)
			}
			for k := 0; k < newCount; k++ {
				nl := h.NewStart + k
				var nsp []InlineSpan
				if k < pairCount {
					nsp = newSpans[k]
				}
				rows = append(rows, DiffRow{
					Kind:       RowAdded,
					HunkIndex:  hi,
					OldLine:    -1,
					NewLine:    nl,
					OldLineNum: 0,
					NewLineNum: newNum(nl),
					NewSpans:   nsp,
				})
				appendBlocks(SideNew, nl)
			}
		}

		curOld = h.OldEnd
		curNew = h.NewEnd
	}

	tail := min(nOld-curOld, nNew-curNew)
	if tail > 0 {
		emitUnchanged(curOld, curNew, tail, len(d.hunks) == 0, true)
	}

	d.rows = rows
}

func splitSnapshotLines(snap buffer.Snapshot) []string {
	if snap.Len() == 0 {
		return nil
	}
	n := snap.LineCount()
	out := make([]string, n)
	for i := 0; i < n; i++ {
		out[i] = snap.Line(i)
	}
	return out
}

// GutterStatus classifies a line's git-diff status relative to a base buffer.
type GutterStatus uint8

const (
	GutterUnchanged GutterStatus = iota
	GutterAdded
	GutterModified
	GutterDeletedAbove
	GutterDeletedBelow
)

// GutterDiff tracks line-level git-diff markers between a base buffer and a
// live editor buffer, producing semantic model.GutterMark values on demand.
type GutterDiff struct {
	base  *buffer.Buffer
	cur   *buffer.Buffer
	baseV uint64
	curV  uint64
	hunks []Hunk
	dirty bool
}

// NewGutterDiff creates a git-gutter tracker comparing base to cur.
func NewGutterDiff(base, cur *buffer.Buffer) *GutterDiff {
	g := &GutterDiff{base: base, cur: cur, dirty: true}
	g.Sync()
	return g
}

// Sync updates hunks if either buffer changed. Returns true if updated.
func (g *GutterDiff) Sync() bool {
	if g.base == nil || g.cur == nil {
		return false
	}
	bv, cv := g.base.Version(), g.cur.Version()
	if !g.dirty && bv == g.baseV && cv == g.curV {
		return false
	}
	g.hunks = DiffLines(splitSnapshotLines(g.base.Snapshot()), splitSnapshotLines(g.cur.Snapshot()), Options{})
	g.baseV = bv
	g.curV = cv
	g.dirty = false
	return true
}

// Hunks returns the current git-diff hunks.
func (g *GutterDiff) Hunks() []Hunk {
	g.Sync()
	return g.hunks
}

// GutterMarks returns styleless model.GutterMark annotations ready to be passed
// to model.State.SetGutterMarks.
func (g *GutterDiff) GutterMarks() []model.GutterMark {
	g.Sync()
	if len(g.hunks) == 0 || g.cur == nil {
		return nil
	}
	maxLine := g.cur.Snapshot().LineCount() - 1
	if maxLine < 0 {
		maxLine = 0
	}
	var marks []model.GutterMark
	for _, h := range g.hunks {
		switch h.Kind() {
		case HunkAdded:
			for l := h.NewStart; l < h.NewEnd; l++ {
				marks = append(marks, model.GutterMark{
					Line: l,
					Kind: model.GutterMarkBar,
					Role: model.RoleAdded,
				})
			}
		case HunkModified:
			for l := h.NewStart; l < h.NewEnd; l++ {
				marks = append(marks, model.GutterMark{
					Line: l,
					Kind: model.GutterMarkBar,
					Role: model.RoleModified,
				})
			}
		case HunkDeleted:
			line := h.NewStart
			if line > maxLine {
				line = maxLine
			}
			marks = append(marks, model.GutterMark{
				Line: line,
				Kind: model.GutterMarkDeletedTriangle,
				Role: model.RoleDeleted,
			})
		}
	}
	return marks
}

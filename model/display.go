package model

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"ekesti.dev/etch-editor/buffer"
	"ekesti.dev/etch-editor/syntax"
)

// LineRange is an inclusive 0-based line range [StartLine, EndLine].
type LineRange struct {
	StartLine int
	EndLine   int
}

// Inlay is virtual inline text injected at byte Offset without modifying the
// buffer (e.g., LSP type hints in Lane 0 and parameter hints in Lane 1).
type Inlay struct {
	Offset       int
	Text         string
	Lane         uint8
	PaddingLeft  bool
	PaddingRight bool
	Tooltip      string
	Data         any
}

// Replacement reserves inline horizontal Width for an interactive widget
// rendered by the view layer (e.g., a clickable color swatch before #RRGGBB).
type Replacement struct {
	Start int
	End   int
	Width float32
	Key   string
	Data  any
}

// Block reserves an inter-line vertical slot of Height DIPs rendered as a
// mounted UI subtree between buffer lines (e.g., inline git peek, diagnostic
// card, code lens, diff review annotation, or conflict action bar).
type Block struct {
	AfterLine int // 0-based line index; when Above is true, renders directly above AfterLine
	Above     bool
	Height    float32
	Key       string
	Data      any
}

// DisplayRowKind distinguishes wrapped buffer text rows from inter-line blocks.
type DisplayRowKind uint8

const (
	RowText DisplayRowKind = iota
	RowBlock
)

// DisplayRow is one visual row in the projected editor viewport.
type DisplayRow struct {
	Kind       DisplayRowKind
	Y          float32
	Height     float32
	BufferLine int // 0-based buffer line (for RowText, or anchor line for RowBlock)
	WrapStart  int // byte offset within BufferLine (for RowText)
	WrapEnd    int // byte offset end within BufferLine (for RowText)
	WrapIndex  int // 0 for first visual row of BufferLine, 1.. for continuations
	WrapIndent int // leading visual columns of indent on continuation rows
	FoldedEnd  int // > BufferLine when a collapsed fold starts on this line
	BlockIndex int // index into State.Blocks() when Kind == RowBlock
}

// DisplayMap holds the projected visual rows for a State at a given lineHeight
// and wrap column budget. All queries are O(log N) binary searches.
type DisplayMap struct {
	version    uint64
	rev        uint64
	lineHeight float32
	wrapCols   int
	rows       []DisplayRow
	totalH     float32
}

// RowCount returns the total number of projected display rows (text + blocks).
func (d *DisplayMap) RowCount() int { return len(d.rows) }

// Row returns the i-th DisplayRow.
func (d *DisplayMap) Row(i int) DisplayRow { return d.rows[i] }

// TotalHeight returns the total projected vertical extent in DIPs.
func (d *DisplayMap) TotalHeight() float32 { return d.totalH }

// RowAtY returns the DisplayRow index containing vertical offset y (clamped).
func (d *DisplayMap) RowAtY(y float32) int {
	if len(d.rows) == 0 {
		return 0
	}
	if y <= 0 {
		return 0
	}
	if y >= d.totalH {
		return len(d.rows) - 1
	}
	lo, hi := 0, len(d.rows)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if d.rows[mid].Y+d.rows[mid].Height <= y {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo >= len(d.rows) {
		return len(d.rows) - 1
	}
	return lo
}

// VisibleRows returns the half-open index range [first, last) of DisplayRows
// intersecting vertical range [y0, y1].
func (d *DisplayMap) VisibleRows(y0, y1 float32) (first, last int) {
	if len(d.rows) == 0 || y1 <= 0 || y0 >= d.totalH {
		return 0, 0
	}
	first = d.RowAtY(max(0, y0))
	last = d.RowAtY(min(d.totalH, y1)) + 1
	if last > len(d.rows) {
		last = len(d.rows)
	}
	return first, last
}

// BufferLineToRow returns the first DisplayRow index representing 0-based line
// (or the nearest visible row if line is collapsed inside a fold).
func (d *DisplayMap) BufferLineToRow(line int) int {
	if len(d.rows) == 0 {
		return 0
	}
	lo, hi := 0, len(d.rows)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if d.rows[mid].BufferLine < line {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo >= len(d.rows) {
		return len(d.rows) - 1
	}
	for lo < len(d.rows) && d.rows[lo].Kind == RowBlock && d.rows[lo].BufferLine == line {
		lo++
	}
	if lo >= len(d.rows) {
		return len(d.rows) - 1
	}
	return lo
}

// Display returns the up-to-date DisplayMap for lineHeight and wrapCols
// (pass wrapCols <= 0 when SoftWrap is off). Rebuilds lazily only when stale.
func (st *State) Display(lineHeight float32, wrapCols int) *DisplayMap {
	st.Sync()
	if lineHeight <= 0 {
		lineHeight = 20
	}
	if !st.Options.SoftWrap {
		wrapCols = 0
	} else if st.Options.WrapColumn > 0 && (wrapCols <= 0 || st.Options.WrapColumn < wrapCols) {
		wrapCols = st.Options.WrapColumn
	}
	snap := st.Buffer.Snapshot()
	if st.display != nil && !st.displayDirty &&
		st.display.version == snap.Version() &&
		st.display.rev == st.rev &&
		st.display.lineHeight == lineHeight &&
		st.display.wrapCols == wrapCols {
		return st.display
	}
	dm := buildDisplayMap(snap, st, lineHeight, wrapCols)
	st.display = dm
	st.displayDirty = false
	return dm
}

func buildDisplayMap(snap buffer.Snapshot, st *State, lineHeight float32, wrapCols int) *DisplayMap {
	lc := snap.LineCount()
	// Merge collapsed folds and hidden ranges into a sorted skip list.
	type skipSpan struct {
		start  int // first visible/start line (for folds) or first hidden line
		end    int // inclusive last hidden line
		isFold bool
	}
	var skips []skipSpan
	for _, f := range st.folds {
		if f.EndLine > f.StartLine {
			skips = append(skips, skipSpan{start: f.StartLine, end: min(lc-1, f.EndLine), isFold: true})
		}
	}
	for _, h := range st.hiddenRanges {
		if h.EndLine >= h.StartLine {
			skips = append(skips, skipSpan{start: max(0, h.StartLine), end: min(lc-1, h.EndLine), isFold: false})
		}
	}
	slices.SortFunc(skips, func(a, b skipSpan) int {
		if c := cmp.Compare(a.start, b.start); c != 0 {
			return c
		}
		return cmp.Compare(b.end, a.end)
	})

	// Index blocks by anchor line.
	var aboveBlocks map[int][]int
	var belowBlocks map[int][]int
	if len(st.blocks) > 0 {
		aboveBlocks = make(map[int][]int)
		belowBlocks = make(map[int][]int)
		for idx, blk := range st.blocks {
			if blk.Height <= 0 {
				continue
			}
			ln := max(0, min(lc-1, blk.AfterLine))
			if blk.Above {
				aboveBlocks[ln] = append(aboveBlocks[ln], idx)
			} else {
				belowBlocks[ln] = append(belowBlocks[ln], idx)
			}
		}
	}

	rows := make([]DisplayRow, 0, lc+len(st.blocks))
	y := float32(0)
	skipIdx := 0

	appendBlocks := func(m map[int][]int, ln int) {
		if m == nil {
			return
		}
		for _, bi := range m[ln] {
			h := st.blocks[bi].Height
			rows = append(rows, DisplayRow{
				Kind:       RowBlock,
				Y:          y,
				Height:     h,
				BufferLine: ln,
				BlockIndex: bi,
			})
			y += h
		}
	}

	for ln := 0; ln < lc; ln++ {
		// Advance past skips that ended before ln.
		for skipIdx < len(skips) && skips[skipIdx].end < ln {
			skipIdx++
		}
		// Check if ln is completely hidden by a non-fold hiddenRange.
		if skipIdx < len(skips) && !skips[skipIdx].isFold && ln >= skips[skipIdx].start && ln <= skips[skipIdx].end {
			ln = skips[skipIdx].end
			continue
		}

		// Determine if a fold begins on ln.
		foldedEnd := 0
		if skipIdx < len(skips) && skips[skipIdx].isFold && skips[skipIdx].start == ln {
			foldedEnd = skips[skipIdx].end
		}

		appendBlocks(aboveBlocks, ln)

		if wrapCols <= 0 {
			_, lEnd := snap.LineRange(ln)
			lStart := snap.LineStart(ln)
			rows = append(rows, DisplayRow{
				Kind:       RowText,
				Y:          y,
				Height:     lineHeight,
				BufferLine: ln,
				WrapStart:  0,
				WrapEnd:    lEnd - lStart,
				WrapIndex:  0,
				FoldedEnd:  foldedEnd,
			})
			y += lineHeight
		} else {
			line := snap.Line(ln)
			segs := wrapLineSegments(line, wrapCols, st.Options.TabSize, st.Options.WrapIndent)
			for wi, seg := range segs {
				fe := 0
				if wi == len(segs)-1 {
					fe = foldedEnd
				}
				rows = append(rows, DisplayRow{
					Kind:       RowText,
					Y:          y,
					Height:     lineHeight,
					BufferLine: ln,
					WrapStart:  seg.start,
					WrapEnd:    seg.end,
					WrapIndex:  wi,
					WrapIndent: seg.indent,
					FoldedEnd:  fe,
				})
				y += lineHeight
			}
		}

		appendBlocks(belowBlocks, ln)

		if foldedEnd > ln {
			ln = foldedEnd
		}
	}

	return &DisplayMap{
		version:    snap.Version(),
		rev:        st.rev,
		lineHeight: lineHeight,
		wrapCols:   wrapCols,
		rows:       rows,
		totalH:     y,
	}
}

type wrapSeg struct {
	start, end int
	indent     int
}

func wrapLineSegments(line string, maxCols, tabSize int, mode WrapIndentMode) []wrapSeg {
	if len(line) == 0 || maxCols <= 4 {
		return []wrapSeg{{start: 0, end: len(line)}}
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	// Compute continuation indent columns.
	contIndent := 0
	if mode != WrapIndentNone {
		for i := 0; i < len(line); i++ {
			if line[i] == ' ' {
				contIndent++
			} else if line[i] == '\t' {
				contIndent += tabSize - (contIndent % tabSize)
			} else {
				break
			}
		}
		if mode == WrapIndentDeeper {
			contIndent += tabSize
		}
		if contIndent > maxCols/2 {
			contIndent = maxCols / 2
		}
	}

	var out []wrapSeg
	segStart := 0
	col := 0
	lastSpace := -1
	for i := 0; i < len(line); {
		r, sz := utf8.DecodeRuneInString(line[i:])
		w := 1
		if r == '\t' {
			w = tabSize - (col % tabSize)
		} else if r >= 0x1100 {
			w = 2 // coarse CJK/wide-char column estimate for headless wrap
		}
		limit := maxCols
		indent := 0
		if len(out) > 0 {
			indent = contIndent
			limit = max(4, maxCols-contIndent)
		}
		if col+w > limit && i > segStart {
			cut := i
			if lastSpace > segStart {
				cut = lastSpace
			}
			out = append(out, wrapSeg{start: segStart, end: cut, indent: indent})
			segStart = cut
			col = 0
			lastSpace = -1
			if cut < i {
				// Recompute col from cut to i.
				for j := cut; j < i; {
					_, jsz := utf8.DecodeRuneInString(line[j:])
					col++
					j += jsz
				}
			}
			continue
		}
		if r == ' ' || r == '\t' {
			lastSpace = i + sz
		}
		col += w
		i += sz
	}
	indent := 0
	if len(out) > 0 {
		indent = contIndent
	}
	out = append(out, wrapSeg{start: segStart, end: len(line), indent: indent})
	return out
}

// --- Folding, Hidden Ranges, Inlays, Replacements, Blocks & Sticky Headers ---

// SetManualFoldRanges supplies explicit fold ranges (e.g. from LSP
// textDocument/foldingRange), overriding the language's built-in Folder when non-empty.
func (st *State) SetManualFoldRanges(ranges []syntax.FoldRange) {
	st.manualFolds = slices.Clone(ranges)
	slices.SortFunc(st.manualFolds, func(a, b syntax.FoldRange) int {
		if a.StartLine != b.StartLine {
			return cmp.Compare(a.StartLine, b.StartLine)
		}
		return cmp.Compare(a.EndLine, b.EndLine)
	})
	st.availFoldsValid = false
	st.bumpRev()
}

func (st *State) cachedAvailableFolds() []syntax.FoldRange {
	if st.Options.NoFolding {
		return nil
	}
	if len(st.manualFolds) > 0 {
		return st.manualFolds
	}
	snap := st.Snapshot()
	lang := st.Language()
	if st.availFoldsValid && st.availFoldsVer == snap.Version() && st.availFoldsLang == lang && st.availFoldsTab == st.Options.TabSize {
		return st.availFolds
	}
	folder := lang.Folder
	if folder == nil {
		folder = syntax.IndentFolder{TabSize: st.Options.TabSize}
	}
	ranges := folder.FoldRanges(snap)
	slices.SortFunc(ranges, func(a, b syntax.FoldRange) int {
		if a.StartLine != b.StartLine {
			return cmp.Compare(a.StartLine, b.StartLine)
		}
		return cmp.Compare(a.EndLine, b.EndLine)
	})
	st.availFolds = ranges
	st.availFoldsVer = snap.Version()
	st.availFoldsLang = lang
	st.availFoldsTab = st.Options.TabSize
	st.availFoldsValid = true
	return st.availFolds
}

// AvailableFoldRanges returns all foldable ranges for the current snapshot.
func (st *State) AvailableFoldRanges() []syntax.FoldRange {
	return slices.Clone(st.cachedAvailableFolds())
}

// HasFoldableAt reports in O(log F) with zero allocations whether a foldable
// region begins at 0-based line.
func (st *State) HasFoldableAt(line int) bool {
	ranges := st.cachedAvailableFolds()
	lo, hi := 0, len(ranges)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if ranges[mid].StartLine < line {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo < len(ranges) && ranges[lo].StartLine == line
}

// FoldedRanges returns a copy of currently collapsed fold ranges.
func (st *State) FoldedRanges() []syntax.FoldRange {
	st.Sync()
	return slices.Clone(st.folds)
}

// IsFoldedAt reports whether a collapsed fold starts on 0-based line.
func (st *State) IsFoldedAt(line int) bool {
	for _, f := range st.folds {
		if f.StartLine == line {
			return true
		}
	}
	return false
}

// FoldAt collapses the innermost foldable range containing line.
func (st *State) FoldAt(line int) bool {
	if st.Options.NoFolding {
		return false
	}
	avail := st.AvailableFoldRanges()
	bestIdx := -1
	for i, r := range avail {
		if line >= r.StartLine && line <= r.EndLine && !st.IsFoldedAt(r.StartLine) {
			if bestIdx < 0 || (r.EndLine-r.StartLine) < (avail[bestIdx].EndLine-avail[bestIdx].StartLine) {
				bestIdx = i
			}
		}
	}
	if bestIdx < 0 {
		return false
	}
	st.addFold(avail[bestIdx])
	return true
}

// UnfoldAt expands the collapsed fold covering or starting on line.
func (st *State) UnfoldAt(line int) bool {
	for i, f := range st.folds {
		if line >= f.StartLine && line <= f.EndLine {
			st.folds = slices.Delete(st.folds, i, i+1)
			st.displayDirty = true
			st.bumpRev()
			return true
		}
	}
	return false
}

// ToggleFoldAt toggles folding at line.
func (st *State) ToggleFoldAt(line int) bool {
	if st.IsFoldedAt(line) {
		return st.UnfoldAt(line)
	}
	return st.FoldAt(line)
}

// FoldRecursiveAt collapses the fold at line and all nested folds inside it.
func (st *State) FoldRecursiveAt(line int) bool {
	if st.Options.NoFolding {
		return false
	}
	avail := st.AvailableFoldRanges()
	var outer *syntax.FoldRange
	for i := range avail {
		r := avail[i]
		if line >= r.StartLine && line <= r.EndLine {
			if outer == nil || (r.EndLine-r.StartLine) < (outer.EndLine-outer.StartLine) {
				cp := r
				outer = &cp
			}
		}
	}
	if outer == nil {
		return false
	}
	changed := false
	for _, r := range avail {
		if r.StartLine >= outer.StartLine && r.EndLine <= outer.EndLine {
			if st.addFold(r) {
				changed = true
			}
		}
	}
	return changed
}

// UnfoldRecursiveAt expands the fold at line and all nested folds inside it.
func (st *State) UnfoldRecursiveAt(line int) bool {
	var target *syntax.FoldRange
	for i := range st.folds {
		f := st.folds[i]
		if line >= f.StartLine && line <= f.EndLine {
			cp := f
			target = &cp
			break
		}
	}
	if target == nil {
		return false
	}
	out := st.folds[:0]
	for _, f := range st.folds {
		if f.StartLine >= target.StartLine && f.EndLine <= target.EndLine {
			continue
		}
		out = append(out, f)
	}
	st.folds = out
	st.displayDirty = true
	st.bumpRev()
	return true
}

// FoldAll collapses all foldable regions.
func (st *State) FoldAll() bool {
	if st.Options.NoFolding {
		return false
	}
	avail := st.AvailableFoldRanges()
	if len(avail) == 0 {
		return false
	}
	changed := false
	for _, r := range avail {
		if st.addFold(r) {
			changed = true
		}
	}
	return changed
}

// UnfoldAll expands every collapsed fold.
func (st *State) UnfoldAll() bool {
	if len(st.folds) == 0 {
		return false
	}
	st.folds = nil
	st.displayDirty = true
	st.bumpRev()
	return true
}

// FoldImports collapses all FoldImports regions (e.g., Go import (...) blocks).
func (st *State) FoldImports() bool {
	if st.Options.NoFolding {
		return false
	}
	changed := false
	for _, r := range st.AvailableFoldRanges() {
		if r.Kind == syntax.FoldImports {
			if st.addFold(r) {
				changed = true
			}
		}
	}
	return changed
}

// FoldLevel collapses all foldable regions at nesting depth == level (1-based).
func (st *State) FoldLevel(level int) bool {
	if st.Options.NoFolding || level < 1 {
		return false
	}
	avail := st.AvailableFoldRanges()
	changed := false
	for _, r := range avail {
		depth := 1
		for _, other := range avail {
			if other.StartLine < r.StartLine && other.EndLine >= r.EndLine {
				depth++
			}
		}
		if depth == level {
			if st.addFold(r) {
				changed = true
			}
		}
	}
	return changed
}

func (st *State) addFold(r syntax.FoldRange) bool {
	if r.EndLine <= r.StartLine {
		return false
	}
	for _, existing := range st.folds {
		if existing.StartLine == r.StartLine && existing.EndLine == r.EndLine {
			return false
		}
	}
	st.folds = append(st.folds, r)
	slices.SortFunc(st.folds, func(a, b syntax.FoldRange) int {
		if a.StartLine != b.StartLine {
			return a.StartLine - b.StartLine
		}
		return b.EndLine - a.EndLine
	})
	st.displayDirty = true
	st.bumpRev()
	return true
}

// SetHiddenRanges hides line spans completely (used by DiffView to collapse
// unchanged context regions).
func (st *State) SetHiddenRanges(ranges []LineRange) {
	st.hiddenRanges = slices.Clone(ranges)
	st.displayDirty = true
	st.bumpRev()
}

// SetInlays replaces virtual inline hints (sorted by Offset, then Lane).
func (st *State) SetInlays(inlays []Inlay) {
	st.inlays = slices.Clone(inlays)
	slices.SortStableFunc(st.inlays, func(a, b Inlay) int {
		if c := cmp.Compare(a.Offset, b.Offset); c != 0 {
			return c
		}
		return cmp.Compare(a.Lane, b.Lane)
	})
	st.bumpRev()
}

// Inlays returns all configured inline inlays.
func (st *State) Inlays() []Inlay { return st.inlays }

// SetReplacements replaces inline widget replacements (sorted by Start).
func (st *State) SetReplacements(reps []Replacement) {
	st.replacements = slices.Clone(reps)
	slices.SortStableFunc(st.replacements, func(a, b Replacement) int {
		return cmp.Compare(a.Start, b.Start)
	})
	st.bumpRev()
}

// Replacements returns all configured inline replacements.
func (st *State) Replacements() []Replacement { return st.replacements }

// SetBlocks replaces inter-line block widget slots.
func (st *State) SetBlocks(blocks []Block) {
	st.blocks = slices.Clone(blocks)
	st.displayDirty = true
	st.bumpRev()
}

// Blocks returns all configured inter-line blocks.
func (st *State) Blocks() []Block { return st.blocks }

// StickyHeaders returns up to maxHeaders enclosing fold start lines that
// surround topLine (for pinning function/struct headers at the top of the viewport).
func (st *State) StickyHeaders(topLine, maxHeaders int) []int {
	if maxHeaders <= 0 || topLine <= 0 {
		return nil
	}
	avail := st.cachedAvailableFolds()
	var out []int
	for _, r := range avail {
		if r.StartLine >= topLine {
			break
		}
		if r.Kind != syntax.FoldRegion {
			continue
		}
		if r.EndLine >= topLine {
			// Skip lines that are empty or closing braces.
			if strings.TrimSpace(st.Buffer.Line(r.StartLine)) == "" {
				continue
			}
			out = append(out, r.StartLine)
			if len(out) >= maxHeaders {
				break
			}
		}
	}
	return out
}

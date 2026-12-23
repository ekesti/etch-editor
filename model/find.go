package model

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"ekesti.dev/etch-editor/buffer"
)

// FindOpts configures incremental Find & Replace.
type FindOpts struct {
	Query         string
	Replacement   string
	CaseSensitive bool
	WholeWord     bool
	Regex         bool
	InSelection   bool
}

// FindState tracks headless Find & Replace state and matches.
type FindState struct {
	Open       bool
	Replacing  bool
	Opts       FindOpts
	Matches    []buffer.Range
	Active     int // 0-based active match index, or -1 when none
	Err        error
	scopeRange buffer.Range
	hasScope   bool
}

// OpenFind opens the Find (or Find & Replace) controller, seeding Query from
// a single-line non-empty selection if present.
func (st *State) OpenFind(replacing bool) {
	snap := st.Snapshot()
	st.Find.Open = true
	st.Find.Replacing = replacing
	prim := st.sels[st.primary]
	if !prim.Empty() {
		selText := snap.Slice(prim.Start(), prim.End())
		if !strings.ContainsRune(selText, '\n') {
			st.Find.Opts.Query = selText
		} else if st.Find.Opts.InSelection {
			st.Find.scopeRange = prim.Range()
			st.Find.hasScope = true
		}
	}
	st.RefreshFind()
	st.bumpRev()
}

// SetFindOpts updates FindOpts and recomputes Matches immediately.
func (st *State) SetFindOpts(opts FindOpts) {
	if opts.InSelection && !st.Find.hasScope {
		prim := st.PrimarySelection()
		if !prim.Empty() {
			st.Find.scopeRange = prim.Range()
			st.Find.hasScope = true
		}
	}
	if !opts.InSelection {
		st.Find.hasScope = false
	}
	st.Find.Opts = opts
	st.RefreshFind()
	st.bumpRev()
}

// RefreshFind recomputes Find.Matches against the current Buffer snapshot.
func (st *State) RefreshFind() {
	snap := st.Snapshot()
	opts := st.Find.Opts
	st.Find.Matches = st.Find.Matches[:0]
	st.Find.Err = nil
	st.Find.Active = -1
	if opts.Query == "" {
		return
	}
	searchStart := 0
	searchEnd := snap.Len()
	if opts.InSelection && st.Find.hasScope {
		searchStart = max(0, min(st.Find.scopeRange.Start, snap.Len()))
		searchEnd = max(searchStart, min(st.Find.scopeRange.End, snap.Len()))
	}
	haystack := snap.Slice(searchStart, searchEnd)

	if opts.Regex {
		pat := opts.Query
		if !opts.CaseSensitive {
			pat = "(?i)" + pat
		}
		if opts.WholeWord {
			pat = `\b(?:` + pat + `)\b`
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			st.Find.Err = err
			return
		}
		locs := re.FindAllStringIndex(haystack, 100_000)
		for _, loc := range locs {
			st.Find.Matches = append(st.Find.Matches, buffer.Range{
				Start: searchStart + loc[0],
				End:   searchStart + loc[1],
			})
		}
	} else {
		needle := opts.Query
		text := haystack
		if !opts.CaseSensitive {
			needle = strings.ToLower(needle)
			text = strings.ToLower(text)
		}
		// Only safe byte-offset mapping when lowercase preserves byte lengths;
		// for general Unicode case folding, fall back to regex QuoteMeta.
		if !opts.CaseSensitive && len(text) != len(haystack) {
			re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(opts.Query))
			for _, loc := range re.FindAllStringIndex(haystack, 100_000) {
				s, e := searchStart+loc[0], searchStart+loc[1]
				if !opts.WholeWord || isWholeWordMatch(snap, s, e) {
					st.Find.Matches = append(st.Find.Matches, buffer.Range{Start: s, End: e})
				}
			}
		} else {
			pos := 0
			for pos <= len(text)-len(needle) {
				idx := strings.Index(text[pos:], needle)
				if idx < 0 {
					break
				}
				s := searchStart + pos + idx
				e := s + len(needle)
				if !opts.WholeWord || isWholeWordMatch(snap, s, e) {
					st.Find.Matches = append(st.Find.Matches, buffer.Range{Start: s, End: e})
				}
				pos += idx + max(1, len(needle))
			}
		}
	}

	if len(st.Find.Matches) > 0 {
		caret := st.sels[st.primary].Start()
		st.Find.Active = 0
		for i, m := range st.Find.Matches {
			if m.Start >= caret {
				st.Find.Active = i
				break
			}
		}
	}
}

func isWholeWordMatch(snap buffer.Snapshot, start, end int) bool {
	if start > 0 {
		prev := snap.Slice(max(0, start-4), start)
		r, _ := utf8.DecodeLastRuneInString(prev)
		if isWordRune(r) {
			return false
		}
	}
	if end < snap.Len() {
		next := snap.Slice(end, min(snap.Len(), end+4))
		r, _ := utf8.DecodeRuneInString(next)
		if isWordRune(r) {
			return false
		}
	}
	return true
}

// FindNext selects the next match after the primary caret (wrapping around).
func (st *State) FindNext() bool {
	st.RefreshFind()
	if len(st.Find.Matches) == 0 {
		return false
	}
	caret := st.sels[st.primary].End()
	idx := 0
	for i, m := range st.Find.Matches {
		if m.Start >= caret {
			idx = i
			break
		}
	}
	st.selectMatch(idx)
	return true
}

// FindPrev selects the previous match before the primary caret (wrapping around).
func (st *State) FindPrev() bool {
	st.RefreshFind()
	if len(st.Find.Matches) == 0 {
		return false
	}
	caret := st.sels[st.primary].Start()
	idx := len(st.Find.Matches) - 1
	for i := len(st.Find.Matches) - 1; i >= 0; i-- {
		if st.Find.Matches[i].End <= caret {
			idx = i
			break
		}
	}
	st.selectMatch(idx)
	return true
}

func (st *State) selectMatch(idx int) {
	m := st.Find.Matches[idx]
	st.Find.Active = idx
	snap := st.Buffer.Snapshot()
	st.sels = []Selection{{Anchor: m.Start, Head: m.End, GoalCol: -1}}
	st.primary = 0
	st.unfoldContainingCarets(snap)
	st.bumpRev()
	st.revealPrimary(snap)
}

// ReplaceCurrent replaces the currently selected match (if it matches) and
// advances to the next match.
func (st *State) ReplaceCurrent() bool {
	if st.Options.ReadOnly {
		return false
	}
	st.RefreshFind()
	if len(st.Find.Matches) == 0 {
		return false
	}
	prim := st.sels[st.primary]
	targetIdx := -1
	for i, m := range st.Find.Matches {
		if m.Start == prim.Start() && m.End == prim.End() {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return st.FindNext()
	}
	m := st.Find.Matches[targetIdx]
	repl := st.expandReplacement(st.Buffer.Snapshot().Slice(m.Start, m.End))
	before := st.selectionRanges()
	after := []buffer.Range{{Start: m.Start + len(repl), End: m.Start + len(repl)}}
	st.Buffer.Transact("Replace", func() {
		st.applyBufferEdit([]buffer.Edit{{Start: m.Start, End: m.End, Text: repl}}, before, after)
	})
	st.FindNext()
	return true
}

// ReplaceAll replaces all current matches in a single atomic Undo transaction
// and returns the count of replacements made.
func (st *State) ReplaceAll() int {
	if st.Options.ReadOnly {
		return 0
	}
	st.RefreshFind()
	if len(st.Find.Matches) == 0 {
		return 0
	}
	snap := st.Buffer.Snapshot()
	edits := make([]buffer.Edit, len(st.Find.Matches))
	for i, m := range st.Find.Matches {
		repl := st.expandReplacement(snap.Slice(m.Start, m.End))
		edits[i] = buffer.Edit{Start: m.Start, End: m.End, Text: repl}
	}
	before := st.selectionRanges()
	st.Buffer.Transact("Replace All", func() {
		st.applyBufferEdit(edits, before, nil)
	})
	st.RefreshFind()
	return len(edits)
}

func (st *State) expandReplacement(matched string) string {
	if !st.Find.Opts.Regex {
		return st.Find.Opts.Replacement
	}
	pat := st.Find.Opts.Query
	if !st.Find.Opts.CaseSensitive {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return st.Find.Opts.Replacement
	}
	return re.ReplaceAllString(matched, st.Find.Opts.Replacement)
}

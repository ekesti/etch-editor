package model

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"ekesti.dev/etch-editor/buffer"
)

// SnippetTabstop represents one ordered tabstop group (possibly mirrored across
// multiple byte ranges in the buffer).
type SnippetTabstop struct {
	Index  int // 1, 2, ... and 0 for final exit stop
	Ranges []buffer.Range
}

// SnippetSession tracks an active LSP/TextMate snippet expansion with mirrored
// tabstops navigated via Tab / Shift+Tab.
type SnippetSession struct {
	Stops  []SnippetTabstop
	Active int
}

// Translate shifts all snippet tabstop ranges across incremental buffer Changes.
func (s *SnippetSession) Translate(changes []buffer.Change) {
	if s == nil || len(changes) == 0 {
		return
	}
	for i := range s.Stops {
		for j := range s.Stops[i].Ranges {
			r := &s.Stops[i].Ranges[j]
			r.Start = buffer.TranslateOffset(r.Start, changes, false)
			r.End = buffer.TranslateOffset(r.End, changes, true)
			if r.End < r.Start {
				r.End = r.Start
			}
		}
	}
}

// InsertSnippet parses a TextMate/LSP snippet template (supporting $1,
// ${1:default}, ${2|a,b,c|}, $0, and escaped \$ / \}), inserts the expanded
// text at the primary selection, activates tabstop navigation, and selects
// the first tabstop (using multi-cursor for mirrored stops).
func (st *State) InsertSnippet(template string) bool {
	if st.Options.ReadOnly {
		return false
	}
	st.Sync()
	snap := st.Buffer.Snapshot()
	prim := st.sels[st.primary]
	pos := snap.ByteToPos(prim.Start())
	line := snap.Line(pos.Line)
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]

	expanded, relStops := parseSnippet(template, indent)
	base := prim.Start()
	before := st.selectionRanges()
	after := []buffer.Range{{Start: base + len(expanded), End: base + len(expanded)}}

	var stops []SnippetTabstop
	if len(relStops) > 0 {
		stops = make([]SnippetTabstop, len(relStops))
		for i, rs := range relStops {
			ranges := make([]buffer.Range, len(rs.Ranges))
			for j, r := range rs.Ranges {
				ranges[j] = buffer.Range{Start: base + r.Start, End: base + r.End}
			}
			stops[i] = SnippetTabstop{Index: rs.Index, Ranges: ranges}
		}
		after = slices.Clone(stops[0].Ranges)
	}

	st.Buffer.Transact("Insert Snippet", func() {
		st.applyBufferEdit([]buffer.Edit{{Start: prim.Start(), End: prim.End(), Text: expanded}}, before, after)
	})
	if len(stops) > 1 || (len(stops) == 1 && stops[0].Index != 0) {
		st.Snippet = &SnippetSession{Stops: stops, Active: 0}
	} else {
		st.Snippet = nil
	}
	st.bumpRev()
	return true
}

// NextSnippetTabstop advances to the next tabstop (ending the session at $0).
func (st *State) NextSnippetTabstop() bool {
	if st.Snippet == nil {
		return false
	}
	st.Sync()
	next := st.Snippet.Active + 1
	if next >= len(st.Snippet.Stops) {
		st.Snippet = nil
		st.bumpRev()
		return false
	}
	st.Snippet.Active = next
	stop := st.Snippet.Stops[next]
	st.selectSnippetStop(stop)
	if stop.Index == 0 || next == len(st.Snippet.Stops)-1 {
		st.Snippet = nil
	}
	st.bumpRev()
	return true
}

// PrevSnippetTabstop moves back to the previous tabstop.
func (st *State) PrevSnippetTabstop() bool {
	if st.Snippet == nil || st.Snippet.Active <= 0 {
		return false
	}
	st.Sync()
	st.Snippet.Active--
	st.selectSnippetStop(st.Snippet.Stops[st.Snippet.Active])
	st.bumpRev()
	return true
}

func (st *State) selectSnippetStop(stop SnippetTabstop) {
	if len(stop.Ranges) == 0 {
		return
	}
	sels := make([]Selection, len(stop.Ranges))
	for i, r := range stop.Ranges {
		sels[i] = Selection{Anchor: r.Start, Head: r.End, GoalCol: -1}
	}
	st.SetSelections(sels...)
}

func parseSnippet(tmpl, indent string) (string, []SnippetTabstop) {
	var out strings.Builder
	byIndex := map[int][]buffer.Range{}
	defaults := map[int]string{}

	writeIndented := func(s string) {
		for i := 0; i < len(s); i++ {
			out.WriteByte(s[i])
			if s[i] == '\n' && indent != "" {
				out.WriteString(indent)
			}
		}
	}

	i := 0
	for i < len(tmpl) {
		if tmpl[i] == '\\' && i+1 < len(tmpl) {
			next := tmpl[i+1]
			if next == '$' || next == '}' || next == '\\' {
				out.WriteByte(next)
				i += 2
				continue
			}
		}
		if tmpl[i] != '$' {
			if tmpl[i] == '\n' {
				out.WriteByte('\n')
				out.WriteString(indent)
			} else {
				out.WriteByte(tmpl[i])
			}
			i++
			continue
		}
		// $N
		if i+1 < len(tmpl) && tmpl[i+1] >= '0' && tmpl[i+1] <= '9' {
			j := i + 1
			for j < len(tmpl) && tmpl[j] >= '0' && tmpl[j] <= '9' {
				j++
			}
			idx, _ := strconv.Atoi(tmpl[i+1 : j])
			start := out.Len()
			if def, ok := defaults[idx]; ok {
				writeIndented(def)
			}
			byIndex[idx] = append(byIndex[idx], buffer.Range{Start: start, End: out.Len()})
			i = j
			continue
		}
		// ${N}, ${N:placeholder}, ${N|a,b,c|}
		if i+1 < len(tmpl) && tmpl[i+1] == '{' {
			endBrace := findMatchingSnippetBrace(tmpl, i+2)
			if endBrace > i+2 {
				body := tmpl[i+2 : endBrace]
				j := 0
				for j < len(body) && body[j] >= '0' && body[j] <= '9' {
					j++
				}
				if j > 0 {
					idx, _ := strconv.Atoi(body[:j])
					placeholder := ""
					if j < len(body) {
						switch body[j] {
						case ':':
							placeholder = body[j+1:]
						case '|':
							choices := strings.TrimSuffix(body[j+1:], "|")
							if comma := strings.IndexByte(choices, ','); comma >= 0 {
								placeholder = choices[:comma]
							} else {
								placeholder = choices
							}
						}
					}
					if placeholder != "" {
						defaults[idx] = placeholder
					} else if def, ok := defaults[idx]; ok {
						placeholder = def
					}
					start := out.Len()
					writeIndented(placeholder)
					byIndex[idx] = append(byIndex[idx], buffer.Range{Start: start, End: out.Len()})
					i = endBrace + 1
					continue
				}
			}
		}
		out.WriteByte('$')
		i++
	}

	if len(byIndex) == 0 {
		return out.String(), nil
	}
	stops := make([]SnippetTabstop, 0, len(byIndex))
	for idx, ranges := range byIndex {
		stops = append(stops, SnippetTabstop{Index: idx, Ranges: ranges})
	}
	// Order 1, 2, 3, ..., then 0 (exit stop) last.
	slices.SortFunc(stops, func(a, b SnippetTabstop) int {
		if a.Index == 0 && b.Index != 0 {
			return 1
		}
		if b.Index == 0 && a.Index != 0 {
			return -1
		}
		return cmp.Compare(a.Index, b.Index)
	})
	return out.String(), stops
}

func findMatchingSnippetBrace(s string, start int) int {
	depth := 1
	for i := start; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

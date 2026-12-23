package buffer

import "strings"

// LineEnding identifies a line terminator sequence.
type LineEnding uint8

const (
	LF   LineEnding = iota // "\n"
	CRLF                   // "\r\n"
	CR                     // "\r"
)

// String returns the literal line ending bytes.
func (e LineEnding) String() string {
	switch e {
	case CRLF:
		return "\r\n"
	case CR:
		return "\r"
	default:
		return "\n"
	}
}

// lineEnds records non-LF line endings compactly via sorted runs so pure-LF
// files allocate zero memory and mixed-ending files preserve every line's exact
// terminator on WriteTo.
//
// Each run stores [Start, End) of 0-based line indices (corresponding to the
// '\n' terminating that line) with Ending != LF.
type endingRun struct {
	start, end int
	ending     LineEnding
}

type lineEnds struct {
	defaultEnding LineEnding
	runs          []endingRun // non-overlapping, sorted by start, coalesced
}

// normalizeEndings converts any \r\n or standalone \r in s into \n, returning
// the normalized text and the per-line endings structure.
func normalizeEndings(s string) (string, lineEnds) {
	if !strings.ContainsRune(s, '\r') {
		return s, lineEnds{defaultEnding: LF}
	}
	var sb strings.Builder
	sb.Grow(len(s))
	var runs []endingRun
	var lfCount, crlfCount, crCount int
	line := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\r' {
			e := CR
			if i+1 < len(s) && s[i+1] == '\n' {
				e = CRLF
				crlfCount++
				i++
			} else {
				crCount++
			}
			sb.WriteByte('\n')
			runs = appendEndingRun(runs, line, e)
			line++
			continue
		}
		if c == '\n' {
			lfCount++
			line++
		}
		sb.WriteByte(c)
	}
	dom := LF
	if crlfCount > lfCount && crlfCount >= crCount {
		dom = CRLF
	} else if crCount > lfCount && crCount > crlfCount {
		dom = CR
	}
	return sb.String(), lineEnds{defaultEnding: dom, runs: runs}
}

func appendEndingRun(runs []endingRun, line int, e LineEnding) []endingRun {
	if e == LF {
		return runs
	}
	if n := len(runs); n > 0 && runs[n-1].ending == e && runs[n-1].end == line {
		runs[n-1].end = line + 1
		return runs
	}
	return append(runs, endingRun{start: line, end: line + 1, ending: e})
}

func (le lineEnds) clone() lineEnds {
	if len(le.runs) == 0 {
		return lineEnds{defaultEnding: le.defaultEnding}
	}
	cp := make([]endingRun, len(le.runs))
	copy(cp, le.runs)
	return lineEnds{defaultEnding: le.defaultEnding, runs: cp}
}

func (le lineEnds) equal(other lineEnds) bool {
	if le.defaultEnding != other.defaultEnding || len(le.runs) != len(other.runs) {
		return false
	}
	for i := range le.runs {
		if le.runs[i] != other.runs[i] {
			return false
		}
	}
	return true
}

// at returns the LineEnding for 0-based line index via binary search.
func (le lineEnds) at(line int) LineEnding {
	if len(le.runs) == 0 {
		return LF
	}
	lo, hi := 0, len(le.runs)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if le.runs[mid].end <= line {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo < len(le.runs) && line >= le.runs[lo].start && line < le.runs[lo].end {
		return le.runs[lo].ending
	}
	return LF
}

// uniform returns a lineEnds where every line [0, newlineCount) has ending e.
func uniformLineEnds(newlineCount int, e LineEnding) lineEnds {
	if e == LF || newlineCount <= 0 {
		return lineEnds{defaultEnding: e}
	}
	return lineEnds{
		defaultEnding: e,
		runs:          []endingRun{{start: 0, end: newlineCount, ending: e}},
	}
}

// splice updates line endings when oldNewlines starting at line are replaced by
// newEnds (which has newNewlines newlines).
func (le lineEnds) splice(line, oldNewlines, newNewlines int, inserted lineEnds, useDefaultForPlainLF bool) lineEnds {
	delta := newNewlines - oldNewlines
	endOld := line + oldNewlines

	var out []endingRun
	push := func(s, e int, end LineEnding) {
		if s >= e || end == LF {
			return
		}
		if n := len(out); n > 0 && out[n-1].ending == end && out[n-1].end == s {
			out[n-1].end = e
			return
		}
		out = append(out, endingRun{start: s, end: e, ending: end})
	}

	// 1. Preserve runs strictly before line.
	for _, r := range le.runs {
		if r.start >= line {
			break
		}
		push(r.start, min(r.end, line), r.ending)
	}

	// 2. Insert new runs for the replaced region.
	if newNewlines > 0 {
		if len(inserted.runs) == 0 && useDefaultForPlainLF && le.defaultEnding != LF {
			push(line, line+newNewlines, le.defaultEnding)
		} else {
			for _, r := range inserted.runs {
				push(line+r.start, line+r.end, r.ending)
			}
		}
	}

	// 3. Preserve and shift runs strictly at/after endOld.
	for _, r := range le.runs {
		if r.end <= endOld {
			continue
		}
		s := max(r.start, endOld)
		push(s+delta, r.end+delta, r.ending)
	}

	return lineEnds{defaultEnding: le.defaultEnding, runs: out}
}

package diff

import (
	"strconv"
	"strings"
)

// PatchLineKind classifies a line inside a unified diff hunk.
type PatchLineKind uint8

const (
	PatchContext PatchLineKind = iota
	PatchAdd
	PatchDelete
)

// PatchLine is a single line from a unified diff hunk.
type PatchLine struct {
	Kind    PatchLineKind
	Text    string
	OldLine int // 1-based line number in original file (0 if added)
	NewLine int // 1-based line number in modified file (0 if deleted)
}

// PatchHunk is a parsed @@ -a,b +c,d @@ hunk from a unified diff.
type PatchHunk struct {
	Header   string
	OldStart int // 1-based start line in old file
	OldCount int
	NewStart int // 1-based start line in new file
	NewCount int
	Lines    []PatchLine
}

// FilePatch is a parsed file-level patch from git diff / unified diff output.
type FilePatch struct {
	OldPath string
	NewPath string
	Hunks   []PatchHunk
}

// Stats returns the total added and deleted line counts in the patch.
func (fp FilePatch) Stats() (added, deleted int) {
	for _, h := range fp.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case PatchAdd:
				added++
			case PatchDelete:
				deleted++
			}
		}
	}
	return added, deleted
}

// ParseUnifiedDiff parses standard git/unified diff output into FilePatches.
func ParseUnifiedDiff(raw string) []FilePatch {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var files []FilePatch
	var cur *FilePatch
	var curHunk *PatchHunk
	oldLine, newLine := 0, 0

	ensureFile := func() *FilePatch {
		if cur == nil {
			files = append(files, FilePatch{})
			cur = &files[len(files)-1]
		}
		return cur
	}

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			files = append(files, FilePatch{})
			cur = &files[len(files)-1]
			curHunk = nil
			// Parse "diff --git a/foo b/foo"
			parts := strings.Fields(line)
			if len(parts) >= 4 {
				cur.OldPath = trimGitPrefix(parts[2])
				cur.NewPath = trimGitPrefix(parts[3])
			}
		case strings.HasPrefix(line, "--- "):
			f := ensureFile()
			if curHunk != nil && f.OldPath != "" && f.NewPath != "" {
				// New file without "diff --git" header.
				files = append(files, FilePatch{})
				cur = &files[len(files)-1]
				f = cur
				curHunk = nil
			}
			f.OldPath = trimGitPrefix(strings.TrimSpace(strings.TrimPrefix(line, "--- ")))
		case strings.HasPrefix(line, "+++ "):
			f := ensureFile()
			f.NewPath = trimGitPrefix(strings.TrimSpace(strings.TrimPrefix(line, "+++ ")))
		case strings.HasPrefix(line, "@@ "):
			f := ensureFile()
			h, ok := parseHunkHeader(line)
			if !ok {
				continue
			}
			f.Hunks = append(f.Hunks, h)
			curHunk = &f.Hunks[len(f.Hunks)-1]
			oldLine = curHunk.OldStart
			newLine = curHunk.NewStart
		case curHunk != nil:
			if strings.HasPrefix(line, `\ No newline at end of file`) {
				continue
			}
			if line == "" {
				// Trailing empty line after final newline or empty context line.
				if oldLine-curHunk.OldStart < curHunk.OldCount && newLine-curHunk.NewStart < curHunk.NewCount {
					curHunk.Lines = append(curHunk.Lines, PatchLine{
						Kind:    PatchContext,
						Text:    "",
						OldLine: oldLine,
						NewLine: newLine,
					})
					oldLine++
					newLine++
				}
				continue
			}
			switch line[0] {
			case '+':
				curHunk.Lines = append(curHunk.Lines, PatchLine{
					Kind:    PatchAdd,
					Text:    line[1:],
					NewLine: newLine,
				})
				newLine++
			case '-':
				curHunk.Lines = append(curHunk.Lines, PatchLine{
					Kind:    PatchDelete,
					Text:    line[1:],
					OldLine: oldLine,
				})
				oldLine++
			case ' ':
				curHunk.Lines = append(curHunk.Lines, PatchLine{
					Kind:    PatchContext,
					Text:    line[1:],
					OldLine: oldLine,
					NewLine: newLine,
				})
				oldLine++
				newLine++
			}
		}
	}
	return files
}

func trimGitPrefix(p string) string {
	// Strip optional tab timestamp in unified diffs ("a/foo\t2026-...")
	if idx := strings.IndexByte(p, '\t'); idx >= 0 {
		p = p[:idx]
	}
	if p == "/dev/null" {
		return ""
	}
	p = strings.TrimPrefix(p, "a/")
	p = strings.TrimPrefix(p, "b/")
	return p
}

func parseHunkHeader(line string) (PatchHunk, bool) {
	// Format: "@@ -oldStart[,oldCount] +newStart[,newCount] @@[ optional context]"
	end := strings.Index(line[3:], " @@")
	if end < 0 {
		return PatchHunk{}, false
	}
	spec := strings.TrimSpace(line[3 : 3+end])
	parts := strings.Fields(spec)
	if len(parts) < 2 {
		return PatchHunk{}, false
	}
	oldStart, oldCount, ok1 := parseRangeSpec(parts[0], '-')
	newStart, newCount, ok2 := parseRangeSpec(parts[1], '+')
	if !ok1 || !ok2 {
		return PatchHunk{}, false
	}
	return PatchHunk{
		Header:   line,
		OldStart: oldStart,
		OldCount: oldCount,
		NewStart: newStart,
		NewCount: newCount,
	}, true
}

func parseRangeSpec(s string, prefix byte) (start, count int, ok bool) {
	if len(s) < 2 || s[0] != prefix {
		return 0, 0, false
	}
	body := s[1:]
	if comma := strings.IndexByte(body, ','); comma >= 0 {
		a, err1 := strconv.Atoi(body[:comma])
		b, err2 := strconv.Atoi(body[comma+1:])
		if err1 != nil || err2 != nil {
			return 0, 0, false
		}
		return a, b, true
	}
	a, err := strconv.Atoi(body)
	if err != nil {
		return 0, 0, false
	}
	return a, 1, true
}

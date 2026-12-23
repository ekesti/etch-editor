package view

import (
	"hash/fnv"
	"math"
	"unicode/utf8"

	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/ui"
)

const defaultShapeCacheCap = 512

type shapeCacheKey struct {
	hash     uint64
	length   int
	fontSize uint32
	weight   int
	italic   bool
	tabSize  uint32
	family   string
}

type shapeEntry struct {
	key    shapeCacheKey
	text   string
	layout *text.Layout
	tick   uint64
}

// lineShapeCache is a bounded O(visible lines) cache of per-line shaped
// gfx/text.Layouts. Because only visible rows are queried on each paint, a
// 1,000,000-line document uses O(visible viewport) shaping work and memory.
type lineShapeCache struct {
	cap     int
	tick    uint64
	entries map[shapeCacheKey]*shapeEntry
	charW   float32
	lineH   float32
	style   text.Style
	lastGen uint64
}

func newLineShapeCache(capacity int) *lineShapeCache {
	if capacity <= 0 {
		capacity = defaultShapeCacheCap
	}
	return &lineShapeCache{
		cap:     capacity,
		entries: make(map[shapeCacheKey]*shapeEntry, capacity),
		charW:   8,
		lineH:   20,
	}
}

// syncMetrics refreshes cached cell width and line height for style.
func (c *lineShapeCache) syncMetrics(ts *text.System, style text.Style) (charW, lineH float32) {
	if ts != nil {
		gen := ts.Generation()
		if gen != c.lastGen {
			clear(c.entries)
			c.lastGen = gen
			c.style = text.Style{}
		}
	}
	if style == c.style && c.charW > 0 && c.lineH > 0 {
		return c.charW, c.lineH
	}
	c.style = style
	size := style.FontSize()
	lh := size * 1.5
	if style.LineHeight > 0 {
		lh = size * style.LineHeight
	}
	cw := size * 0.6
	if ts != nil {
		w, h, _, _ := ts.Measure(text.Params{
			Text:   "MMMMMMMM",
			Style:  style,
			NoWrap: true,
		})
		if w > 0 {
			cw = w / 8
		}
		if h > 0 {
			lh = max(lh, h)
		}
	}
	c.charW = max(cw, 4)
	c.lineH = max(float32(math.Ceil(float64(lh))), 12)
	return c.charW, c.lineH
}

func (c *lineShapeCache) get(ts *text.System, s string, style text.Style) *text.Layout {
	if ts == nil || s == "" {
		return nil
	}
	if gen := ts.Generation(); gen != c.lastGen {
		clear(c.entries)
		c.lastGen = gen
	}
	k := makeShapeKey(s, style)
	if e, ok := c.entries[k]; ok && e.text == s {
		c.tick++
		e.tick = c.tick
		return e.layout
	}
	lay := ts.Layout(text.Params{
		Text:       s,
		Style:      style,
		NoWrap:     true,
		KeepSpaces: true,
	})
	if len(c.entries) >= c.cap {
		c.evictOldest()
	}
	c.tick++
	c.entries[k] = &shapeEntry{
		key:    k,
		text:   s,
		layout: lay,
		tick:   c.tick,
	}
	return lay
}

func (c *lineShapeCache) evictOldest() {
	var oldestKey shapeCacheKey
	oldestTick := ^uint64(0)
	for k, e := range c.entries {
		if e.tick < oldestTick {
			oldestTick = e.tick
			oldestKey = k
		}
	}
	delete(c.entries, oldestKey)
}

func makeShapeKey(s string, style text.Style) shapeCacheKey {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return shapeCacheKey{
		hash:     h.Sum64(),
		length:   len(s),
		fontSize: math.Float32bits(style.FontSize()),
		weight:   style.Weight,
		italic:   style.Italic,
		tabSize:  math.Float32bits(style.TabSize),
		family:   style.Family,
	}
}

// xForByteCol returns the visual X offset in DIPs for byte column col within line.
// Uses shaped glyph layout when available, falling back to monospace cell math.
func (c *lineShapeCache) xForByteCol(ts *text.System, line string, col int, style text.Style) float32 {
	if col <= 0 || line == "" {
		return 0
	}
	if col > len(line) {
		col = len(line)
	}
	if lay := c.get(ts, line, style); lay != nil {
		runeIdx := utf8.RuneCountInString(line[:col])
		x, _, _ := lay.CaretAt(text.CaretPosition{Index: runeIdx})
		return x
	}
	return fallbackXForByteCol(line, col, c.charW, int(max(style.TabSize, 4)))
}

// byteColForX returns the UTF-8 byte column within line closest to visual X.
func (c *lineShapeCache) byteColForX(ts *text.System, line string, x float32, style text.Style) int {
	if x <= 0 || line == "" {
		return 0
	}
	if lay := c.get(ts, line, style); lay != nil {
		pos := lay.PositionAt(x, c.lineH*0.5)
		return runeIndexToByteOffset(line, pos.Index)
	}
	return fallbackByteColForX(line, x, c.charW, int(max(style.TabSize, 4)))
}

func fallbackXForByteCol(line string, col int, charW float32, tabSize int) float32 {
	if tabSize <= 0 {
		tabSize = 4
	}
	vcol := 0
	for i, r := range line {
		if i >= col {
			break
		}
		if r == '\t' {
			vcol += tabSize - (vcol % tabSize)
		} else {
			vcol++
		}
	}
	return float32(vcol) * charW
}

func fallbackByteColForX(line string, x float32, charW float32, tabSize int) int {
	if charW <= 0 {
		charW = 8
	}
	if tabSize <= 0 {
		tabSize = 4
	}
	vcol := 0
	for i, r := range line {
		w := 1
		if r == '\t' {
			w = tabSize - (vcol % tabSize)
		}
		mid := (float32(vcol) + float32(w)*0.5) * charW
		if x < mid {
			return i
		}
		vcol += w
	}
	return len(line)
}

func runeIndexToByteOffset(s string, runeIdx int) int {
	if runeIdx <= 0 {
		return 0
	}
	n := 0
	for i := range s {
		if n == runeIdx {
			return i
		}
		n++
	}
	return len(s)
}

// tokensToColorSpans converts contiguous end-offset syntax.Tokens on line into
// sorted rune-offset ui.TextColorSpans suitable for Canvas.DrawTextColored.
func tokensToColorSpans(line string, toks []syntax.Token, theme *Theme, dst []ui.TextColorSpan) []ui.TextColorSpan {
	dst = dst[:0]
	if len(toks) == 0 || line == "" {
		return dst
	}
	bytePos := 0
	runePos := 0
	advanceTo := func(targetByte int) int {
		if targetByte > len(line) {
			targetByte = len(line)
		}
		for bytePos < targetByte {
			_, sz := utf8.DecodeRuneInString(line[bytePos:])
			if sz <= 0 {
				break
			}
			bytePos += sz
			runePos++
		}
		return runePos
	}

	prevEnd := 0
	for _, tok := range toks {
		start := prevEnd
		end := min(tok.End, len(line))
		prevEnd = end
		if end <= start {
			continue
		}
		if tok.Kind == syntax.TokenText {
			continue
		}
		rs := advanceTo(start)
		re := advanceTo(end)
		if re > rs {
			dst = append(dst, ui.TextColorSpan{
				Start: rs,
				End:   re,
				Color: theme.TokenColor(tok.Kind),
			})
		}
	}
	return dst
}

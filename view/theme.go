// Package view provides headless-first, GPU-accelerated Etch UI components for
// ekesti.dev/etch-editor: Editor (single-canvas viewport painting, L1 scrolling,
// L1 caret blink/glide, IME, accessibility, mounted blocks/replacements,
// minimap, sticky headers) and DiffView (split & unified modes).
package view

import (
	"strconv"
	"strings"

	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/ui"
	"ekesti.dev/limn"
	limntheme "ekesti.dev/limn/theme"
)

// Theme defines visual colors and typography for Editor and DiffView.
// Any zero ui.Color field falls back to adaptive defaults derived from the
// active Etch environment (dark/light mode), or callers can load any of Limn's
// 25 built-in themes directly via ThemeFromLimn.
type Theme struct {
	Font text.Style

	Background       ui.Color
	Foreground       ui.Color
	GutterBg         ui.Color
	GutterFg         ui.Color
	GutterActiveFg   ui.Color
	GutterBorder     ui.Color
	ActiveLineBg     ui.Color
	SelectionBg      ui.Color
	Caret            ui.Color
	IndentGuide      ui.Color
	Whitespace       ui.Color
	BracketMatchBg   ui.Color
	BracketMatchEdge ui.Color
	FindMatchBg      ui.Color
	FindActiveBg     ui.Color
	InlayBg          ui.Color
	InlayFg          ui.Color
	FoldBadgeBg      ui.Color
	FoldBadgeFg      ui.Color
	StickyBg         ui.Color
	StickyBorder     ui.Color
	MinimapBg        ui.Color
	MinimapViewport  ui.Color
	Link             ui.Color
	MarkedUnderline  ui.Color

	// Semantic roles & diagnostics.
	Accent   ui.Color
	Error    ui.Color
	Warning  ui.Color
	Info     ui.Color
	Hint     ui.Color
	Bookmark ui.Color
	Muted    ui.Color

	// Diff highlights.
	DiffAddedBg        ui.Color
	DiffAddedWordBg    ui.Color
	DiffAddedGutter    ui.Color
	DiffDeletedBg      ui.Color
	DiffDeletedWordBg  ui.Color
	DiffDeletedGutter  ui.Color
	DiffModifiedBg     ui.Color
	DiffModifiedGutter ui.Color
	DiffSpacerBg       ui.Color
	DiffSeparatorBg    ui.Color
	DiffSeparatorFg    ui.Color

	// Syntax token palette indexed directly by limn.TokenKind (zero map lookups).
	Tokens [limn.KindCount]ui.Color
}

// ThemeFromLimn converts any ekesti.dev/limn/theme.Theme (e.g. TokyoNight,
// CatppuccinMocha, GithubDark, GithubLight, Dracula, OneDark, Vesper) into a
// complete Editor/DiffView Theme, inheriting adaptive chrome defaults for dark
// or light schemes.
func ThemeFromLimn(lt limntheme.Theme) Theme {
	base := DefaultDarkTheme()
	if lt.Scheme == limntheme.SchemeLight {
		base = DefaultLightTheme()
	}
	if c, ok := parseHexColor(lt.Bg); ok {
		base.Background = c
		base.GutterBg = c
		base.StickyBg = c
		base.MinimapBg = c
	}
	if c, ok := parseHexColor(lt.Fg); ok {
		base.Foreground = c
		base.GutterActiveFg = c
	}
	if c, ok := parseHexColor(lt.Numbers); ok {
		base.GutterFg = c
	}
	for k := limn.TokenKind(0); k < limn.TokenKind(limn.KindCount); k++ {
		if c, ok := parseHexColor(lt.Tokens[k]); ok {
			base.Tokens[k] = c
		}
	}
	if !base.Tokens[limn.Func].IsZero() {
		base.Accent = base.Tokens[limn.Func]
		base.Caret = base.Tokens[limn.Func]
		base.Link = base.Tokens[limn.Func]
	}
	if !base.Tokens[limn.Error].IsZero() {
		base.Error = base.Tokens[limn.Error]
	}
	return base
}

func parseHexColor(s string) (ui.Color, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	switch len(s) {
	case 6:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		return ui.Hex(uint32(v)), true
	case 8:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		return colorFromRGBA32(uint32(v)), true
	default:
		return ui.Color{}, false
	}
}

// DefaultDarkTheme returns a balanced dark editor palette aligned with Limn's token kinds.
func DefaultDarkTheme() Theme {
	var toks [limn.KindCount]ui.Color
	toks[limn.Plain] = ui.Hex(0xE2E6EF)
	toks[limn.Keyword] = ui.Hex(0xC678DD)
	toks[limn.Type] = ui.Hex(0xE5C07B)
	toks[limn.Constant] = ui.Hex(0xD19A66)
	toks[limn.Number] = ui.Hex(0xD19A66)
	toks[limn.String] = ui.Hex(0x98C379)
	toks[limn.Escape] = ui.Hex(0x56B6C2)
	toks[limn.Comment] = ui.Hex(0x6B7486)
	toks[limn.Func] = ui.Hex(0x61AFEF)
	toks[limn.Variable] = ui.Hex(0xE2E6EF)
	toks[limn.Property] = ui.Hex(0xE06C75)
	toks[limn.Operator] = ui.Hex(0x56B6C2)
	toks[limn.Punctuation] = ui.Hex(0xABB2BF)
	toks[limn.Section] = ui.Hex(0x61AFEF)
	toks[limn.Inserted] = ui.Hex(0x98C379)
	toks[limn.Deleted] = ui.Hex(0xF07178)
	toks[limn.Error] = ui.Hex(0xF07178)

	return Theme{
		Font: text.Style{
			Family:     "monospace",
			Size:       13,
			LineHeight: 1.5,
			TabSize:    4,
		},
		Background:         ui.Hex(0x16181D),
		Foreground:         ui.Hex(0xE2E6EF),
		GutterBg:           ui.Hex(0x16181D),
		GutterFg:           ui.Hex(0x636B7A),
		GutterActiveFg:     ui.Hex(0xC8D0DF),
		GutterBorder:       ui.RGBA(1, 1, 1, 0.08),
		ActiveLineBg:       ui.RGBA(1, 1, 1, 0.04),
		SelectionBg:        ui.RGBA(0.32, 0.56, 0.96, 0.32),
		Caret:              ui.Hex(0x61AFEF),
		IndentGuide:        ui.RGBA(1, 1, 1, 0.08),
		Whitespace:         ui.RGBA(1, 1, 1, 0.22),
		BracketMatchBg:     ui.RGBA(0.38, 0.69, 0.94, 0.18),
		BracketMatchEdge:   ui.RGBA(0.38, 0.69, 0.94, 0.55),
		FindMatchBg:        ui.RGBA(0.95, 0.75, 0.25, 0.26),
		FindActiveBg:       ui.RGBA(0.98, 0.60, 0.18, 0.50),
		InlayBg:            ui.RGBA(1, 1, 1, 0.07),
		InlayFg:            ui.Hex(0x8B95A7),
		FoldBadgeBg:        ui.RGBA(1, 1, 1, 0.10),
		FoldBadgeFg:        ui.Hex(0xA6B0C2),
		StickyBg:           ui.Hex(0x1B1E25),
		StickyBorder:       ui.RGBA(1, 1, 1, 0.10),
		MinimapBg:          ui.Hex(0x14161B),
		MinimapViewport:    ui.RGBA(1, 1, 1, 0.09),
		Link:               ui.Hex(0x61AFEF),
		MarkedUnderline:    ui.Hex(0xE5C07B),
		Accent:             ui.Hex(0x61AFEF),
		Error:              ui.Hex(0xF07178),
		Warning:            ui.Hex(0xE5C07B),
		Info:               ui.Hex(0x61AFEF),
		Hint:               ui.Hex(0x89DDFF),
		Bookmark:           ui.Hex(0xC678DD),
		Muted:              ui.Hex(0x7A8396),
		DiffAddedBg:        ui.RGBA(0.18, 0.63, 0.36, 0.16),
		DiffAddedWordBg:    ui.RGBA(0.18, 0.63, 0.36, 0.36),
		DiffAddedGutter:    ui.Hex(0x3FB950),
		DiffDeletedBg:      ui.RGBA(0.93, 0.33, 0.38, 0.16),
		DiffDeletedWordBg:  ui.RGBA(0.93, 0.33, 0.38, 0.38),
		DiffDeletedGutter:  ui.Hex(0xF85149),
		DiffModifiedBg:     ui.RGBA(0.32, 0.56, 0.96, 0.14),
		DiffModifiedGutter: ui.Hex(0x58A6FF),
		DiffSpacerBg:       ui.RGBA(1, 1, 1, 0.025),
		DiffSeparatorBg:    ui.Hex(0x1F232B),
		DiffSeparatorFg:    ui.Hex(0x8B95A7),
		Tokens:             toks,
	}
}

// DefaultLightTheme returns a clean light editor palette aligned with Limn's token kinds.
func DefaultLightTheme() Theme {
	var toks [limn.KindCount]ui.Color
	toks[limn.Plain] = ui.Hex(0x1F2328)
	toks[limn.Keyword] = ui.Hex(0xCF222E)
	toks[limn.Type] = ui.Hex(0x953800)
	toks[limn.Constant] = ui.Hex(0x0550AE)
	toks[limn.Number] = ui.Hex(0x0550AE)
	toks[limn.String] = ui.Hex(0x0A3069)
	toks[limn.Escape] = ui.Hex(0x0550AE)
	toks[limn.Comment] = ui.Hex(0x6E7781)
	toks[limn.Func] = ui.Hex(0x8250DF)
	toks[limn.Variable] = ui.Hex(0x1F2328)
	toks[limn.Property] = ui.Hex(0x953800)
	toks[limn.Operator] = ui.Hex(0x0550AE)
	toks[limn.Punctuation] = ui.Hex(0x24292F)
	toks[limn.Section] = ui.Hex(0x0550AE)
	toks[limn.Inserted] = ui.Hex(0x116329)
	toks[limn.Deleted] = ui.Hex(0xCF222E)
	toks[limn.Error] = ui.Hex(0xCF222E)

	return Theme{
		Font: text.Style{
			Family:     "monospace",
			Size:       13,
			LineHeight: 1.5,
			TabSize:    4,
		},
		Background:         ui.Hex(0xFFFFFF),
		Foreground:         ui.Hex(0x1F2328),
		GutterBg:           ui.Hex(0xF8F9FA),
		GutterFg:           ui.Hex(0x8C959F),
		GutterActiveFg:     ui.Hex(0x1F2328),
		GutterBorder:       ui.RGBA(0, 0, 0, 0.08),
		ActiveLineBg:       ui.RGBA(0, 0, 0, 0.035),
		SelectionBg:        ui.RGBA(0.09, 0.45, 0.90, 0.22),
		Caret:              ui.Hex(0x0969DA),
		IndentGuide:        ui.RGBA(0, 0, 0, 0.08),
		Whitespace:         ui.RGBA(0, 0, 0, 0.22),
		BracketMatchBg:     ui.RGBA(0.09, 0.45, 0.90, 0.14),
		BracketMatchEdge:   ui.RGBA(0.09, 0.45, 0.90, 0.45),
		FindMatchBg:        ui.RGBA(0.95, 0.72, 0.10, 0.30),
		FindActiveBg:       ui.RGBA(0.95, 0.50, 0.10, 0.45),
		InlayBg:            ui.RGBA(0, 0, 0, 0.06),
		InlayFg:            ui.Hex(0x57606A),
		FoldBadgeBg:        ui.RGBA(0, 0, 0, 0.08),
		FoldBadgeFg:        ui.Hex(0x57606A),
		StickyBg:           ui.Hex(0xF6F8FA),
		StickyBorder:       ui.RGBA(0, 0, 0, 0.10),
		MinimapBg:          ui.Hex(0xF6F8FA),
		MinimapViewport:    ui.RGBA(0, 0, 0, 0.08),
		Link:               ui.Hex(0x0969DA),
		MarkedUnderline:    ui.Hex(0x9A6700),
		Accent:             ui.Hex(0x0969DA),
		Error:              ui.Hex(0xCF222E),
		Warning:            ui.Hex(0x9A6700),
		Info:               ui.Hex(0x0969DA),
		Hint:               ui.Hex(0x1B7C83),
		Bookmark:           ui.Hex(0x8250DF),
		Muted:              ui.Hex(0x6E7781),
		DiffAddedBg:        ui.RGBA(0.10, 0.65, 0.28, 0.14),
		DiffAddedWordBg:    ui.RGBA(0.10, 0.65, 0.28, 0.30),
		DiffAddedGutter:    ui.Hex(0x1A7F37),
		DiffDeletedBg:      ui.RGBA(0.85, 0.16, 0.22, 0.14),
		DiffDeletedWordBg:  ui.RGBA(0.85, 0.16, 0.22, 0.30),
		DiffDeletedGutter:  ui.Hex(0xCF222E),
		DiffModifiedBg:     ui.RGBA(0.09, 0.45, 0.90, 0.11),
		DiffModifiedGutter: ui.Hex(0x0969DA),
		DiffSpacerBg:       ui.RGBA(0, 0, 0, 0.03),
		DiffSeparatorBg:    ui.Hex(0xF0F3F6),
		DiffSeparatorFg:    ui.Hex(0x57606A),
		Tokens:             toks,
	}
}

// resolveTheme merges caller overrides onto DefaultDarkTheme or DefaultLightTheme.
func resolveTheme(override Theme, dark bool) Theme {
	base := DefaultLightTheme()
	if dark {
		base = DefaultDarkTheme()
	}
	if override.Font.Family != "" {
		base.Font.Family = override.Font.Family
	}
	if override.Font.Size > 0 {
		base.Font.Size = override.Font.Size
	}
	if override.Font.Weight > 0 {
		base.Font.Weight = override.Font.Weight
	}
	if override.Font.Italic {
		base.Font.Italic = true
	}
	if override.Font.LineHeight > 0 {
		base.Font.LineHeight = override.Font.LineHeight
	}
	if override.Font.LetterSpacing != 0 {
		base.Font.LetterSpacing = override.Font.LetterSpacing
	}
	if override.Font.Features != "" {
		base.Font.Features = override.Font.Features
	}
	if override.Font.TabSize > 0 {
		base.Font.TabSize = override.Font.TabSize
	}

	pick := func(dst *ui.Color, src ui.Color) {
		if !src.IsZero() {
			*dst = src
		}
	}
	pick(&base.Background, override.Background)
	pick(&base.Foreground, override.Foreground)
	pick(&base.GutterBg, override.GutterBg)
	pick(&base.GutterFg, override.GutterFg)
	pick(&base.GutterActiveFg, override.GutterActiveFg)
	pick(&base.GutterBorder, override.GutterBorder)
	pick(&base.ActiveLineBg, override.ActiveLineBg)
	pick(&base.SelectionBg, override.SelectionBg)
	pick(&base.Caret, override.Caret)
	pick(&base.IndentGuide, override.IndentGuide)
	pick(&base.Whitespace, override.Whitespace)
	pick(&base.BracketMatchBg, override.BracketMatchBg)
	pick(&base.BracketMatchEdge, override.BracketMatchEdge)
	pick(&base.FindMatchBg, override.FindMatchBg)
	pick(&base.FindActiveBg, override.FindActiveBg)
	pick(&base.InlayBg, override.InlayBg)
	pick(&base.InlayFg, override.InlayFg)
	pick(&base.FoldBadgeBg, override.FoldBadgeBg)
	pick(&base.FoldBadgeFg, override.FoldBadgeFg)
	pick(&base.StickyBg, override.StickyBg)
	pick(&base.StickyBorder, override.StickyBorder)
	pick(&base.MinimapBg, override.MinimapBg)
	pick(&base.MinimapViewport, override.MinimapViewport)
	pick(&base.Link, override.Link)
	pick(&base.MarkedUnderline, override.MarkedUnderline)
	pick(&base.Accent, override.Accent)
	pick(&base.Error, override.Error)
	pick(&base.Warning, override.Warning)
	pick(&base.Info, override.Info)
	pick(&base.Hint, override.Hint)
	pick(&base.Bookmark, override.Bookmark)
	pick(&base.Muted, override.Muted)
	pick(&base.DiffAddedBg, override.DiffAddedBg)
	pick(&base.DiffAddedWordBg, override.DiffAddedWordBg)
	pick(&base.DiffAddedGutter, override.DiffAddedGutter)
	pick(&base.DiffDeletedBg, override.DiffDeletedBg)
	pick(&base.DiffDeletedWordBg, override.DiffDeletedWordBg)
	pick(&base.DiffDeletedGutter, override.DiffDeletedGutter)
	pick(&base.DiffModifiedBg, override.DiffModifiedBg)
	pick(&base.DiffModifiedGutter, override.DiffModifiedGutter)
	pick(&base.DiffSpacerBg, override.DiffSpacerBg)
	pick(&base.DiffSeparatorBg, override.DiffSeparatorBg)
	pick(&base.DiffSeparatorFg, override.DiffSeparatorFg)

	for i := range base.Tokens {
		if !override.Tokens[i].IsZero() {
			base.Tokens[i] = override.Tokens[i]
		}
	}
	return base
}

// TokenColor returns the resolved color for a Limn TokenKind in O(1) with zero map lookups.
func (t *Theme) TokenColor(kind limn.TokenKind) ui.Color {
	if int(kind) < len(t.Tokens) && !t.Tokens[kind].IsZero() {
		return t.Tokens[kind]
	}
	return t.Foreground
}

// RoleColor resolves a semantic model.StyleRole (or explicit 0xRRGGBBAA override).
func (t *Theme) RoleColor(role model.StyleRole, rgba uint32) ui.Color {
	if rgba != 0 {
		return colorFromRGBA32(rgba)
	}
	switch role {
	case model.RoleAccent:
		return t.Accent
	case model.RoleError:
		return t.Error
	case model.RoleWarning:
		return t.Warning
	case model.RoleInfo:
		return t.Info
	case model.RoleHint:
		return t.Hint
	case model.RoleAdded:
		return t.DiffAddedGutter
	case model.RoleModified:
		return t.DiffModifiedGutter
	case model.RoleDeleted:
		return t.DiffDeletedGutter
	case model.RoleMatch:
		return t.FindMatchBg
	case model.RoleActiveMatch:
		return t.FindActiveBg
	case model.RoleBookmark:
		return t.Bookmark
	case model.RoleMuted:
		return t.Muted
	default:
		return t.Foreground
	}
}

// SeverityColor resolves a diagnostic severity color.
func (t *Theme) SeverityColor(sev model.Severity) ui.Color {
	switch sev {
	case model.SeverityError:
		return t.Error
	case model.SeverityWarning:
		return t.Warning
	case model.SeverityInfo:
		return t.Info
	case model.SeverityHint:
		return t.Hint
	default:
		return t.Error
	}
}

func colorFromRGBA32(v uint32) ui.Color {
	r := float32((v>>24)&0xFF) / 255.0
	g := float32((v>>16)&0xFF) / 255.0
	b := float32((v>>8)&0xFF) / 255.0
	a := float32(v&0xFF) / 255.0
	return ui.RGBA(r, g, b, a)
}

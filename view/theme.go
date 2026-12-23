// Package view provides headless-first, GPU-accelerated Etch UI components for
// ekesti.dev/etch-editor: Editor (single-canvas viewport painting, L1 scrolling,
// L1 caret blink/glide, IME, accessibility, mounted blocks/replacements,
// minimap, sticky headers) and DiffView (split & unified modes).
package view

import (
	"ekesti.dev/etch-editor/model"
	"ekesti.dev/etch-editor/syntax"
	"ekesti.dev/etch/gfx/text"
	"ekesti.dev/etch/ui"
)

// Theme defines visual colors and typography for Editor and DiffView.
// Any zero ui.Color field falls back to adaptive defaults derived from the
// active Etch environment (dark/light mode), so callers can override only the
// tokens or chrome surfaces they care about, or supply a full custom palette.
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

	// Syntax token overrides. Missing or zero entries fall back to default palette.
	Tokens map[syntax.TokenKind]ui.Color
}

// DefaultDarkTheme returns a balanced dark editor palette.
func DefaultDarkTheme() Theme {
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
		Tokens: map[syntax.TokenKind]ui.Color{
			syntax.TokenKeyword:     ui.Hex(0xC678DD),
			syntax.TokenType:        ui.Hex(0xE5C07B),
			syntax.TokenFunction:    ui.Hex(0x61AFEF),
			syntax.TokenVariable:    ui.Hex(0xE2E6EF),
			syntax.TokenConstant:    ui.Hex(0xD19A66),
			syntax.TokenString:      ui.Hex(0x98C379),
			syntax.TokenNumber:      ui.Hex(0xD19A66),
			syntax.TokenComment:     ui.Hex(0x6B7486),
			syntax.TokenOperator:    ui.Hex(0x56B6C2),
			syntax.TokenPunctuation: ui.Hex(0xABB2BF),
			syntax.TokenProperty:    ui.Hex(0xE06C75),
			syntax.TokenAttribute:   ui.Hex(0xD19A66),
			syntax.TokenTag:         ui.Hex(0xE06C75),
			syntax.TokenEscape:      ui.Hex(0x56B6C2),
			syntax.TokenRegexp:      ui.Hex(0x98C379),
			syntax.TokenHeading:     ui.Hex(0x61AFEF),
			syntax.TokenLink:        ui.Hex(0x56B6C2),
			syntax.TokenDeleted:     ui.Hex(0xF07178),
			syntax.TokenInserted:    ui.Hex(0x98C379),
		},
	}
}

// DefaultLightTheme returns a clean light editor palette.
func DefaultLightTheme() Theme {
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
		Tokens: map[syntax.TokenKind]ui.Color{
			syntax.TokenKeyword:     ui.Hex(0xCF222E),
			syntax.TokenType:        ui.Hex(0x953800),
			syntax.TokenFunction:    ui.Hex(0x8250DF),
			syntax.TokenVariable:    ui.Hex(0x1F2328),
			syntax.TokenConstant:    ui.Hex(0x0550AE),
			syntax.TokenString:      ui.Hex(0x0A3069),
			syntax.TokenNumber:      ui.Hex(0x0550AE),
			syntax.TokenComment:     ui.Hex(0x6E7781),
			syntax.TokenOperator:    ui.Hex(0x0550AE),
			syntax.TokenPunctuation: ui.Hex(0x24292F),
			syntax.TokenProperty:    ui.Hex(0x953800),
			syntax.TokenAttribute:   ui.Hex(0x0550AE),
			syntax.TokenTag:         ui.Hex(0x116329),
			syntax.TokenEscape:      ui.Hex(0x0550AE),
			syntax.TokenRegexp:      ui.Hex(0x0A3069),
			syntax.TokenHeading:     ui.Hex(0x0550AE),
			syntax.TokenLink:        ui.Hex(0x0969DA),
			syntax.TokenDeleted:     ui.Hex(0xCF222E),
			syntax.TokenInserted:    ui.Hex(0x116329),
		},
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

	if len(override.Tokens) > 0 {
		merged := make(map[syntax.TokenKind]ui.Color, len(base.Tokens)+len(override.Tokens))
		for k, v := range base.Tokens {
			merged[k] = v
		}
		for k, v := range override.Tokens {
			if !v.IsZero() {
				merged[k] = v
			}
		}
		base.Tokens = merged
	}
	return base
}

// TokenColor returns the resolved color for a syntax token kind.
func (t *Theme) TokenColor(kind syntax.TokenKind) ui.Color {
	if c, ok := t.Tokens[kind]; ok && !c.IsZero() {
		return c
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

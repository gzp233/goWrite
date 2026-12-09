package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WarmStone is the daylight paper-card palette (Scheme D).
var WarmStone = Palette{
	Name:          "Warm Stone",
	IsDark:        false,
	BgBase:        "#ECEAE4",
	BgCard:        "#FAF9F6",
	BgCardHover:   "#F2F0EA",
	BorderSubtle:  "#DEDBD2",
	TextPrimary:   "#242320",
	TextSecondary: "#6B6860",
	AccentPrimary: "#B85D3B",
	AccentSuccess: "#4A7C59",
	AccentWarning: "#C84B31",
	HighlightBg:   "#F3E8D8",
}

// DarkLayered is the night-time layered-card palette (Scheme F).
var DarkLayered = Palette{
	Name:          "Dark Layered",
	IsDark:        true,
	BgBase:        "#111317",
	BgCard:        "#1A1D24",
	BgCardHover:   "#222630",
	BorderSubtle:  "#2A2F3A",
	TextPrimary:   "#E5E7EB",
	TextSecondary: "#9CA3AF",
	AccentPrimary: "#10B981",
	AccentSuccess: "#14B8A6",
	AccentWarning: "#F59E0B",
	HighlightBg:   "#2B2418",
}

// Colors returns adaptive style.Color tokens that automatically track window appearance.
func Colors() ColorSet {
	return ColorSet{
		BgBase:        s.LightDark(s.Hex(WarmStone.BgBase), s.Hex(DarkLayered.BgBase)),
		BgCard:        s.LightDark(s.Hex(WarmStone.BgCard), s.Hex(DarkLayered.BgCard)),
		BgCardHover:   s.LightDark(s.Hex(WarmStone.BgCardHover), s.Hex(DarkLayered.BgCardHover)),
		BorderSubtle:  s.LightDark(s.Hex(WarmStone.BorderSubtle), s.Hex(DarkLayered.BorderSubtle)),
		TextPrimary:   s.LightDark(s.Hex(WarmStone.TextPrimary), s.Hex(DarkLayered.TextPrimary)),
		TextSecondary: s.LightDark(s.Hex(WarmStone.TextSecondary), s.Hex(DarkLayered.TextSecondary)),
		AccentPrimary: s.LightDark(s.Hex(WarmStone.AccentPrimary), s.Hex(DarkLayered.AccentPrimary)),
		AccentSuccess: s.LightDark(s.Hex(WarmStone.AccentSuccess), s.Hex(DarkLayered.AccentSuccess)),
		AccentWarning: s.LightDark(s.Hex(WarmStone.AccentWarning), s.Hex(DarkLayered.AccentWarning)),
		HighlightBg:   s.LightDark(s.Hex(WarmStone.HighlightBg), s.Hex(DarkLayered.HighlightBg)),
		DiffDeleteBg:  s.LightDark(s.RGBA(200, 75, 49, 0.14), s.RGBA(248, 113, 113, 0.16)),
		DiffDeleteFg:  s.LightDark(s.Hex("#A63720"), s.Hex("#FCA5A5")),
		DiffInsertBg:  s.LightDark(s.RGBA(74, 124, 89, 0.14), s.RGBA(16, 185, 129, 0.18)),
		DiffInsertFg:  s.LightDark(s.Hex("#2F5E3E"), s.Hex("#6EE7B7")),
		MentionFg:     s.LightDark(s.Hex("#1D4ED8"), s.Hex("#60A5FA")),
		MentionBg:     s.LightDark(s.RGBA(37, 99, 235, 0.12), s.RGBA(96, 165, 250, 0.18)),
	}
}

// ToUITheme builds a native mygo/ui Theme from a goWrite Palette.
func ToUITheme(p Palette) *ui.Theme {
	var t *ui.Theme
	if p.IsDark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Background = s.Hex(p.BgBase)
	t.Surface = s.Hex(p.BgCard)
	t.SurfaceHover = s.Hex(p.BgCardHover)
	t.SurfacePressed = s.Hex(p.BorderSubtle)
	t.Border = s.Hex(p.BorderSubtle)
	t.Text = s.Hex(p.TextPrimary)
	t.TextMuted = s.Hex(p.TextSecondary)
	t.Accent = s.Hex(p.AccentPrimary)
	t.AccentHover = s.Hex(p.AccentPrimary).Alpha(0.9)
	t.AccentPressed = s.Hex(p.AccentPrimary).Alpha(0.8)
	t.Success = s.Hex(p.AccentSuccess)
	t.Warning = s.Hex(p.AccentWarning)
	t.Danger = s.Hex(p.AccentWarning)
	t.Selection = s.Hex(p.HighlightBg)
	t.Focus = s.Hex(p.AccentPrimary)
	t.Radius = RadiusSmall
	return t
}

// ToUIThemeWithTypography builds a native mygo/ui Theme with custom UI font family and size.
func ToUIThemeWithTypography(p Palette, fontFamily string, fontSize float32) *ui.Theme {
	t := ToUITheme(p)
	if fontFamily != "" {
		t.Font = fontFamily
	}
	if fontSize > 0 {
		t.FontSize = fontSize
	}
	return t
}

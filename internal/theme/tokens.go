package theme

import s "github.com/egoist/mygo/style"

// Layout and typography tokens shared across Warm Stone and Dark Layered themes.
const (
	RadiusPaper float32 = 12
	RadiusCard  float32 = 10
	RadiusSmall float32 = 6

	CardGap        float32 = 12
	CardPadding    float32 = 18
	MaxProseWidth  float32 = 720
	DefaultFontPx  float32 = 17
	LineHeightEm   float32 = 1.75
	ParagraphGapEm float32 = 0.75
	FirstLineEm    float32 = 2.0
)

// Palette holds the exact hex color tokens for a theme variant.
type Palette struct {
	Name          string
	IsDark        bool
	BgBase        string
	BgCard        string
	BgCardHover   string
	BorderSubtle  string
	TextPrimary   string
	TextSecondary string
	AccentPrimary string
	AccentSuccess string
	AccentWarning string
	HighlightBg   string
}

// ColorSet provides adaptive mygo/style colors bound to LightDark tokens.
type ColorSet struct {
	BgBase        s.Color
	BgCard        s.Color
	BgCardHover   s.Color
	BorderSubtle  s.Color
	TextPrimary   s.Color
	TextSecondary s.Color
	AccentPrimary s.Color
	AccentSuccess s.Color
	AccentWarning s.Color
	HighlightBg   s.Color
	DiffDeleteBg  s.Color
	DiffDeleteFg  s.Color
	DiffInsertBg  s.Color
	DiffInsertFg  s.Color
	MentionFg     s.Color
	MentionBg     s.Color
}

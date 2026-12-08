package theme

import "testing"

func TestPalettesAndUIThemes(t *testing.T) {
	if WarmStone.BgBase != "#ECEAE4" || WarmStone.AccentPrimary != "#B85D3B" {
		t.Fatalf("unexpected WarmStone tokens: %+v", WarmStone)
	}
	if DarkLayered.BgBase != "#111317" || DarkLayered.AccentPrimary != "#10B981" {
		t.Fatalf("unexpected DarkLayered tokens: %+v", DarkLayered)
	}

	light := ToUITheme(WarmStone)
	dark := ToUITheme(DarkLayered)
	if light.Dark || !dark.Dark {
		t.Fatalf("theme Dark flags mismatch: light=%v dark=%v", light.Dark, dark.Dark)
	}
	if light.Radius != RadiusSmall || dark.Radius != RadiusSmall {
		t.Fatalf("unexpected radius")
	}

	cs := Colors()
	if !cs.BgBase.IsSet() || !cs.AccentPrimary.IsSet() || !cs.HighlightBg.IsSet() {
		t.Fatalf("adaptive colors must be set")
	}
}

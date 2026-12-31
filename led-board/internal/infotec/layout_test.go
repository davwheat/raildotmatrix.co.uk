package infotec

import (
	"fmt"
	"testing"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
)

func TestDetailRowPositions(t *testing.T) {
	type rows struct{ info, formation, sep, second, clock int }
	for _, tc := range []struct {
		name  string
		boxes []string
		cfg   Config
		want  rows
	}{
		{"clock below", []string{"", "2", "10A"}, Config{CompactLowerRow: &separateClock}, rows{13, 26, 38, 40, 52}},
		{"clock below, small font", []string{"", "2", "10A"}, Config{CompactLowerRow: &separateClock, SmallScrollingText: true}, rows{13, 24, 36, 38, 52}},
		{"clock beside", []string{"2", "10A"}, Config{}, rows{16, 32, 47, 52, 52}},
		{"clock beside, small font", []string{"2", "10A"}, Config{SmallScrollingText: true}, rows{14, 26, 47, 52, 52}},
		{"large clock beside", []string{"2"}, Config{ClockStyle: "normal"}, rows{16, 32, 47, 51, 50}},
		{"large clock beside, small font", []string{"2"}, Config{ClockStyle: "small-seconds", SmallScrollingText: true}, rows{14, 26, 47, 51, 50}},
	} {
		for _, box := range tc.boxes {
			cfg := tc.cfg
			cfg.Width, cfg.Height, cfg.PlatformBox = testW, testH, box
			g := New(cfg).geometry(true)
			if got := (rows{g.infoY, g.formationY, g.sepY, g.secondY, g.clockY}); got != tc.want {
				t.Errorf("%s, box %q: rows at %+v, want %+v", tc.name, box, got, tc.want)
			}
		}
	}
}

func TestRowsNeverTouch(t *testing.T) {
	for _, h := range []int{64, 70, 78, 96, 128} {
		for _, clock := range []string{"", "normal", "small-seconds", "small"} {
			for _, box := range []string{"", "2", "10A"} {
				for _, compact := range []bool{false, true} {
					for _, small := range []bool{false, true} {
						for _, details := range []bool{false, true} {
							b := New(Config{Width: testW, Height: h, ClockStyle: clock, PlatformBox: box, CompactLowerRow: &compact, SmallScrollingText: small})
							g := b.geometry(details)
							name := fmt.Sprintf("height %d, clock %q, box %q, compact %v, small %v, formation %v", h, clock, box, compact, small, details)
							if g.infoY < g.firstY+font.InfotecRegular.Height {
								t.Errorf("%s: information row overlaps the first row: %+v", name, g)
							}
							infoEnd := g.infoY + g.infoFace().Height
							if g.details && (infoEnd >= g.formationY || g.formationY+g.formationH >= g.sepY || g.formationH != 11) || infoEnd >= g.sepY {
								t.Errorf("%s: rows touch above the separator: %+v", name, g)
							}
							secondEnd, clockEnd := g.secondY+g.lowerFace().Height, g.clockY+g.clockFace(false).Height
							if g.secondY <= g.sepY || g.clockY <= g.sepY+1 || secondEnd > h || clockEnd > h || !g.compact && secondEnd > g.clockY {
								t.Errorf("%s: rows touch below the separator: %+v", name, g)
							}
						}
					}
				}
			}
		}
	}
}

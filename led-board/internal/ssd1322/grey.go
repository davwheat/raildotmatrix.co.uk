package ssd1322

import "math"

// fullValue is the brightest channel of the amber board colour, the dimmer of the two colours by that measure. Taking
// it as full scale lets both colours reach the top level.
const fullValue = 230

const topLevel = 15

// greys maps a pixel's brightest channel to its level. Rounding a lit pixel down to nothing would cut the end off a
// fade, so the lowest level covers those.
var greys = func() (levels [256]byte) {
	for v := 1; v < len(levels); v++ {
		levels[v] = byte(min(max((v*topLevel+fullValue/2)/fullValue, 1), topLevel))
	}
	return levels
}()

// grey uses the brightest channel rather than luminance, because luminance would show amber text at two thirds of the
// brightness that the same text has in white.
func grey(r, g, b byte) byte { return greys[max(r, g, b)] }

// longestPulse is the full-brightness pulse in the controller's default table. Keeping it keeps the panel's refresh
// rate at that of the default table too.
const longestPulse = 112

// pulseWidths is how long the controller lights a pixel for at levels 1 to 15. The lengths follow the CIE 1931
// lightness curve, which the LED matrix library also applies, so that equal steps in a frame's values look equal and
// dimmed parts match the LED panels. The controller's own linear table shows them too brightly.
var pulseWidths = func() (widths [topLevel]byte) {
	for i := range widths {
		lightness := float64(i+1) * 100 / topLevel
		luminance := lightness / 902.3
		if lightness > 8 {
			luminance = math.Pow((lightness+16)/116, 3)
		}
		widths[i] = byte(math.Round(luminance * longestPulse))
	}
	return widths
}()

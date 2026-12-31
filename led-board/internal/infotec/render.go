package infotec

import (
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

// rowScene is one train row as drawn this tick: dx shifts it right while it slides out, dy moves it vertically
// while the lower rows swap, and etdLevel is the ETD's brightness out of fadeLevels while it flashes.
type rowScene struct {
	on                     bool
	prefix, std, dest, etd string
	dx, dy                 int
	etdLevel               int
	length                 int
}

// scene is a complete description of one frame. Two ticks that compose equal scenes draw the same picture,
// which is how Tick avoids redrawing a still board; it must stay comparable and free of slices.
type scene struct {
	mode    mode
	warning [3]string
	// level is the brightness of everything but the clock, out of fadeLevels.
	level int

	platform       string
	steadyPlatform bool
	first          rowScene
	info           scrollScene
	// infoOut is the information page rolling out of the row while info rolls in.
	infoOut       scrollScene
	formation     int
	coachContents *[128]coachContent
	// lower holds services 2–6, which share one band and slide past each other when they swap.
	lower [5]rowScene

	clock [8]byte
}

func (b *Board) compose(now time.Time) scene {
	s := scene{platform: b.platformBox(), mode: b.mode, warning: b.content.warning, level: b.level(now), clock: clockDigits(now, b.cfg.Zone), coachContents: &emptyFormation}
	s.steadyPlatform = !b.cfg.ServicePlatformBox || b.outgoing.platform == s.platform
	if b.mode == modeTrains {
		b.composeTrains(now, &s)
	}
	return s
}

func (b *Board) level(now time.Time) int {
	// The slide-out itself is at full brightness; only what follows it fades in.
	if b.fadeInStart.IsZero() || b.mode == modeTrains && b.phase == phaseSlideOut {
		return fadeLevels
	}
	e := min(max(now.Sub(b.fadeInStart).Milliseconds(), 0), arriveFade)
	return int(e * fadeLevels / arriveFade)
}

func (b *Board) composeTrains(now time.Time, s *scene) {
	g := &b.geo
	if b.phase == phaseSlideOut {
		e := now.Sub(b.phaseStart).Milliseconds()
		s.first = b.rowScene(&b.outgoing, now, font.InfotecRegular, g.destW)
		if e > slideOutDelay {
			s.first.dx = int(int64(g.w) * min(e-slideOutDelay, slideOutTravel) / slideOutTravel)
		}
		s.first.on = s.first.dx < g.w
		return
	}
	s.first = b.rowScene(&b.content.rows[0], now, font.InfotecRegular, g.destW)
	s.formation = s.first.length
	s.coachContents = b.cachedFormation(b.content.rows[0].coaches, now.Sub(b.steadyStart))
	if len(b.content.pages) > 0 {
		if b.info.rolling {
			s.info, s.infoOut = b.info.rollScene(now)
		} else {
			s.info = b.info.scene(now)
		}
	}
	lowerGeo := b.lowerGeometry()
	lowerRow := func(r *row) rowScene {
		if g.compact {
			return b.rowScene(r, now, font.Infotec10x4, b.compactLayout(r.etd).destW)
		}
		return b.rowScene(r, now, g.lowerFace(), lowerGeo.destW)
	}
	switch {
	case len(b.content.rows) < 2:
	case !hasSwap(b.content):
		s.lower[0] = lowerRow(&b.content.rows[1])
	default:
		e := now.Sub(b.swapStart).Milliseconds()
		for i := range len(b.content.rows) - 1 {
			if i != b.swapIndex && (i != b.swapFrom || e >= swapSlide) {
				continue
			}
			r := lowerRow(&b.content.rows[1+i])
			// Real Infotec boards always roll the lower row upwards, even when wrapping back to the 2nd train.
			if e < swapSlide && b.swapFrom != b.swapIndex {
				travel := g.swapTravel
				if i == b.swapFrom {
					r.dy = -int(int64(travel) * e / swapSlide)
				} else {
					r.dy = travel - int(int64(travel)*e/swapSlide)
				}
			}
			r.on = r.dy > -g.lowerFace().Height && r.dy < g.lowerFace().Height
			s.lower[i] = r
		}
	}
}

// rowScene shows a dividing train's destinations on one line when they fit in destW dots of face.
func (b *Board) rowScene(r *row, now time.Time, face *font.Face, destW int) rowScene {
	e := now.Sub(b.steadyStart).Milliseconds()
	sc := rowScene{on: true, prefix: r.prefix, std: r.std, etd: r.etd, etdLevel: fadeLevels}
	sc.length = r.length
	switch {
	case r.joined != "" && face.Width(r.joined) <= destW:
		sc.dest = r.joined
	case len(r.pages) > 0:
		sc.dest = r.pages[int(e/destinationPage)%len(r.pages)]
	}
	if r.cancelled {
		sc.etdLevel = flashLevel(e)
	}
	return sc
}

// flashLevel is a cancelled ETD's brightness e milliseconds into its flash, out of fadeLevels.
func flashLevel(e int64) int {
	switch p := e % flashPeriod; {
	case p < flashOut:
		return int((flashOut - p) * fadeLevels / flashOut)
	case p < flashIn:
		return int((p - flashOut) * fadeLevels / (flashIn - flashOut))
	default:
		return fadeLevels
	}
}

func (b *Board) render(f *frame.Frame, s *scene) {
	f.Clear()
	colour := board.Scale(b.cfg.Colour, s.level, fadeLevels)
	switch s.mode {
	case modeNoServices:
		b.drawLines(f, nreLines, colour)
	case modeWarning:
		b.drawLines(f, s.warning, colour)
	case modeTrains:
		b.renderTrains(f, s, colour)
	}
	b.drawClock(f, s.clock)
}

// Scrolling usually changes only the information band. Preserve the rest of
// the frame when its scene is identical and no other element overlaps the band.
// Short/custom layouts keep the full renderer if their bands overlap.
func (b *Board) renderInfoChange(f *frame.Frame, s, previous *scene) bool {
	if s.mode != modeTrains {
		return false
	}
	still := *s
	still.info, still.infoOut = previous.info, previous.infoOut
	if still != *previous {
		return false
	}
	g := &b.geo
	c := g.infoBand()
	if c.Y0 < g.firstY+font.InfotecRegular.Height || c.Y1 > min(g.sepY, g.secondY, g.clockY) || s.formation > 0 && c.Y1 > g.formationY {
		return false
	}
	f.FillRect(c.X0, c.Y0, c.X1-c.X0, c.Y1-c.Y0, frame.Black)
	b.drawInfo(f, s, board.Scale(b.cfg.Colour, s.level, fadeLevels))
	return true
}

func (b *Board) renderTrains(f *frame.Frame, s *scene, colour frame.RGB) {
	g := &b.geo
	if s.first.on {
		first := s.first
		if g.boxW > 0 {
			first.prefix = ""
		}
		b.drawRow(f, &first, g, firstPrefixFaces, font.InfotecRegular, g.firstY, g.full, colour)
	}
	if g.boxW > 0 {
		boxColour := colour
		if s.steadyPlatform {
			boxColour = b.cfg.Colour
		}
		b.drawPlatformBox(f, boxColour)
	}
	b.drawInfo(f, s, colour)
	if s.formation > 0 {
		b.drawTrainFormation(f, s, colour)
	}
	// The separator stays lit through the slide-out, so fading it in with the new rows would blink it off.
	if b.cfg.ServiceSeparator == nil || *b.cfg.ServiceSeparator {
		for x := g.infoX; x < g.w; x++ {
			f.Set(x, g.sepY, b.dim)
		}
	}
	lowerGeo := b.lowerGeometry()
	for i := range s.lower {
		if s.lower[i].on {
			if g.compact {
				b.drawCompactRow(f, &s.lower[i], colour)
			} else {
				b.drawRow(f, &s.lower[i], lowerGeo, g.lowerPrefixFaces(), g.lowerFace(), g.secondY, g.secondBand(), colour)
			}
		}
	}
}

// lowerGeometry is the layout of the lower rows, which keep the columns of a board without a platform box when
// they aren't aligned beneath it.
func (b *Board) lowerGeometry() *geometry {
	g := &b.geo
	if g.boxW > 0 && b.cfg.AlignPlatformRows != nil && !*b.cfg.AlignPlatformRows {
		legacy := newGeometry(g.w, g.h, b.cfg.RowPrefix)
		return &legacy
	}
	return g
}

// prefixFaces are the faces of a row's prefix: suffix draws the letters of an ordinal, and number everything else.
type prefixFaces struct{ number, suffix *font.Face }

// firstPrefixFaces draws "1st" with letters shorter than its number, as the real boards do on the first row only.
var firstPrefixFaces = prefixFaces{font.InfotecRegular, font.Infotec10x4}

// splitOrdinal separates "1st" into "1" and "st". Any other prefix, such as "1." or "Pl 1", has no suffix.
func splitOrdinal(prefix string) (number, suffix string) {
	n := 0
	for n < len(prefix) && prefix[n] >= '0' && prefix[n] <= '9' {
		n++
	}
	if n == 0 || len(prefix)-n != 2 {
		return prefix, ""
	}
	return prefix[:n], prefix[n:]
}

func (p prefixFaces) width(prefix string) int {
	number, suffix := splitOrdinal(prefix)
	if suffix == "" {
		return p.number.Width(number)
	}
	return p.number.Width(number) + p.number.Spacing + p.suffix.Width(suffix)
}

func (b *Board) drawPrefix(f *frame.Frame, faces prefixFaces, x, y int, prefix string, colour frame.RGB, c board.Clip) {
	number, suffix := splitOrdinal(prefix)
	x = board.DrawText(f, faces.number, x, y, number, colour, c)
	board.DrawText(f, faces.suffix, x, y+faces.number.Baseline-faces.suffix.Baseline, suffix, colour, c)
}

// drawRow keeps the columns of g whichever faces it draws in, because the faces share Infotec Regular's 1ch digit
// advance.
func (b *Board) drawRow(f *frame.Frame, r *rowScene, g *geometry, prefix prefixFaces, text *font.Face, y int, c board.Clip, colour frame.RGB) {
	x, y := r.dx, y+r.dy
	prefixX := x
	if g.boxW > 0 {
		prefixX += (g.boxW - prefix.width(r.prefix)) / 2
	}
	b.drawPrefix(f, prefix, prefixX, y, r.prefix, colour, c.Intersect(board.Clip{X0: x, X1: x + g.prefixW, Y1: g.h}))
	b.drawTime(f, text, x+g.stdX, y, r.std, c, colour)
	dest := c.Intersect(board.Clip{X0: x + g.destX, X1: x + g.destX + g.destW, Y1: g.h})
	board.DrawText(f, text, x+g.destX, y, r.dest, colour, dest)
	etd := board.Scale(colour, r.etdLevel, fadeLevels)
	if isTime(r.etd) {
		exptW := text.Width("Expt ") + text.Spacing
		board.DrawText(f, text, x+g.w-g.timeW-exptW, y, "Expt ", etd, c)
		b.drawTime(f, text, x+g.w-g.timeW, y, r.etd, c, etd)
	} else {
		board.DrawText(f, text, x+g.w-text.Width(r.etd), y, r.etd, etd, c)
	}
}

// drawTime draws HHmm as the web's .time spans: each digit centred in a 1ch cell, but with the colon in a
// narrower cell than the web's to match the real board.
func (b *Board) drawTime(f *frame.Frame, face *font.Face, x, y int, hhmm string, c board.Clip, colour frame.RGB) {
	if len(hhmm) != 4 {
		return
	}
	g := &b.geo
	x = board.DrawCells(f, face, x, y, hhmm[:2], g.ch, colour, c)
	x = board.DrawCells(f, face, x, y, ":", g.colonCell, colour, c)
	board.DrawCells(f, face, x, y, hhmm[2:], g.ch, colour, c)
}

func (b *Board) drawInfo(f *frame.Frame, s *scene, colour frame.RGB) {
	if s.info.on {
		b.drawInfoPage(f, &s.info, &b.infoText, colour)
	}
	if s.infoOut.on {
		b.drawInfoPage(f, &s.infoOut, &b.infoOutText, colour)
	}
}

func (b *Board) drawInfoPage(f *frame.Frame, sc *scrollScene, run *board.TextRun, base frame.RGB) {
	g := &b.geo
	c := g.infoBand()
	y := g.infoY + sc.dy
	colour := board.Scale(base, (fadeLevels-sc.unlit)*(fadeSteps-sc.faded), fadeLevels*fadeSteps)
	board.DrawText(f, g.infoFace(), g.infoX, y, sc.prefix, colour, c)
	run.Draw(f, g.infoFace(), sc.x, y, sc.text, colour, c.Intersect(board.Clip{X0: sc.clipX, X1: g.w, Y1: g.h}))
}

func (b *Board) drawLines(f *frame.Frame, lines [3]string, colour frame.RGB) {
	g := &b.geo
	for i, line := range lines {
		board.DrawText(f, font.InfotecRegular, (g.w-font.InfotecRegular.Width(line))/2, g.lineY[i], line, colour, g.full)
	}
}

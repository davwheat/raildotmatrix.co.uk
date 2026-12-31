package daktronics

import (
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

// rowScene is one train row as drawn this tick. dy shifts it vertically while it slides; clipX hides
// everything left of it during the clear-down wipe.
type rowScene struct {
	on                              bool
	prefix, std, dest, etd, centred string
	dy, clipX                       int
}

// scene is a complete description of one frame. Two ticks that compose equal scenes draw the same picture,
// which is how Tick avoids redrawing a still board; it must stay comparable and free of slices.
type scene struct {
	mode    mode
	warning [3]string
	lit     bool

	first rowScene
	// entering is set while the first row slides up through the three train rows.
	entering  bool
	line2     string
	line2Lead string
	spinnerX  int
	spinnerB  bool
	spinner   bool
	info      scrollScene
	infoRow   int
	third     rowScene

	clock clockScene
}

func (b *Board) compose(now time.Time) scene {
	g := &b.geo
	s := scene{mode: b.mode, warning: b.content.warning, clock: b.clock.scene(now, g.cell)}
	switch b.mode {
	case modeAlteration:
		s.lit = now.Sub(b.modeStart).Milliseconds()/alterationFlash%2 == 0
	case modeTrains:
		b.composeTrains(now, &s)
	}
	return s
}

func (b *Board) composeTrains(now time.Time, s *scene) {
	g := &b.geo
	e := now.Sub(b.phaseStart).Milliseconds()
	switch b.phase {
	case phaseClearDown:
		s.first = firstRowScene(&b.outgoing)
		travel := int64(g.w + clearDownOverrun)
		if e > clearDownDelay {
			s.first.clipX = int(travel * min(e-clearDownDelay, clearDownWipe) / clearDownWipe)
		}
		s.first.on = s.first.clipX < g.w
		if lag := e - clearDownDelay - clearDownSpinnerLag; lag >= 0 && lag < clearDownWipe {
			s.spinner = true
			s.spinnerX = int(travel * lag / clearDownWipe)
			s.spinnerB = e/spinnerFlip%2 == 1
		}
	case phaseSlideIn:
		s.first = firstRowScene(&b.content.rows[0])
		s.first.dy = int(int64(3*g.rowH) * (slideInDuration - e) / slideInDuration)
		s.entering = true
	case phaseSteady:
		b.composeSteady(now, s)
	}
}

func (b *Board) composeSteady(now time.Time, s *scene) {
	g := &b.geo
	first := &b.content.rows[0]
	s.first = firstRowScene(first)
	s.line2, s.line2Lead = first.line2, first.line2Lead
	s.infoRow = 1
	if first.line2 != "" {
		s.infoRow = 2
	}
	if len(b.content.pages) > 0 {
		s.info = b.info.scene(now, font.Text.Height)
	}
	if first.line2 != "" || b.content.lower == 0 {
		return
	}
	r := &b.content.rows[1+b.swapIndex]
	s.third = rowScene{on: true, prefix: r.prefix, std: r.std, etd: r.etd}
	if len(r.pages) > 0 {
		s.third.dest = r.pages[int(now.Sub(b.steadyStart).Milliseconds()/destinationPage)%len(r.pages)]
	}
	if e := now.Sub(b.rowSlideStart).Milliseconds(); e < rowSlideDuration {
		s.third.dy = int(int64(g.rowH) * (rowSlideDuration - e) / rowSlideDuration)
	}
}

func firstRowScene(r *row) rowScene {
	return rowScene{on: true, prefix: r.prefix, std: r.std, dest: r.line1, etd: r.etd, centred: r.centred}
}

func (b *Board) render(f *frame.Frame, s *scene) {
	f.Clear()
	switch s.mode {
	case modeNoServices:
		b.drawCentred(f, 1, "CUSTOMER INFORMATION SYSTEM")
	case modeWarning:
		for i, line := range s.warning {
			b.drawCentred(f, i, line)
		}
	case modeAlteration:
		if s.lit {
			b.drawCentred(f, 1, "PLATFORM ALTERATION")
		}
	case modeTrains:
		b.renderTrains(f, s)
	}
	b.drawClock(f, &s.clock)
}

// Information scrolling occupies its own clipped row. When every other scene
// field is unchanged, only that row needs clearing and drawing again.
func (b *Board) renderChange(f *frame.Frame, s, previous *scene) bool {
	still := *s
	still.clock = previous.clock
	if still == *previous {
		y := b.geo.rowTop(3)
		f.FillRect(0, y, f.W, f.H-y, frame.Black)
		b.drawClock(f, &s.clock)
		return true
	}
	if s.mode != modeTrains || b.phase != phaseSteady {
		return false
	}
	still = *s
	still.info = previous.info
	if still != *previous {
		return false
	}
	c := b.geo.band(s.infoRow)
	f.FillRect(c.X0, c.Y0, c.X1-c.X0, c.Y1-c.Y0, frame.Black)
	if s.info.on {
		b.drawInfo(f, &s.info, s.infoRow)
	}
	return true
}

func (b *Board) renderTrains(f *frame.Frame, s *scene) {
	g := &b.geo
	if s.first.on {
		if s.entering {
			for i := range 3 {
				b.drawRow(f, &s.first, 0, g.band(i))
			}
		} else {
			b.drawRow(f, &s.first, 0, g.band(0))
		}
	}
	if s.spinner {
		board.DrawGlyph(f, spinnerGlyph(s.spinnerB), s.spinnerX, g.textY(0), b.cfg.Colour, g.band(0))
	}
	if s.line2 != "" {
		board.DrawText(f, font.Text, g.stdRight-font.Text.Width(s.line2Lead), g.textY(1), s.line2Lead, b.cfg.Colour, g.band(1))
		board.DrawText(f, font.Text, g.destX, g.textY(1), s.line2, b.cfg.Colour, g.band(1))
	}
	if s.info.on {
		b.drawInfo(f, &s.info, s.infoRow)
	}
	if s.third.on {
		b.drawRow(f, &s.third, 2, g.band(2))
	}
}

func (b *Board) drawRow(f *frame.Frame, r *rowScene, rowIndex int, c board.Clip) {
	g := &b.geo
	c.X0 = max(c.X0, r.clipX)
	y := g.textY(rowIndex) + r.dy
	if r.centred != "" {
		board.DrawText(f, font.Text, (g.w-font.Text.Width(r.centred))/2, y, r.centred, b.cfg.Colour, c)
		return
	}
	b.drawPrefix(f, r.prefix, y, c.Intersect(board.Clip{X1: g.prefixW, Y1: g.h}))
	board.DrawCells(f, font.Text, g.stdX, y, r.std, g.ch, b.cfg.Colour, c)
	board.DrawText(f, font.Text, g.destX, y, r.dest, b.cfg.Colour, c.Intersect(board.Clip{X0: g.destX, X1: g.destX + g.destWidth(r.etd), Y1: g.h}))
	if isTime(r.etd) {
		board.DrawCells(f, font.Text, g.w-g.etdWidth(r.etd), y, r.etd, g.ch, b.cfg.Colour, c)
	} else {
		board.DrawText(f, font.Text, g.w-g.etdWidth(r.etd), y, r.etd, b.cfg.Colour, c)
	}
}

// drawPrefix pads the narrow "1" of the first train's "1st" by a dot on each side. Every other prefix, "1."
// included, is drawn as it is.
func (b *Board) drawPrefix(f *frame.Frame, prefix string, y int, c board.Clip) {
	if prefix != "1st" {
		board.DrawText(f, font.Text, 0, y, prefix, b.cfg.Colour, c)
		return
	}
	x := board.DrawText(f, font.Text, 1, y, "1", b.cfg.Colour, c)
	board.DrawText(f, font.Text, x+1, y, "st", b.cfg.Colour, c)
}

func isTime(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := range 4 {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (b *Board) drawInfo(f *frame.Frame, sc *scrollScene, rowIndex int) {
	g := &b.geo
	c := g.band(rowIndex)
	y := g.textY(rowIndex) + sc.dy
	if sc.period > 0 {
		for x := sc.x; x < g.w; x += sc.period {
			b.infoText.Draw(f, font.Text, x, y, sc.text, b.cfg.Colour, c)
		}
		return
	}
	x := board.DrawText(f, font.Text, sc.x, y, sc.prefix, b.cfg.Colour, c)
	if sc.prefixOnly {
		return
	}
	if sc.prefix == "" {
		x = sc.x
	}
	b.infoText.Draw(f, font.Text, x, y, sc.text, b.cfg.Colour, c)
}

func (b *Board) drawCentred(f *frame.Frame, rowIndex int, s string) {
	g := &b.geo
	board.DrawText(f, font.Text, (g.w-font.Text.Width(s))/2, g.textY(rowIndex), s, b.cfg.Colour, g.band(rowIndex))
}

func (b *Board) drawClock(f *frame.Frame, c *clockScene) {
	g := &b.geo
	y := g.rowTop(3) + max((g.rowH-font.Clock.Height)/2-1, 0)
	for i, d := range c {
		if d.right <= d.left {
			continue
		}
		x := g.clockX + i*g.cell
		glyph := board.GlyphOf(font.Clock, rune(d.ch))
		board.DrawGlyph(f, glyph, x+(g.cell-glyph.Width)/2, y, b.cfg.Colour, board.Clip{X0: x + int(d.left), X1: x + int(d.right), Y1: g.h})
	}
}

// The clear-down spinner alternates between '×' and '÷'. The web relies on the browser's fallback font for
// them, so when the dot font lacks them these stand in.
var (
	spinnerCross  = font.Glyph{Width: 5, Rows: []uint16{0b00000, 0b10001, 0b01010, 0b00100, 0b01010, 0b10001, 0b00000}}
	spinnerObelus = font.Glyph{Width: 5, Rows: []uint16{0b00000, 0b00100, 0b00000, 0b11111, 0b00000, 0b00100, 0b00000}}
)

func spinnerGlyph(second bool) font.Glyph {
	r, local := '×', spinnerCross
	if second {
		r, local = '÷', spinnerObelus
	}
	if g, ok := font.Text.Glyphs[r]; ok {
		return g
	}
	return local
}

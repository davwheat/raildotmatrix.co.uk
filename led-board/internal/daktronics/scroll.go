package daktronics

import (
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
)

// DefaultScrollSpeed is the scroll speed in dots per second: the web's 550 px/s at 11.43 px per dot.
const DefaultScrollSpeed = 48

// Timings of SlideyScrollText.tsx, in milliseconds.
const (
	scrollPauseAtEnds   = 1000
	scrollSlideDown     = 400
	scrollSlideDownRest = 1500
)

// loopGapSpaces is the number of spaces between a repeating message and its next copy. On the real board, the dots
// either side of the gap are 51 apart, which is ten spaces and the full stop's spacing.
const loopGapSpaces = 10

type scrollPhase uint8

const (
	// scrollHidden is the pause before anything appears: the prefix waits above the row, the text off its
	// right edge.
	scrollHidden scrollPhase = iota
	// scrollDropping is the prefix sliding down into view at the right edge of the row.
	scrollDropping
	// scrollResting holds the prefix in place before the line moves.
	scrollResting
	// scrollMoving is the whole line travelling left until it has left the row.
	scrollMoving
	// scrollGone is the pause after the line has gone, before the next page.
	scrollGone
	// scrollHeld is a line that fits the row standing still at its left edge until the page changes.
	scrollHeld
	// scrollLooping is a line that scrolls in from the right and repeats without a pause until the page changes.
	scrollLooping
)

// scroller is a port of SlideyScrollText: a prefix drops in at the right-hand edge, waits, and then the whole
// line scrolls off to the left. Without a prefix the line simply scrolls in from the right.
type scroller struct {
	// loop repeats each page's text, which must have no prefix, instead of moving on to the next page.
	loop         bool
	prefix, text string
	hold         bool
	prefixW      int
	lineW        int
	outerW       int
	phase        scrollPhase
	start        time.Time
	// speed is the scroll speed in dots per second.
	speed int
}

func (s *scroller) reset(p page, outerW int, now time.Time) {
	s.prefix, s.text, s.hold = p.prefix, p.text, p.hold
	s.prefixW = font.Text.Width(p.prefix)
	s.lineW = font.Text.Width(p.prefix) + font.Text.Width(p.text)
	if p.prefix != "" && p.text != "" {
		s.lineW += font.Text.Spacing
	}
	s.outerW = outerW
	s.phase = scrollHidden
	s.start = now
}

// startX is where the line's left edge sits while the prefix is shown at the right edge of the row.
func (s *scroller) startX() int { return s.outerW - s.prefixW }

// period is the distance between the left edges of two copies of a repeating line.
func (s *scroller) period() int {
	return s.lineW + font.Text.Spacing + loopGapSpaces*font.Text.Advance(' ')
}

// endless reports whether the current phase lasts until the page changes.
func (s *scroller) endless() bool { return s.phase == scrollHeld || s.phase == scrollLooping }

// duration is the length of the current phase, which mustn't be endless.
func (s *scroller) duration() int64 {
	switch s.phase {
	case scrollHidden, scrollGone:
		return scrollPauseAtEnds
	case scrollDropping:
		return scrollSlideDown
	case scrollResting:
		return scrollSlideDownRest
	default:
		return int64(s.startX()+s.lineW) * 1000 / int64(s.speed)
	}
}

// advance moves through the phases that have elapsed by now and reports whether the page finished.
func (s *scroller) advance(now time.Time) bool {
	for !s.endless() {
		d := s.duration()
		if now.Sub(s.start).Milliseconds() < d {
			return false
		}
		s.start = s.start.Add(time.Duration(d) * time.Millisecond)
		switch s.phase {
		case scrollHidden:
			switch {
			case s.loop:
				s.phase = scrollLooping
			case s.hold && s.lineW <= s.outerW:
				s.phase = scrollHeld
			case s.prefix == "":
				s.phase = scrollMoving
			default:
				s.phase = scrollDropping
			}
		case scrollDropping:
			s.phase = scrollResting
		case scrollResting:
			s.phase = scrollMoving
		case scrollMoving:
			s.phase = scrollGone
		case scrollGone:
			return true
		}
	}
	return false
}

// scrollScene is where the line is drawn this tick: x is its left edge and dy its vertical offset while the
// prefix drops in, during which only the prefix is drawn. A repeating line has a copy every period dots to the
// right of x.
type scrollScene struct {
	prefix, text string
	x, dy        int
	period       int
	prefixOnly   bool
	on           bool
}

func (s *scroller) scene(now time.Time, dropHeight int) scrollScene {
	e := now.Sub(s.start).Milliseconds()
	sc := scrollScene{prefix: s.prefix, text: s.text, on: true}
	switch s.phase {
	case scrollHidden, scrollGone:
		return scrollScene{}
	case scrollDropping:
		sc.x = s.startX()
		sc.dy = -int(int64(dropHeight) * (scrollSlideDown - e) / scrollSlideDown)
		sc.prefixOnly = true
	case scrollResting:
		sc.x = s.startX()
		sc.prefixOnly = true
	case scrollMoving:
		sc.x = s.startX() - int(e*int64(s.speed)/1000)
	case scrollLooping:
		sc.period = s.period()
		travelled := e * int64(s.speed) / 1000
		if past := travelled - int64(s.outerW); past > 0 {
			sc.x = -int(past % int64(sc.period))
		} else {
			sc.x = s.outerW - int(travelled)
		}
	case scrollHeld:
		sc.x = 0
	}
	return sc
}

package infotec

import "time"

// DefaultScrollSpeed is the scroll speed in dots per second. The web scrolls at 550 px/s, which is 77 dots/s at
// 7.17 px per dot, but that reads as too fast on the physical panel, whose dots are larger.
const DefaultScrollSpeed = 60

// Timings of SlideyScrollText.tsx, TrainServiceAdditionalInfo.tsx and trainServiceAdditionalInfo.scss, in
// milliseconds.
const (
	scrollPauseAtEnds = 1000
	// infoHold and callingHold are how long a page that fits its row stays before the next one.
	infoHold    = 8000
	callingHold = 5000
	// pageAppearDelay is the 0.5 s transition delay before a selected page is visible.
	pageAppearDelay = 500
	// infoSlideIn is the info-in animation that lifts the service-information page into its row.
	infoSlideIn = 200
	// callingFadeIn is how long a calling page whose list scrolls takes to fade in once it appears, as the
	// rows do after a slide-out.
	callingFadeIn = arriveFade
	// pageFade is the linear opacity transition of a page going out, and fadeSteps how many brightness steps
	// it takes: one per refresh at the board's default 60 Hz.
	pageFade  = 200
	fadeSteps = 12
	// prefixSpacing is the room between a calling-point prefix wider than the destination column and its list.
	prefixSpacing = 2
)

type scrollPhase uint8

const (
	// scrollWaiting is the pause with the text parked off the right edge of its area, or the whole showing of
	// a text that fits.
	scrollWaiting scrollPhase = iota
	// scrollMoving is the text travelling left until it has left its area.
	scrollMoving
	// scrollGone is the pause after the text has gone, before the next page.
	scrollGone
)

// scroller is a port of SlideyScrollText: a text that fits its area is shown for a fixed time; one that does
// not starts off the area's right edge, waits, scrolls left until it is off the left edge, and waits again.
// The prefix stays put at the left edge of the row.
type scroller struct {
	prefix, text string
	// x0 is the left edge of the area the text scrolls through and outerW its width.
	x0, outerW, textW int
	static            bool
	hold              int64
	// speed is the scroll speed in dots per second.
	speed int
	// slide is how far the service-information page rises into the row when shown, or 0 for a calling page.
	slide int
	phase scrollPhase
	// rolling is whether the page rolls in as the one in fading rolls out, instead of appearing after a gap.
	rolling bool
	// selected is when the page was chosen and start when the current phase began.
	selected, start time.Time
	// fading is the page that finished last, shown fading while the next one waits to appear, or rolling out as
	// the next one rolls in, and fadeStart when it finished.
	fading    scrollScene
	fadeStart time.Time
}

// pageX returns the left edge of the area that p's text is shown in, and whether the text fits there.
func (g *geometry) pageX(p page) (x int, fits bool) {
	text := g.infoFace()
	x = g.infoX
	staticX := x
	if p.prefix != "" {
		// The list lines up with the destination column unless the prefix is too wide for that (min-width and
		// padding-right in the SCSS).
		x = max(g.infoDestX, g.infoX+text.Width(p.prefix)+prefixSpacing)
		// Stationary text needs a full word space after the prefix, including when checking whether it fits.
		staticX = max(x, g.infoX+text.Width(p.prefix+" ")+text.Spacing)
	}
	if text.Width(p.text) <= g.w-staticX {
		return staticX, true
	}
	return x, false
}

// pagesRoll reports whether each page rolls into the next, as the real boards do when none of them has to scroll.
func (g *geometry) pagesRoll(pages []page) bool {
	for _, p := range pages {
		if _, fits := g.pageX(p); !fits {
			return false
		}
	}
	return len(pages) >= 2
}

func (s *scroller) reset(p page, g *geometry, now time.Time) {
	s.prefix, s.text = p.prefix, p.text
	s.textW = g.infoFace().Width(p.text)
	s.x0, s.static = g.pageX(p)
	s.rolling = false
	s.outerW = g.w - s.x0
	// A page that fits its row rises into place; a list that has to scroll enters from the right instead.
	s.slide = 0
	if s.static || p.prefix == "" {
		s.slide = g.infoSlide
	}
	s.hold = p.hold
	s.phase = scrollWaiting
	s.selected, s.start = now, now
}

func (s *scroller) duration() int64 {
	switch {
	case s.static:
		return s.hold
	case s.phase == scrollMoving:
		return int64(s.textW+s.outerW) * 1000 / int64(s.speed)
	case s.phase == scrollWaiting && s.slide == 0:
		// The list sets off as its prefix starts to fade in, so the two happen together.
		return pageAppearDelay
	default:
		return scrollPauseAtEnds
	}
}

// advance moves through the phases that have elapsed by now and reports whether the page finished.
func (s *scroller) advance(now time.Time) bool {
	for {
		d := s.duration()
		if now.Sub(s.start).Milliseconds() < d {
			return false
		}
		s.start = s.start.Add(time.Duration(d) * time.Millisecond)
		switch {
		case s.static:
			s.fading = scrollScene{prefix: s.prefix, text: s.text, x: s.x0, clipX: s.x0, on: true}
			s.fadeStart = s.start
			return true
		case s.phase == scrollGone:
			return true
		case s.phase == scrollWaiting:
			s.phase = scrollMoving
		default:
			s.phase = scrollGone
		}
	}
}

// entrance is how long the page takes to settle once it appears: a calling list that has to scroll fades its
// prefix in, and every other page rises into its row.
func (s *scroller) entrance() int64 {
	if s.slide > 0 {
		return infoSlideIn
	}
	return callingFadeIn
}

// scrollScene is where the page is drawn this tick: x is the text's left edge, clipX the left edge of the area
// it is visible in, dy its offset while the page rises into the row, unlit how many of the fadeLevels of
// brightness it has still to gain as it fades in, and faded how many of the fadeSteps it has lost as it fades out.
type scrollScene struct {
	prefix, text string
	x, clipX, dy int
	unlit, faded int
	on           bool
}

// fadedSteps is how far a fade that began f milliseconds ago has got.
func fadedSteps(f int64) int {
	return int(f * fadeSteps / pageFade)
}

// rollScene returns the page rolling into the row and the one it replaces, both moving up together.
func (s *scroller) rollScene(now time.Time) (in, out scrollScene) {
	in = scrollScene{prefix: s.prefix, text: s.text, x: s.x0, clipX: s.x0, on: true}
	if e := now.Sub(s.selected).Milliseconds(); e < swapSlide {
		out = s.fading
		out.dy = -int(int64(s.slide) * e / swapSlide)
		in.dy = s.slide + out.dy
	}
	return in, out
}

func (s *scroller) scene(now time.Time) scrollScene {
	e := now.Sub(s.selected).Milliseconds()
	if e < pageAppearDelay {
		if f := now.Sub(s.fadeStart).Milliseconds(); f >= 0 && f < pageFade {
			sc := s.fading
			sc.faded = fadedSteps(f)
			return sc
		}
		return scrollScene{}
	}
	sc := scrollScene{prefix: s.prefix, text: s.text, x: s.x0, clipX: s.x0, on: true}
	if s.slide > 0 && e < pageAppearDelay+infoSlideIn {
		sc.dy = int(int64(s.slide) * (pageAppearDelay + infoSlideIn - e) / infoSlideIn)
	}
	if s.slide == 0 && e < pageAppearDelay+callingFadeIn {
		sc.unlit = int(int64(fadeLevels) * (pageAppearDelay + callingFadeIn - e) / callingFadeIn)
	}
	switch {
	case s.static:
	case s.phase == scrollMoving:
		sc.x = s.x0 + s.outerW - int(now.Sub(s.start).Milliseconds()*int64(s.speed)/1000)
	case s.phase == scrollGone:
		// Once the list has gone the prefix has nothing to label, so it fades out rather than waiting for
		// the next page.
		f := now.Sub(s.start).Milliseconds()
		sc.text = ""
		sc.faded = fadedSteps(f)
		sc.on = f < pageFade
	default:
		sc.text = ""
	}
	return sc
}

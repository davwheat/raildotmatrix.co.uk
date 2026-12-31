package infotec

import (
	"strings"
	"testing"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/fixtures"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

func TestScrollingFontControlsTextFit(t *testing.T) {
	for _, small := range []bool{false, true} {
		b := New(Config{Width: 256, Height: 64, SmallScrollingText: small})
		// This page fits only in the small font: 174 dots versus 209 in a 201-dot area.
		p := page{prefix: "Calling at:", text: strings.Repeat("k", 35), hold: callingHold}
		b.info.reset(p, &b.geo, fixtures.Clock)
		if b.info.static != small {
			t.Fatalf("small=%v: static=%v, text width=%d, available=%d", small, b.info.static, b.info.textW, b.info.outerW)
		}
		// Longer text must still scroll completely offscreen, using its selected font's width.
		p.text = strings.Repeat("k", 60)
		b.info.reset(p, &b.geo, fixtures.Clock)
		if b.info.static {
			t.Fatal("long page did not scroll")
		}
		face := font.InfotecRegular
		if small {
			face = font.Infotec10x5
		}
		end := fixtures.Clock.Add(time.Duration(pageAppearDelay+(face.Width(p.text)+b.info.outerW)*1000/DefaultScrollSpeed) * time.Millisecond)
		b.info.advance(end.Add(-time.Millisecond))
		if b.info.phase != scrollMoving {
			t.Fatal("scroll finished before the last character left the row")
		}
		b.info.advance(end)
		if b.info.phase != scrollGone {
			t.Fatal("scroll continued after the last character left the row")
		}
	}
}

func TestSmallScrollingTextClipsAnimation(t *testing.T) {
	for _, size := range sizes {
		for _, box := range []string{"", "2"} {
			b := New(Config{Width: size[0], Height: size[1], PlatformBox: box, SmallScrollingText: true})
			g := &b.geo
			for _, p := range []page{
				{text: "A Southern service.", hold: infoHold},
				{prefix: "Front 12 coaches:", text: strings.Repeat("Brighton, ", 12), hold: callingHold},
			} {
				b.info.reset(p, g, fixtures.Clock)
				if p.prefix != "" && b.info.x0 < g.infoX+font.Infotec10x5.Width(p.prefix)+prefixSpacing {
					t.Fatal("calling points overlap their prefix")
				}
				for elapsed := time.Duration(0); elapsed < 8*time.Second; elapsed += tick {
					now := fixtures.Clock.Add(elapsed)
					b.info.advance(now)
					sc := b.info.scene(now)
					f := frame.New(g.w, g.h)
					if sc.on {
						b.drawInfoPage(f, &sc, &b.infoText, board.White)
					}
					if x, y, lit := litOutside(f, [2]int{g.infoY, g.infoY + font.Infotec10x5.Height}); lit {
						t.Fatalf("%dx%d box=%q at %v: information pixel outside small row at (%d,%d)", g.w, g.h, box, elapsed, x, y)
					}
				}
			}
		}
	}
}

// shortCallsView is a train whose calling points and service information both fit their row.
func shortCallsView(length int) model.View {
	v := fixtures.Steps("single-departure")[0]
	v.Services = v.Services[:1]
	s := &v.Services[0]
	s.Length, s.Coaches = length, nil
	s.CallPoints = s.CallPoints[:1:1]
	s.CallPoints[0].Divides = nil
	return v
}

func TestStaticPagesRoll(t *testing.T) {
	for _, cfg := range []Config{
		{}, {SmallScrollingText: true}, {PlatformBox: "2"}, {PlatformBox: "2", SmallScrollingText: true},
		{PlatformBox: "2", CompactLowerRow: &separateClock},
	} {
		for _, size := range sizes {
			cfg.Width, cfg.Height = size[0], size[1]
			b := New(cfg)
			b.Update(shortCallsView(4))
			f, want := frame.New(size[0], size[1]), frame.New(size[0], size[1])
			b.Tick(fixtures.Clock, f)
			if len(b.content.pages) != 2 || !b.info.static || b.info.rolling {
				t.Fatalf("pages = %+v, scroller = %+v", b.content.pages, b.info)
			}
			g := &b.geo
			at := fixtures.Clock
			for turn := range 4 {
				from := b.content.pages[turn%2]
				at = at.Add(time.Duration(from.hold) * time.Millisecond)
				lastDy := g.infoSlide + 1
				for e := int64(0); e < 2000; e += 5 {
					b.Tick(at.Add(time.Duration(e)*time.Millisecond), f)
					in, out := b.last.info, b.last.infoOut
					if in.text != b.content.pages[(turn+1)%2].text || in.faded != 0 || in.unlit != 0 || !in.on {
						t.Fatalf("turn %d at %d ms: incoming page %+v", turn, e, in)
					}
					if in.dy > lastDy || in.dy < 0 {
						t.Fatalf("turn %d at %d ms: page moved from %d to %d", turn, e, lastDy, in.dy)
					}
					lastDy = in.dy
					if out.on != (e < swapSlide) || e >= swapSlide && in.dy != 0 {
						t.Fatalf("turn %d at %d ms: outgoing %+v, incoming %+v", turn, e, out, in)
					}
					if out.on && (out.text != from.text || in.dy-out.dy != g.infoSlide || out.faded != 0) {
						t.Fatalf("turn %d at %d ms: outgoing %+v, incoming %+v", turn, e, out, in)
					}
					b.render(want, &b.last)
					if !f.Equal(want) {
						t.Fatalf("turn %d at %d ms: partial rendering differs", turn, e)
					}
				}
			}
		}
	}
}

func TestPagesRollOnlyWhenEveryPageFits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pages []page
		want  bool
	}{
		{"every page fits", []page{{"", "One.", infoHold}, {"Calling at:", "Two only.", callingHold}}, true},
		{"one page", []page{{"", "One.", infoHold}}, false},
		{"one page scrolls", []page{{"", "One.", infoHold}, {"", "Two.", infoHold}, {"Calling at:", strings.Repeat("Brighton, ", 12), callingHold}}, false},
	} {
		b := newTestBoard(t)
		b.Update(shortCallsView(4))
		b.Tick(fixtures.Clock, frame.New(testW, testH))
		b.content.pages = tc.pages
		b.selectPage(0, fixtures.Clock)
		b.advance(fixtures.Clock.Add(infoHold * time.Millisecond))
		if b.info.rolling != tc.want {
			t.Errorf("%s: rolling = %v, want %v", tc.name, b.info.rolling, tc.want)
		}
	}
}

func TestRollDeadlinesPreserveEveryFrame(t *testing.T) {
	for _, pixels := range []bool{false, true} {
		cfg := Config{Width: testW, Height: testH, PlatformBox: "2"}
		regular, scheduled := New(cfg), New(cfg)
		regular.Update(shortCallsView(4))
		scheduled.Update(shortCallsView(4))
		want, got := frame.New(testW, testH), frame.New(testW, testH)
		var next time.Time
		calls := 0
		const ticks = 30000 / 5
		for i := range ticks {
			now := fixtures.Clock.Add(3*time.Millisecond + time.Duration(i)*5*time.Millisecond)
			regular.Tick(now, want)
			if next.IsZero() || !now.Before(next) {
				scheduled.Tick(now, got)
				next = scheduled.nextTick(now, pixels)
				calls++
			}
			if !got.Equal(want) {
				t.Fatalf("pixels %v, tick %d: postponed a visible change until %v", pixels, i, next)
			}
		}
		if calls > ticks/10 {
			t.Errorf("pixels %v: %d of %d ticks were due", pixels, calls, ticks)
		}
	}
}

func TestRollDoesNotAllocate(t *testing.T) {
	b := newTestBoard(t)
	b.Update(shortCallsView(4))
	f := frame.New(testW, testH)
	now := fixtures.Clock
	// Long enough for both pages to roll twice.
	if n := testing.AllocsPerRun(1, func() {
		for range 6000 {
			now = now.Add(5 * time.Millisecond)
			b.Tick(now, f)
		}
	}); n != 0 {
		t.Errorf("%v allocations over two page cycles", n)
	}
}

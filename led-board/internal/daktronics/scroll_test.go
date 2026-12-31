package daktronics

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/fixtures"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

// steadyWorldline returns a settled Worldline board whose information row starts showing text at the returned time.
func steadyWorldline(tb testing.TB, w, speed int, text string) (*Board, *frame.Frame, time.Time) {
	tb.Helper()
	b := New(Config{Width: w, Height: testH, WorldlinePowered: true, ScrollSpeed: speed})
	f := frame.New(w, testH)
	b.Update(fixtures.Steps("single-departure")[0])
	b.Tick(fixtures.Clock, f)
	settled := fixtures.Clock.Add(slideInDuration * time.Millisecond)
	b.Tick(settled, f)
	if b.mode != modeTrains || b.phase != phaseSteady {
		tb.Fatalf("mode %v phase %v, want the trains settled", b.mode, b.phase)
	}
	b.content.pages = []page{{text: text}}
	b.info.reset(b.content.pages[0], w, settled)
	return b, f, settled.Add(scrollPauseAtEnds * time.Millisecond)
}

func TestWorldlineRepeatsWithoutAPause(t *testing.T) {
	texts := map[string]string{
		"short":            "Hi.",
		"video":            "Calling at Charing Cross only.   No onboard toilets.",
		"longer than tile": strings.Repeat("Calling at Clapham Junction. ", 12),
	}
	const gap = 51
	for _, w := range []int{testW, 193, 32} {
		for _, speed := range []int{DefaultScrollSpeed, 77} {
			for name, text := range texts {
				t.Run(fmt.Sprintf("%d/%d/%s", w, speed, name), func(t *testing.T) {
					b, f, start := steadyWorldline(t, w, speed, text)
					period := int64(font.Text.Width(text) + gap)
					want := frame.New(w, testH)
					band := b.geo.band(b.last.infoRow)
					check := func(at time.Duration) {
						t.Helper()
						b.Tick(start.Add(at), f)
						want.Clear()
						travelled := at.Milliseconds() * int64(speed) / 1000
						for k := max(0, (travelled-int64(w))/period-1); k*period < travelled; k++ {
							board.DrawText(want, font.Text, int(int64(w)-travelled+k*period), b.geo.textY(b.last.infoRow), text, board.Amber, band)
						}
						for y := band.Y0; y < band.Y1; y++ {
							for x := range w {
								if f.At(x, y) != want.At(x, y) {
									t.Fatalf("at %v: dot (%d,%d) = %v, want %v", at, x, y, f.At(x, y), want.At(x, y))
								}
							}
						}
					}
					for at := time.Duration(0); at < 45*time.Second; at += 17 * time.Millisecond {
						check(at)
					}
					for at := 100 * time.Hour; at < 100*time.Hour+3*time.Second; at += 17 * time.Millisecond {
						check(at)
					}
				})
			}
		}
	}
}

func TestWorldlinePixelDeadlinesFollowTheLoop(t *testing.T) {
	b, f, start := steadyWorldline(t, testW, 77, "Calling at Charing Cross only.")
	now := start.Add(9 * time.Hour)
	b.Tick(now, f)
	for range 2000 {
		next := b.NextPixelTick(now)
		if !next.After(now) {
			t.Fatalf("at %v: next tick %v isn't later", now, next)
		}
		before := b.last.info
		b.Tick(next.Add(-time.Millisecond), f)
		if b.last.info != before {
			t.Fatalf("at %v: the text moved before the deadline %v", now, next)
		}
		b.Tick(next, f)
		now = next
	}
	if next := b.NextTick(now); !next.IsZero() {
		t.Fatalf("NextTick = %v, want an immediate tick while the text moves", next)
	}
}

func TestWorldlineChangedMessageEntersFromTheRight(t *testing.T) {
	b := newTestBoard(t, true)
	f := frame.New(testW, testH)
	v := fixtures.Steps("single-departure")[0]
	b.Update(v)
	changed := fixtures.Clock.Add(30 * time.Second)
	for now := fixtures.Clock; now.Before(changed); now = now.Add(tick) {
		b.Tick(now, f)
	}
	v = fixtures.Steps("single-departure")[0]
	v.Services[0].Length++
	b.Update(v)
	b.Tick(changed, f)
	if b.last.info.on {
		t.Fatalf("info = %+v as the message changes, want an empty row", b.last.info)
	}
	b.Tick(changed.Add(scrollPauseAtEnds*time.Millisecond+500*time.Millisecond), f)
	if info := b.last.info; info.text != b.content.pages[0].text || info.x != testW-DefaultScrollSpeed/2 {
		t.Fatalf("info = %+v, want the new message entering from the right", info)
	}
}

func TestWorldlineScrollDoesNotAllocate(t *testing.T) {
	b, f, now := steadyWorldline(t, testW, DefaultScrollSpeed, strings.Repeat("Calling at Clapham Junction. ", 12))
	step := func() {
		now = now.Add(21 * time.Millisecond)
		b.Tick(now, f)
	}
	for range 5000 {
		step()
	}
	if n := testing.AllocsPerRun(5000, step); n != 0 {
		t.Fatalf("a scrolling tick allocates %v times", n)
	}
}

func BenchmarkWorldlineScroll(b *testing.B) {
	for _, bench := range []struct{ name, text string }{
		{"short", "Calling at Hove only."},
		{"typical", "Calling at Clapham Junction, East Croydon, Gatwick Airport and Brighton. A Southern service which has 8 coaches."},
		{"long", strings.Repeat("Calling at Clapham Junction. ", 12)},
	} {
		b.Run(bench.name, func(b *testing.B) {
			board, f, now := steadyWorldline(b, testW, DefaultScrollSpeed, bench.text)
			b.ReportAllocs()
			for b.Loop() {
				now = now.Add(21 * time.Millisecond)
				board.Tick(now, f)
			}
		})
	}
}

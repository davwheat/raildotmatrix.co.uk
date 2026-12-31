package daktronics

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/fixtures"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

const (
	testW, testH = 256, 64
	tick         = 20 * time.Millisecond
)

// sizes are the sizes the board is drawn at: the LED panel, and raildotmatrix.co.uk, which draws it in the dots of
// its old web layout.
var sizes = [][2]int{{testW, testH}, {193, 36}}

func newTestBoard(t *testing.T, worldline bool) *Board {
	t.Helper()
	return newSizedBoard(t, testW, testH, worldline)
}

func newSizedBoard(t *testing.T, w, h int, worldline bool) *Board {
	t.Helper()
	zone, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	return New(Config{Width: w, Height: h, Zone: zone, WorldlinePowered: worldline})
}

// run drives the board through a fixture at 50 Hz for the given duration, sending any second view after two
// seconds, and returns how many ticks redrew.
func run(t *testing.T, b *Board, name string, d time.Duration, check func(now time.Time, drew bool, f *frame.Frame)) int {
	t.Helper()
	steps := fixtures.Steps(name)
	if steps == nil {
		t.Fatalf("unknown fixture %q", name)
	}
	f := frame.New(b.cfg.Width, b.cfg.Height)
	b.Update(steps[0])
	redraws := 0
	for now := fixtures.Clock; now.Before(fixtures.Clock.Add(d)); now = now.Add(tick) {
		if len(steps) > 1 && now.Equal(fixtures.Clock.Add(2*time.Second)) {
			b.Update(steps[1])
		}
		drew := b.Tick(now, f)
		if drew {
			redraws++
		}
		if check != nil {
			check(now, drew, f)
		}
	}
	return redraws
}

func TestFixturesStayWithinRows(t *testing.T) {
	for _, size := range sizes {
		for _, worldline := range []bool{false, true} {
			for _, name := range fixtures.Names {
				b := newSizedBoard(t, size[0], size[1], worldline)
				g := b.geo
				run(t, b, name, 40*time.Second, func(now time.Time, _ bool, f *frame.Frame) {
					for y := range f.H {
						if y%g.rowH < g.rowH-2 {
							continue
						}
						for x := range f.W {
							if f.At(x, y) != frame.Black {
								t.Fatalf("%dx%d %s (worldline=%v) at %v: dot lit at (%d,%d), in the gap below row %d",
									size[0], size[1], name, worldline, now.Sub(fixtures.Clock), x, y, y/g.rowH)
							}
						}
					}
				})
			}
		}
	}
}

// expectStill drives the board to the window [from, to) and fails if any tick inside it redraws.
func expectStill(t *testing.T, b *Board, name string, from, to time.Duration) {
	t.Helper()
	run(t, b, name, to, func(now time.Time, drew bool, _ *frame.Frame) {
		e := now.Sub(fixtures.Clock)
		if e > from && e < to && drew {
			t.Fatalf("%s: tick at %v redrew a still board", name, e)
		}
	})
}

func TestStillBoardDoesNotRedraw(t *testing.T) {
	for _, name := range []string{"connecting", "no-departures", "stand-clear", "non-public-train"} {
		// The clock flips for half a second after each change, so the second half of a second is still.
		expectStill(t, newTestBoard(t, false), name, 5500*time.Millisecond, 6*time.Second)
	}
}

func TestPausedScrollDoesNotRedraw(t *testing.T) {
	// After the 1.6 s entrance and the 1 s hidden pause, the prefix drops for 0.4 s and then rests for 1.5 s,
	// and row 3 settled 0.4 s after the entrance; from 3.5 s only the clock's second changes at 4 s.
	expectStill(t, newTestBoard(t, false), "busy-board", 3500*time.Millisecond, 4*time.Second)
}

func TestFirstTrainChangeClearsDown(t *testing.T) {
	b := newTestBoard(t, false)
	sawSpinner, sawEntrance := false, false
	run(t, b, "first-departs", 8*time.Second, func(time.Time, bool, *frame.Frame) {
		switch {
		case b.mode == modeTrains && b.phase == phaseClearDown && b.last.spinner:
			sawSpinner = true
		case b.mode == modeTrains && b.phase == phaseSlideIn && b.last.first.dy > 0:
			sawEntrance = true
		}
	})
	if !sawSpinner || !sawEntrance {
		t.Fatalf("clear-down spinner seen %v, entrance seen %v", sawSpinner, sawEntrance)
	}
	if b.content.rows[0].id != "bedford" || b.phase != phaseSteady {
		t.Fatalf("after the clear-down: first %q, phase %v", b.content.rows[0].id, b.phase)
	}
}

func TestLastTrainClearsDownBeforeNoServices(t *testing.T) {
	b := newTestBoard(t, false)
	sawSpinner := false
	var messageAt time.Time
	run(t, b, "last-departs", 8*time.Second, func(now time.Time, _ bool, _ *frame.Frame) {
		switch {
		case b.mode == modeTrains && b.phase == phaseClearDown && b.last.spinner:
			sawSpinner = true
		case b.mode == modeNoServices && messageAt.IsZero():
			messageAt = now
		}
	})
	if !sawSpinner {
		t.Fatal("the last train left without a clear-down")
	}
	want := fixtures.Clock.Add(2*time.Second + clearDownTotal*time.Millisecond)
	if messageAt.Before(want) || messageAt.After(want.Add(tick)) {
		t.Fatalf("no-services message shown at %v, want %v", messageAt.Sub(fixtures.Clock), want.Sub(fixtures.Clock))
	}
}

func TestAlterationFlashesThenRedraws(t *testing.T) {
	b := newTestBoard(t, false)
	lit, dark := 0, 0
	run(t, b, "platform-alteration", 9*time.Second, func(time.Time, bool, *frame.Frame) {
		if b.mode != modeAlteration {
			return
		}
		if b.last.lit {
			lit++
		} else {
			dark++
		}
	})
	if lit != 150 || dark != 150 {
		t.Fatalf("alteration lit for %d ticks and dark for %d, want 150 each", lit, dark)
	}
	if b.mode != modeTrains || b.content.rows[0].id != "bedford" {
		t.Fatalf("after the alteration: mode %v, first %q", b.mode, b.content.rows[0].id)
	}
}

func TestWarningOutranksAlteration(t *testing.T) {
	b := newTestBoard(t, false)
	f := frame.New(testW, testH)
	steps := fixtures.Steps("platform-alteration")
	b.Update(steps[0])
	b.Tick(fixtures.Clock, f)
	b.Update(steps[1])
	b.Tick(fixtures.Clock.Add(tick), f)
	if b.mode != modeAlteration {
		t.Fatalf("mode %v, want alteration", b.mode)
	}
	warned := steps[1]
	warned.Notice = model.StandClear
	b.Update(warned)
	b.Tick(fixtures.Clock.Add(2*tick), f)
	if b.mode != modeWarning {
		t.Fatalf("mode %v, want warning", b.mode)
	}
}

func TestTripleLine(t *testing.T) {
	b := newTestBoard(t, false)
	run(t, b, "triple-line", 3*time.Second, nil)
	first := b.content.rows[0]
	if first.line1 != "Horsham, Littlehampton & Bognor" || first.line2 != "Regis" {
		t.Fatalf("wrapped as %q / %q", first.line1, first.line2)
	}
	if b.last.infoRow != 2 || b.last.third.on {
		t.Fatalf("info on row %d (want 2), third row shown %v (want false)", b.last.infoRow, b.last.third.on)
	}
}

func TestInfoPagesForDividingTrain(t *testing.T) {
	b := newTestBoard(t, false)
	c := b.derive(fixtures.Steps("dividing-service")[0])
	want := []page{
		{prefix: "Southern", text: " service. Formed of 8 coaches."},
		{prefix: "Front 4 coaches calling at:", text: " Gatwick Airport, HORSHAM."},
		{prefix: "Rear 4 coaches calling at:", text: " Gatwick Airport, Horsham, LITTLEHAMPTON."},
	}
	if len(c.pages) != len(want) {
		t.Fatalf("pages = %+v", c.pages)
	}
	for i := range want {
		if c.pages[i] != want[i] {
			t.Errorf("page %d = %+v, want %+v", i, c.pages[i], want[i])
		}
	}
}

func TestTerminatingTrainHoldsArrivalInfo(t *testing.T) {
	b := newTestBoard(t, false)
	c := b.derive(fixtures.Steps("terminating")[0])
	if got := c.rows[0].line1; got != "TERMINATES" {
		t.Errorf("destination = %q, want TERMINATES", got)
	}
	want := page{text: "This is the 18:40 from Brighton.", hold: true}
	if len(c.pages) != 1 || c.pages[0] != want {
		t.Fatalf("pages = %+v, want [%+v]", c.pages, want)
	}
	v := fixtures.Steps("terminating")[0]
	v.Services[0].Origins[0].Departs = nil
	want.text = "This is the service from Brighton."
	if c := b.derive(v); c.pages[0] != want {
		t.Fatalf("without a departure time: pages = %+v, want [%+v]", c.pages, want)
	}
	run(t, b, "terminating", 20*time.Second, func(now time.Time, _ bool, _ *frame.Frame) {
		if now.Sub(fixtures.Clock) < 3*time.Second {
			return
		}
		if info := b.last.info; !info.on || info.x != 0 || info.dy != 0 || info.prefix != "" {
			t.Fatalf("at %v info = %+v, want held at the left edge", now.Sub(fixtures.Clock), info)
		}
	})
}

func TestReplacementBus(t *testing.T) {
	b := newTestBoard(t, false)
	v := fixtures.Steps("single-departure")[0]
	v.Services[0].Bus = true
	c := b.derive(v)
	if r := c.rows[0]; r.std != "BUS" || r.etd != "1943" {
		t.Errorf("std, etd = %q, %q, want BUS, 1943", r.std, r.etd)
	}
	want := []page{{prefix: "A replacement bus will be calling at:", text: " Clapham Junction, LONDON VICTORIA."}}
	if len(c.pages) != len(want) || c.pages[0] != want[0] {
		t.Fatalf("pages = %+v, want %+v", c.pages, want)
	}

	v = fixtures.Steps("delayed")[0]
	v.Services[0].Bus = true
	c = b.derive(v)
	want = append([]page{{text: "This is due to a speed restriction over defective track."}}, want...)
	if len(c.pages) != len(want) || c.pages[0] != want[0] || c.pages[1] != want[1] {
		t.Fatalf("pages = %+v, want %+v", c.pages, want)
	}
}

func TestWarningReplacesTrainsAndClearsDownToThem(t *testing.T) {
	b := newTestBoard(t, false)
	f := frame.New(testW, testH)
	v := fixtures.Steps("single-departure")[0]
	b.Update(v)
	start := fixtures.Clock
	for now := start; now.Before(start.Add(5 * time.Second)); now = now.Add(tick) {
		b.Tick(now, f)
	}
	warned := v
	warned.Notice = model.StandClear
	b.Update(warned)
	warnedAt := start.Add(5 * time.Second)
	b.Tick(warnedAt, f)
	if b.mode != modeWarning {
		t.Fatalf("mode %v as the warning arrives, want the warning at once", b.mode)
	}

	b.Update(v)
	clearedAt := warnedAt.Add(5 * time.Second)
	sawSpinner := false
	for now := clearedAt; now.Before(clearedAt.Add(clearDownTotal * time.Millisecond)); now = now.Add(tick) {
		b.Tick(now, f)
		if b.mode != modeTrains || b.phase != phaseClearDown {
			t.Fatalf("at %v mode %v phase %v, want the warning clearing down", now.Sub(clearedAt), b.mode, b.phase)
		}
		if b.last.first.on && b.last.first.centred != "PLEASE STAND CLEAR" {
			t.Fatalf("wiping %q, want the warning's first line", b.last.first.centred)
		}
		sawSpinner = sawSpinner || b.last.spinner
	}
	b.Tick(clearedAt.Add(clearDownTotal*time.Millisecond), f)
	if !sawSpinner || b.mode != modeTrains || b.phase != phaseSlideIn {
		t.Fatalf("spinner shown %v, then mode %v phase %v; want the spinner and then the trains sliding in", sawSpinner, b.mode, b.phase)
	}
}

// warnWithNoServices shows a warning with no trains due, then clears it, and returns the board, its frame and
// when the warning cleared.
func warnWithNoServices(t *testing.T, cfg Config) (*Board, *frame.Frame, time.Time) {
	t.Helper()
	cfg.Width, cfg.Height = testW, testH
	b := New(cfg)
	f := frame.New(testW, testH)
	empty := fixtures.Steps("no-departures")[0]
	warned := empty
	warned.Notice = model.StandClear
	b.Update(warned)
	b.Tick(fixtures.Clock, f)
	if b.mode != modeWarning {
		t.Fatalf("mode %v, want the warning", b.mode)
	}
	b.Update(empty)
	return b, f, fixtures.Clock.Add(5 * time.Second)
}

func TestWarningGivesWayToNoServicesAtOnce(t *testing.T) {
	b, f, clearedAt := warnWithNoServices(t, Config{})
	b.Tick(clearedAt, f)
	if b.mode != modeNoServices {
		t.Fatalf("mode %v phase %v as the warning clears, want the no-services message at once", b.mode, b.phase)
	}
}

func TestWarningClearsDownToNoServices(t *testing.T) {
	b, f, clearedAt := warnWithNoServices(t, Config{ClearDownWarningToCIS: true})
	empty := fixtures.Steps("no-departures")[0]
	end := clearedAt.Add(clearDownTotal * time.Millisecond)
	sawSpinner := false
	for now := clearedAt; now.Before(end); now = now.Add(tick) {
		// The feed sends the same empty board again partway through the wipe.
		if now.Equal(clearedAt.Add(time.Second)) {
			b.Update(empty)
		}
		b.Tick(now, f)
		if b.mode != modeTrains || b.phase != phaseClearDown {
			t.Fatalf("at %v mode %v phase %v, want the warning clearing down", now.Sub(clearedAt), b.mode, b.phase)
		}
		if b.last.first.on && b.last.first.centred != "PLEASE STAND CLEAR" {
			t.Fatalf("wiping %q, want the warning's first line", b.last.first.centred)
		}
		sawSpinner = sawSpinner || b.last.spinner
	}
	if !sawSpinner {
		t.Fatal("the warning cleared without the pinwheel")
	}
	b.Tick(end, f)
	if b.mode != modeNoServices {
		t.Fatalf("mode %v phase %v after the wipe, want the no-services message at once", b.mode, b.phase)
	}
}

func TestWorldlineSingleCallingPointSaysOnly(t *testing.T) {
	v := fixtures.Steps("single-departure")[0]
	v.Services[0].CallPoints = v.Services[0].CallPoints[1:]
	c := newTestBoard(t, true).derive(v)
	want := "Calling at London Victoria only. A Southern service which has 8 coaches."
	if len(c.pages) != 1 || c.pages[0].text != want {
		t.Fatalf("pages = %+v, want %q", c.pages, want)
	}
	c = newTestBoard(t, false).derive(v)
	if got := c.pages[len(c.pages)-1].text; got != " LONDON VICTORIA." {
		t.Fatalf("standard board calling text = %q, want without \"only\"", got)
	}
}

// A train that leaves its front coaches at a calling point runs on with the rear ones, so the pages run from the
// front of the train to the rear, and the coaches left behind call nowhere further.
func TestInfoPagesForCoachesLeftBehind(t *testing.T) {
	b := newTestBoard(t, false)
	view := fixtures.Steps("dividing-service")[0]
	s := &view.Services[0]
	s.CallPoints[0].Divides, s.CallPoints[1].Divides = []model.Portion{{Length: 4, Position: "front"}}, nil

	pages := b.derive(view).pages
	want := []page{
		{prefix: "Front 4 coaches calling at:", text: " GATWICK AIRPORT."},
		{prefix: "Rear 4 coaches calling at:", text: " Gatwick Airport, HORSHAM."},
	}
	if len(pages) != 3 || pages[1] != want[0] || pages[2] != want[1] {
		t.Fatalf("pages = %+v, want the last two to be %+v", pages, want)
	}
}

func TestWorldlineSplitNamesTwoDestinations(t *testing.T) {
	c := newTestBoard(t, true).derive(fixtures.Steps("three-way-split")[0])
	first := c.rows[0]
	if first.line1 != "HORSHAM" || first.line2Lead != "and" || first.line2 != "LITTLEHAMPTON" {
		t.Errorf("destination = %q / %q %q, want HORSHAM / and LITTLEHAMPTON", first.line1, first.line2Lead, first.line2)
	}
	if len(c.pages) != 1 || strings.Contains(c.pages[0].text, "Bognor") || !strings.Contains(c.pages[0].text, "Littlehampton") {
		t.Errorf("info = %+v, want the first two portions' calling points only", c.pages)
	}
}

// The train leaves its rear coaches at Gatwick Airport for Bognor Regis, and then the rear of what's left at
// Horsham for Littlehampton.
func dividingTwiceFromTheRear() model.View {
	view := fixtures.Steps("three-way-split")[0]
	s := &view.Services[0]
	gatwick, horsham := &s.CallPoints[0], &s.CallPoints[1]
	littlehampton, bognor := horsham.Divides[0], horsham.Divides[1]
	littlehampton.Position, bognor.Position = "rear", "rear"
	gatwick.Divides, horsham.Divides = []model.Portion{bognor}, []model.Portion{littlehampton}
	horsham.Length = 3
	return view
}

func TestInfoPagesForATrainThatDividesTwiceFromTheRear(t *testing.T) {
	pages := newTestBoard(t, false).derive(dividingTwiceFromTheRear()).pages
	want := []page{
		{prefix: "Front 3 coaches calling at:", text: " Gatwick Airport, HORSHAM."},
		{prefix: "Middle 4 coaches calling at:", text: " Gatwick Airport, Horsham, LITTLEHAMPTON."},
		{prefix: "Rear 2 coaches calling at:", text: " Gatwick Airport, Horsham, BOGNOR REGIS."},
	}
	if len(pages) != 4 || !slices.Equal(pages[1:], want) {
		t.Fatalf("pages = %+v, want the last three to be %+v", pages, want)
	}
}

func TestWorldlineSplitDescribesTheDestinationsThatItNames(t *testing.T) {
	for _, tt := range []struct {
		name          string
		destinations  []string
		line1, line2  string
		shown, hidden string
	}{
		{"the middle portion is named", []string{"Horsham", "Littlehampton", "Bognor Regis"}, "HORSHAM", "LITTLEHAMPTON", "Middle 4 coaches", "Rear"},
		{"the rear portion is named", []string{"Horsham", "Bognor Regis", "Littlehampton"}, "HORSHAM", "BOGNOR REGIS", "Rear 2 coaches", "Middle"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			view := dividingTwiceFromTheRear()
			s := &view.Services[0]
			s.Destinations = nil
			for _, name := range tt.destinations {
				s.Destinations = append(s.Destinations, model.Location{Name: name})
			}
			c := newTestBoard(t, true).derive(view)
			if c.rows[0].line1 != tt.line1 || c.rows[0].line2 != tt.line2 {
				t.Errorf("destination = %q / %q, want %q / %q", c.rows[0].line1, c.rows[0].line2, tt.line1, tt.line2)
			}
			text := c.pages[0].text
			if !strings.Contains(text, "Front 3 coaches") || !strings.Contains(text, tt.shown) || strings.Contains(text, tt.hidden) {
				t.Errorf("info = %q, want the front portion and %s only", text, tt.shown)
			}
		})
	}
}

func TestWorldlineSplitAlwaysNamesWhereTheTrainItselfGoes(t *testing.T) {
	view := dividingTwiceFromTheRear()
	s := &view.Services[0]
	s.CallPoints[0].Divides[0].Position, s.CallPoints[1].Divides[0].Position = "front", "front"
	s.Destinations = []model.Location{{Name: "Bognor Regis"}, {Name: "Littlehampton"}, {Name: "Horsham"}}
	c := newTestBoard(t, true).derive(view)
	if first := c.rows[0]; first.line1 != "BOGNOR REGIS" || first.line2 != "HORSHAM" {
		t.Errorf("destination = %q / %q, want BOGNOR REGIS / HORSHAM", first.line1, first.line2)
	}
	if text := c.pages[0].text; !strings.Contains(text, "Front 2 coaches") || !strings.Contains(text, "Rear 3 coaches") || strings.Contains(text, "Middle") {
		t.Errorf("info = %q, want the front and rear portions only", text)
	}
}

// Coaches that go no further have no destination, so they can't displace a portion whose destination is named.
func TestWorldlineSplitKeepsTheNamedPortionsWhenCoachesAreLeftBehind(t *testing.T) {
	view := fixtures.Steps("dividing-service")[0]
	s := &view.Services[0]
	s.CallPoints[0].Divides = []model.Portion{{Length: 2, Position: "front"}}
	text := newTestBoard(t, true).derive(view).pages[0].text
	if !strings.Contains(text, "Horsham.") || !strings.Contains(text, "Littlehampton.") || strings.Contains(text, "Front") {
		t.Fatalf("info = %q, want the portions for Horsham and Littlehampton only", text)
	}
}

func TestReasonsEndWithAFullStop(t *testing.T) {
	const reason = "This is due to a fault on this train"
	for _, tt := range []struct {
		name      string
		worldline bool
		change    func(*model.Service)
	}{
		{"a train", false, func(*model.Service) {}},
		{"a replacement bus", false, func(s *model.Service) { s.Bus = true }},
		{"a terminating train", false, func(s *model.Service) { s.TerminatesHere = true }},
		{"the Worldline variant", true, func(*model.Service) {}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			view := fixtures.Steps("single-departure")[0]
			s := &view.Services[0]
			s.Cancelled, s.CancelReason = true, reason
			tt.change(s)
			if got := newTestBoard(t, tt.worldline).derive(view).pages[0].text; !strings.HasSuffix(got, reason+".") {
				t.Fatalf("info = %q, want it to end with the reason and a full stop", got)
			}
		})
	}
}

func TestWorldlineInfoNamesTheOperatorWithTheRightArticle(t *testing.T) {
	for _, tt := range []struct {
		toc    string
		length int
		want   string
	}{
		{"Elizabeth line", 9, "An Elizabeth line service which has 9 coaches."},
		{"Elizabeth line", 0, "An Elizabeth line service."},
		{"Southern", 8, "A Southern service which has 8 coaches."},
		{"", 8, "A service which has 8 coaches."},
	} {
		s := &model.Service{TOC: tt.toc, Length: tt.length, TerminatesHere: true, Origins: []model.Location{{Name: "Brighton"}}}
		if got, want := worldlineInfo(s), board.OperatorService(tt.toc)+". This is the service from Brighton."; got != want {
			t.Errorf("terminating: got %q, want %q", got, want)
		}
		s = &fixtures.Steps("single-departure")[0].Services[0]
		s.TOC, s.Length = tt.toc, tt.length
		if got := worldlineInfo(s); !strings.HasSuffix(got, ". "+tt.want) {
			t.Errorf("got %q, want it to end with %q", got, tt.want)
		}
	}
}

// Command board shows live departures for one station, or a built-in example,
// on the LED matrix or an SSD1322 OLED, or on a desktop window or PNG files for debugging.
//
// Settings come from a TOML config file, BOARD_* environment variables and
// flags, each overriding the last; see config.go.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/fixtures"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/formats"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/live"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/matrix"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/matrix/pngdisplay"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/setupdisplay"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/ssd1322"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/testpattern"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/version"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/windowdisplay"
)

func main() {
	// The manager signals the board when it asks for a test pattern. SIGUSR1 ends a process that doesn't handle it, so
	// the handler goes in before anything slow can delay it.
	testSignals := make(chan os.Signal, 1)
	signal.Notify(testSignals, syscall.SIGUSR1)
	fs := flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	configPath := addFlags(fs)
	schema := fs.Bool("config-schema", false, "print the configuration schema as JSON and exit")
	check := fs.Bool("check-config", false, "validate the configuration without opening the display")
	setupStatus := fs.String("setup-status", "", "network status JSON for the unconfigured board's setup display")
	showVersion := fs.Bool("version", false, "print the version and exit")
	fs.Parse(os.Args[1:])
	if *showVersion {
		fmt.Println(version.String())
		return
	}
	if *schema {
		json.NewEncoder(os.Stdout).Encode(describeConfig(fs))
		return
	}

	v, err := configure(fs, *configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cfg, err := load(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := validateConfig(cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	setup := cfg.CRS == "" && cfg.Fixture == "" && *setupStatus != ""
	var fixture []model.View
	if cfg.Fixture != "" {
		if fixture = fixtures.Steps(cfg.Fixture); fixture == nil {
			fmt.Fprintf(os.Stderr, "unknown fixture %q; want one of %s\n", cfg.Fixture, strings.Join(fixtures.Names, ", "))
			os.Exit(2)
		}
	} else if cfg.CRS == "" && !setup && !*check {
		fmt.Fprintln(os.Stderr, "crs is required unless fixture is set: set it in the config file, BOARD_CRS, or -crs")
		fs.Usage()
		os.Exit(2)
	}

	level := slog.LevelInfo
	if cfg.Verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if file := v.ConfigFileUsed(); file != "" {
		logger.Info("using config file", "path", file)
	}
	logger.Debug("effective settings", "config", settings(v))

	zone, err := time.LoadLocation("Europe/London")
	if err != nil {
		logger.Error("load time zone", "err", err)
		os.Exit(1)
	}

	colour, err := board.ParseColour(cfg.Colour)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		os.Exit(2)
	}
	rowPrefix, err := board.ParseRowPrefix(cfg.RowPrefix)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		os.Exit(2)
	}
	ordinalFormat, err := board.ParseOrdinalFormat(cfg.OrdinalFormat)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if !slices.Contains(displays, cfg.Display) {
		fmt.Fprintf(os.Stderr, "unknown display %q; want %s\n", cfg.Display, displayList)
		fs.Usage()
		os.Exit(2)
	}
	if *check {
		return
	}
	opts := &cfg.LED.Options
	panelW, panelH := opts.Cols, opts.Rows
	width, height := opts.Cols*opts.Chain, opts.Rows*opts.Parallel
	if cfg.Display == "ssd1322" {
		panelW, panelH, width, height = ssd1322.Width, ssd1322.Height, ssd1322.Width, ssd1322.Height
	}
	b, err := formats.New(cfg.Board, formats.Config{
		Width: width, Height: height,
		Zone: zone, Colour: colour, Worldline: cfg.Worldline, PageDestinations: cfg.PageDestinations, ReserveETDColumn: cfg.ReserveETDColumn, ClearDownWarningToCIS: cfg.ClearDownWarningToCIS, ScrollSpeed: cfg.ScrollSpeed, RowPrefix: rowPrefix,
		OrdinalFormat: ordinalFormat, LoadingBrightness: cfg.LoadingBrightness, ClockStyle: cfg.ClockStyle, ServiceCount: cfg.ServiceCount, WarningPlatform: cfg.WarningPlatform,
		FormationCount:         cfg.FormationCount,
		CoachLetterTOCs:        cfg.CoachLetterTOCs,
		FormationIcons:         cfg.FormationIcons,
		SmallScrollingText:     cfg.SmallScrollingText,
		AmpersandCallingPoints: cfg.AmpersandCallingPoints,
		CompactLowerRow:        &cfg.CompactLowerRow, PlatformBox: cfg.PlatformBox, Platforms: cfg.Platforms, AlignPlatformRows: &cfg.AlignPlatformRows,
		ServiceSeparator: &cfg.ServiceSeparator,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fs.Usage()
		os.Exit(2)
	}
	if setup {
		b = &setupdisplay.Board{Path: *setupStatus, Colour: colour}
	} else if *setupStatus != "" && cfg.Fixture == "" {
		b = &setupdisplay.Offline{Board: b, Setup: setupdisplay.Board{Path: *setupStatus, Colour: colour, Lost: true}}
	}
	if cfg.Display == "ssd1322" {
		cfg.OLED.RefreshHz = b.RefreshHz()
		logger.Info("display timing", "refresh_hz", cfg.OLED.RefreshHz)
	} else {
		if !v.IsSet("led.limit_refresh") {
			opts.LimitRefreshRateHz = b.RefreshHz()
		}
		if !v.IsSet("led.pwm_bits") {
			opts.PWMBits = matrix.PWMBitsFor(opts.LimitRefreshRateHz)
		}
		logger.Info("panel timing", "refresh_hz", opts.LimitRefreshRateHz, "pwm_bits", opts.PWMBits)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a := app{
		board: b,
		setup: setup,
		live: live.Config{
			BaseURL:         cfg.URL,
			CRS:             cfg.CRS,
			Platforms:       cfg.Platforms,
			ShowUnconfirmed: cfg.ShowUnconfirmedPlatforms,
			HideTerminating: cfg.HideTerminating,
			LegacyTOCNames:  cfg.LegacyTOCNames,
			MaxServices:     board.ServiceLimit(b),
			Logger:          logger,
		},
		fixture:    fixture,
		fps:        cfg.FPS,
		brightness: make(chan int, 1),
		tests:      make(chan testpattern.Request, 1),
		panelW:     panelW,
		panelH:     panelH,
		logger:     logger,
	}
	if v.ConfigFileUsed() != "" {
		watch(v, logger, a.setBrightness)
	}
	if *setupStatus != "" {
		// A restart in the middle of setup leaves a request waiting, which shows from the first frame.
		path := testpattern.Path(*setupStatus)
		a.setTest(testpattern.Read(path))
		go a.readTests(ctx, path, testSignals)
	}

	// The window library must run on the main goroutine, so the window
	// display drives the app rather than the other way round.
	if cfg.Display == "window" {
		err := windowdisplay.Run(windowdisplay.Options{
			Width:  width,
			Height: height,
			Scale:  cfg.Scale,
		}, func(d frame.Display) { a.run(ctx, d) })
		if err != nil {
			logger.Error("open window", "err", err)
			os.Exit(1)
		}
		return
	}

	display, err := openDisplay(cfg, width, height)
	if err != nil {
		logger.Error("open display", "err", err)
		os.Exit(1)
	}
	defer display.Close()
	a.run(ctx, display)
}

// openDisplay opens the display that the display setting names, other than the window.
func openDisplay(cfg config, width, height int) (frame.Display, error) {
	switch cfg.Display {
	case "matrix":
		return matrix.Open(&cfg.LED.Options)
	case "ssd1322":
		return ssd1322.Open(&cfg.OLED)
	case "png":
		return pngdisplay.New(pngdisplay.Options{
			Dir:    cfg.PNGDir,
			Scale:  cfg.Scale,
			Width:  width,
			Height: height,
		})
	default:
		return nil, fmt.Errorf("unknown display %q; want %s", cfg.Display, displayList)
	}
}

type app struct {
	board board.Board
	setup bool
	live  live.Config
	// fixture, when set, is shown in place of the live feed.
	fixture []model.View
	fps     int
	// brightness carries a changed led.brightness to the loop, which applies
	// it between frames. Only the latest value matters, so a newer one
	// replaces an unread one.
	brightness chan int
	// tests carries the latest test pattern request to the loop, which shows it in place of the board.
	tests          chan testpattern.Request
	panelW, panelH int
	wake           chan struct{}
	logger         *slog.Logger
}

func (a app) setBrightness(percent int) {
	select {
	case <-a.brightness:
	default:
	}
	a.brightness <- percent
}

// readTests hands the loop the request in the file each time the manager signals.
func (a app) readTests(ctx context.Context, path string, signals <-chan os.Signal) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-signals:
			a.setTest(testpattern.Read(path))
		}
	}
}

func (a app) setTest(r testpattern.Request) {
	select {
	case <-a.tests:
	default:
	}
	a.tests <- r
}

// run shows live departures on display until ctx is done or the display
// stops accepting frames, and then blanks it.
func (a app) run(ctx context.Context, display frame.Display) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a.wake = make(chan struct{}, 1)

	a.board.Update(model.View{})

	if a.fixture != nil {
		go playFixture(ctx, a.fixture, fixtureStep, fixtureRepeat, a.update)
	} else if !a.setup {
		go live.Run(ctx, a.live, a.update)
	}

	a.loop(ctx, display, a.board)

	w, h := display.Size()
	display.Swap(frame.New(w, h))
}

func (a app) update(v model.View) {
	a.board.Update(v)
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// loop redraws once per display refresh, or at the tick rate on a display
// without one, and only uploads a frame when the board changed, so an idle
// board costs almost nothing. Pacing on the refresh matters on the panel: a
// timer that beats against the refresh shows some frames for one refresh and
// others for two, which reads as jitter in scrolling text.
func (a app) loop(ctx context.Context, display frame.Display, b board.Board) {
	w, h := display.Size()
	f := frame.New(w, h)
	// A test pattern has a frame of its own, so f keeps the board's picture, and the board's record of what it
	// drew there stays true, for when the pattern ends.
	var test testpattern.Request
	var pattern *frame.Frame
	showingTest := false

	vsync, _ := display.(frame.VSyncer)
	deadlines, _ := b.(board.NextTicker)
	idle := time.NewTimer(time.Hour)
	idle.Stop()
	defer idle.Stop()
	var nextTick time.Time
	var ticker *time.Ticker
	if vsync == nil {
		ticker = time.NewTicker(time.Second / time.Duration(a.fps))
		defer ticker.Stop()
	}

	for {
		forceSwap := false
		if !nextTick.IsZero() && a.wake != nil {
			idle.Reset(time.Until(nextTick))
			select {
			case <-ctx.Done():
				return
			case <-a.wake:
			case percent := <-a.brightness:
				forceSwap = a.dim(display, percent)
			case test = <-a.tests:
				forceSwap = true
			case <-idle.C:
			}
			idle.Stop()
		}
		select {
		case test = <-a.tests:
			forceSwap = true
		default:
		}
		if ticker != nil {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		} else if ctx.Err() != nil {
			return
		}

		now := time.Now()
		shown, changed := f, false
		if test.Showing(now) {
			if pattern == nil {
				pattern = frame.New(w, h)
			}
			if forceSwap || !showingTest {
				testpattern.Draw(pattern, test.Pattern, a.panelW, a.panelH)
				changed = true
			}
			shown, showingTest, nextTick = pattern, true, test.Until
		} else {
			changed = b.Tick(now, f) || forceSwap || showingTest
			showingTest = false
			nextTick = time.Time{}
			if deadlines != nil {
				nextTick = deadlines.NextTick(now)
				if !nextTick.IsZero() {
					// Calendar boundaries may lack a monotonic reading. Preserve
					// this tick's clock so a wall-clock correction cannot extend the wait.
					nextTick = now.Add(nextTick.Sub(now))
				}
			}
		}
		select {
		case percent := <-a.brightness:
			changed = a.dim(display, percent) || changed
		default:
		}

		var err error
		switch {
		case changed:
			err = display.Swap(shown)
		case vsync != nil && (nextTick.IsZero() || a.wake == nil):
			err = vsync.WaitVSync()
		}
		if err != nil {
			if !errors.Is(err, windowdisplay.ErrClosed) {
				a.logger.Error("present frame", "err", err)
			}
			return
		}
	}
}

// dim applies a new brightness and reports whether the display needs
// redrawing to show it.
func (a app) dim(display frame.Display, percent int) bool {
	dimmer, ok := display.(frame.Dimmer)
	if !ok {
		a.logger.Warn("this display has no brightness control", "led.brightness", percent)
		return false
	}
	if err := dimmer.SetBrightness(percent); err != nil {
		a.logger.Error("set brightness", "err", err)
		return false
	}
	a.logger.Info("brightness changed", "percent", percent)
	return true
}

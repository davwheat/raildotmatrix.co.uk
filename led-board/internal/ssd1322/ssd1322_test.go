package ssd1322

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

var (
	_ frame.Display = (*display)(nil)
	_ frame.VSyncer = (*display)(nil)
	_ frame.Dimmer  = (*display)(nil)
)

// packet is one command with its arguments, or, for the RAM write command, its pixels.
type packet struct {
	command byte
	data    []byte
}

type fakeBus struct {
	t         *testing.T
	data      bool
	packets   []packet
	transfers []int
	events    []string
	fail      error
}

func (b *fakeBus) SetDC(data bool) error {
	b.data = data
	return b.fail
}

func (b *fakeBus) SetReset(high bool) error {
	if high {
		b.events = append(b.events, "reset high")
	} else {
		b.events = append(b.events, "reset low")
	}
	return b.fail
}

func (b *fakeBus) Write(p []byte) error {
	b.t.Helper()
	b.transfers = append(b.transfers, len(p))
	if !b.data {
		if len(p) != 1 {
			b.t.Errorf("%d bytes sent with D/C low; want one command byte", len(p))
		}
		b.packets = append(b.packets, packet{command: p[0]})
	} else {
		last := &b.packets[len(b.packets)-1]
		last.data = append(last.data, p...)
	}
	return b.fail
}

func (b *fakeBus) Close() error {
	b.events = append(b.events, "close")
	return nil
}

func (b *fakeBus) clear() { b.packets, b.transfers, b.events = nil, nil, nil }

func testOptions() *Options {
	o := Default()
	o.RefreshHz = 1000
	return o
}

func open(t *testing.T, o *Options) (*display, *fakeBus) {
	t.Helper()
	b := &fakeBus{t: t}
	d, err := start(b, o, func(d time.Duration) { b.events = append(b.events, d.String()) })
	if err != nil {
		t.Fatal(err)
	}
	return d, b
}

func checkPackets(t *testing.T, got, want []packet) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d commands, want %d: %x", len(got), len(want), got)
	}
	for i := range want {
		if got[i].command != want[i].command || !bytes.Equal(got[i].data, want[i].data) {
			t.Errorf("command %d = %02x % x, want %02x % x", i, got[i].command, got[i].data, want[i].command, want[i].data)
		}
	}
}

func TestStartResetsConfiguresAndClearsBeforeLighting(t *testing.T) {
	_, b := open(t, testOptions())
	if want := []string{"reset low", "100ms", "reset high", "100ms"}; !slices.Equal(b.events, want) {
		t.Errorf("events = %v, want %v", b.events, want)
	}
	checkPackets(t, b.packets, []packet{
		{0xFD, []byte{0x12}},
		{0xAE, nil},
		{0xB3, []byte{0x91}},
		{0xCA, []byte{0x3F}},
		{0xA2, []byte{0x00}},
		{0xA1, []byte{0x00}},
		{0xA0, []byte{0x14, 0x11}},
		{0xAB, []byte{0x01}},
		{0xB4, []byte{0xA0, 0xFD}},
		{0xC7, []byte{0x0F}},
		{0xB8, []byte{1, 2, 3, 6, 9, 13, 18, 24, 31, 41, 51, 63, 78, 94, 112}},
		{0x00, nil},
		{0xB1, []byte{0xE2}},
		{0xD1, []byte{0xA2, 0x20}},
		{0xBB, []byte{0x1F}},
		{0xB6, []byte{0x08}},
		{0xBE, []byte{0x07}},
		{0xA6, nil},
		{0xA9, nil},
		{0xC1, []byte{0x99}},
		{0x15, []byte{0x1C, 0x5B}},
		{0x75, []byte{0x00, 0x3F}},
		{0x5C, make([]byte, 8192)},
		{0xAF, nil},
	})
}

func TestOrientationAndOffset(t *testing.T) {
	for _, tc := range []struct {
		name           string
		rotate, mirror bool
		offset         int
		remap          byte
		columns        []byte
	}{
		{"default", false, false, 28, 0x14, []byte{0x1C, 0x5B}},
		{"rotated", true, false, 28, 0x06, []byte{0x1C, 0x5B}},
		{"mirrored with an offset of 24", false, true, 24, 0x16, []byte{0x18, 0x57}},
		{"rotated, mirrored with an offset of 24", true, true, 24, 0x04, []byte{0x20, 0x5F}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := testOptions()
			o.Rotate, o.Mirror, o.ColumnOffset = tc.rotate, tc.mirror, tc.offset
			_, b := open(t, o)
			for _, p := range b.packets {
				if p.command == 0xA0 && !bytes.Equal(p.data, []byte{tc.remap, 0x11}) {
					t.Errorf("remap = % x, want %02x 11", p.data, tc.remap)
				}
				if p.command == 0x15 && !bytes.Equal(p.data, tc.columns) {
					t.Errorf("columns = % x, want % x", p.data, tc.columns)
				}
			}
		})
	}
}

func TestSwapPacksTheLeftPixelIntoTheHighNibble(t *testing.T) {
	d, b := open(t, testOptions())
	b.clear()
	f := frame.New(Width, Height)
	f.Set(0, 0, board.Amber)
	f.Set(3, 0, board.Scale(board.Amber, 1, 2))
	f.Set(255, 0, board.White)
	if err := d.Swap(f); err != nil {
		t.Fatal(err)
	}
	row := make([]byte, 128)
	row[0], row[1], row[127] = 0xF0, 0x08, 0x0F
	checkPackets(t, b.packets, []packet{
		{0x15, []byte{0x1C, 0x5B}},
		{0x75, []byte{0, 0}},
		{0x5C, row},
	})
}

func TestSwapSendsOnlyChangedRows(t *testing.T) {
	d, b := open(t, testOptions())
	f := frame.New(Width, Height)
	f.FillRect(0, 8, Width, 3, board.Amber)
	f.Set(9, 63, board.Amber)
	b.clear()
	if err := d.Swap(f); err != nil {
		t.Fatal(err)
	}
	var rows [][]byte
	var sizes []int
	for _, p := range b.packets {
		if p.command == 0x75 {
			rows = append(rows, p.data)
		}
		if p.command == 0x5C {
			sizes = append(sizes, len(p.data))
		}
	}
	if len(rows) != 2 || !bytes.Equal(rows[0], []byte{8, 10}) || !bytes.Equal(rows[1], []byte{63, 63}) || !slices.Equal(sizes, []int{384, 128}) {
		t.Errorf("rows = %v with %v bytes", rows, sizes)
	}
	b.clear()
	if err := d.Swap(f); err != nil {
		t.Fatal(err)
	}
	if len(b.packets) != 0 {
		t.Errorf("an unchanged frame sent %x", b.packets)
	}
}

func TestLongWritesAreSplit(t *testing.T) {
	d, b := open(t, testOptions())
	f := frame.New(Width, Height)
	f.FillRect(0, 0, Width, Height, board.White)
	b.clear()
	if err := d.Swap(f); err != nil {
		t.Fatal(err)
	}
	if want := []int{1, 2, 1, 2, 1, 4096, 4096}; !slices.Equal(b.transfers, want) {
		t.Errorf("transfers = %v, want %v", b.transfers, want)
	}
	if last := b.packets[len(b.packets)-1]; !bytes.Equal(last.data, bytes.Repeat([]byte{0xFF}, 8192)) {
		t.Error("a white frame must light every pixel fully")
	}
}

func TestGrey(t *testing.T) {
	for c, want := range map[frame.RGB]byte{
		frame.Black: 0, board.Amber: 15, board.White: 15, {R: 255, G: 255, B: 255}: 15, {R: 255}: 15, {B: 255}: 15,
		board.Scale(board.Amber, 1, 2): 8, board.Scale(board.White, 1, 2): 8, board.Scale(board.Amber, 1, 30): 1, {R: 1}: 1,
	} {
		if got := grey(c.R, c.G, c.B); got != want {
			t.Errorf("grey(%v) = %d, want %d", c, got, want)
		}
	}
	for _, colour := range []frame.RGB{board.Amber, board.White} {
		previous := byte(0)
		for level := range 31 {
			c := board.Scale(colour, level, 30)
			got := grey(c.R, c.G, c.B)
			if got < previous || level > 0 && got == 0 {
				t.Errorf("fade level %d of %v is grey %d after %d", level, colour, got, previous)
			}
			previous = got
		}
	}
}

func TestPulseWidthsStrictlyIncrease(t *testing.T) {
	for i := 1; i < len(pulseWidths); i++ {
		if pulseWidths[i] <= pulseWidths[i-1] {
			t.Errorf("the controller needs increasing pulse widths: %v", pulseWidths)
		}
	}
}

func TestSetBrightness(t *testing.T) {
	d, b := open(t, testOptions())
	for percent, want := range map[int]byte{1: 3, 50: 128, 60: 153, 100: 255} {
		b.clear()
		if err := d.SetBrightness(percent); err != nil {
			t.Fatal(err)
		}
		checkPackets(t, b.packets, []packet{{0xC1, []byte{want}}})
	}
	b.clear()
	for _, percent := range []int{0, 101} {
		if d.SetBrightness(percent) == nil {
			t.Errorf("brightness %d accepted", percent)
		}
	}
	if len(b.packets) != 0 {
		t.Error("an invalid brightness reached the display")
	}
}

func TestCloseTurnsTheDisplayOffOnce(t *testing.T) {
	d, b := open(t, testOptions())
	b.clear()
	for range 2 {
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}
	checkPackets(t, b.packets, []packet{{0xAE, nil}})
	if !slices.Equal(b.events, []string{"close"}) {
		t.Errorf("events = %v", b.events)
	}
}

func TestSwapAndWaitVSyncKeepToTheRefreshRate(t *testing.T) {
	o := testOptions()
	o.RefreshHz = 100
	d, _ := open(t, o)
	f := frame.New(Width, Height)
	started := time.Now()
	for i := range 10 {
		f.Set(i, 0, board.Amber)
		var err error
		if i%2 == 0 {
			err = d.Swap(f)
		} else {
			err = d.WaitVSync()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(started); took < 80*time.Millisecond {
		t.Errorf("ten refreshes at 100 Hz took %v", took)
	}
}

func TestErrors(t *testing.T) {
	d, b := open(t, testOptions())
	if d.Swap(frame.New(128, 64)) == nil {
		t.Error("a frame of the wrong size was accepted")
	}
	b.fail = errors.New("bus fault")
	f := frame.New(Width, Height)
	f.Set(0, 0, board.Amber)
	if err := d.Swap(f); !errors.Is(err, b.fail) {
		t.Errorf("Swap = %v", err)
	}
	failing := &fakeBus{t: t, fail: b.fail}
	if _, err := start(failing, testOptions(), func(time.Duration) {}); !errors.Is(err, b.fail) {
		t.Errorf("start = %v", err)
	}
	if failing.events[len(failing.events)-1] != "close" {
		t.Error("a failed start must release the bus")
	}
}

func TestValidate(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Options){
		"clock too fast":     func(o *Options) { o.SPIClockMHz = 11 },
		"clock stopped":      func(o *Options) { o.SPIClockMHz = 0 },
		"no device":          func(o *Options) { o.SPIDevice = "" },
		"no such pin":        func(o *Options) { o.DCPin = 28 },
		"negative pin":       func(o *Options) { o.ResetPin = -1 },
		"shared pin":         func(o *Options) { o.ResetPin = o.DCPin },
		"SPI0 clock pin":     func(o *Options) { o.DCPin = 11 },
		"SPI0 select pin":    func(o *Options) { o.ResetPin = 7 },
		"offset off the RAM": func(o *Options) { o.ColumnOffset = 57 },
	} {
		o := Default()
		change(o)
		if o.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	o := Default()
	o.SPIDevice, o.DCPin = "/dev/spidev1.0", 7
	if err := o.Validate(); err != nil {
		t.Errorf("SPI0 pins are free when another bus drives the display: %v", err)
	}
}

func TestAddFlags(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o := AddFlags(fs)
	if *o != *Default() {
		t.Errorf("flag defaults = %+v, want %+v", *o, *Default())
	}
	err := fs.Parse([]string{"-oled-spi-device=/dev/spidev1.0", "-oled-spi-clock-mhz=4", "-oled-dc-pin=5", "-oled-reset-pin=6", "-oled-rotate", "-oled-mirror", "-oled-column-offset=24"})
	if err != nil {
		t.Fatal(err)
	}
	want := *Default()
	want.SPIDevice, want.SPIClockMHz, want.DCPin, want.ResetPin = "/dev/spidev1.0", 4, 5, 6
	want.Rotate, want.Mirror, want.ColumnOffset = true, true, 24
	if *o != want {
		t.Errorf("options = %+v, want %+v", *o, want)
	}
}

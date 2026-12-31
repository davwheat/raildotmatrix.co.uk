package ssd1322

import (
	"bytes"
	"fmt"
	"math"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

const (
	cmdEnableGreyTable  = 0x00
	cmdSetColumns       = 0x15
	cmdWriteRAM         = 0x5C
	cmdSetRows          = 0x75
	cmdSetRemap         = 0xA0
	cmdSetStartLine     = 0xA1
	cmdSetDisplayOffset = 0xA2
	cmdNormalDisplay    = 0xA6
	cmdExitPartial      = 0xA9
	cmdSelectFunction   = 0xAB
	cmdDisplayOff       = 0xAE
	cmdDisplayOn        = 0xAF
	cmdSetPhaseLengths  = 0xB1
	cmdSetClock         = 0xB3
	cmdEnhanceA         = 0xB4
	cmdSetPrecharge2    = 0xB6
	cmdSetGreyTable     = 0xB8
	cmdSetPrechargeV    = 0xBB
	cmdSetVCOMH         = 0xBE
	cmdSetContrast      = 0xC1
	cmdSetMasterCurrent = 0xC7
	cmdSetMuxRatio      = 0xCA
	cmdEnhanceB         = 0xD1
	cmdSetLock          = 0xFD
)

const (
	remapColumns = 1 << 1
	remapNibbles = 1 << 2
	remapRows    = 1 << 4
	dualCOM      = 0x11
)

const (
	rowBytes = Width / 2

	// maxTransfer is spidev's default bufsiz, the most it accepts in one write.
	maxTransfer = 4096

	// The datasheet asks for a pulse of at least 100 µs. u8g2 uses 100 ms for both, because some modules take much
	// longer than the datasheet says to be ready.
	resetTime = 100 * time.Millisecond
)

// bus is the wiring between the Pi and the display.
type bus interface {
	// SetDC selects whether the next writes carry a command or data.
	SetDC(data bool) error
	SetReset(high bool) error
	// Write sends at most maxTransfer bytes, and returns once the last bit has been sent.
	Write(p []byte) error
	Close() error
}

type display struct {
	bus         bus
	remap       byte
	firstColumn byte
	// shown is what the display's RAM holds, and next the frame being prepared.
	shown, next []byte
	refresh     *time.Ticker
	closed      bool
}

// start configures the display on b, which it closes if that fails.
func start(b bus, o *Options, sleep func(time.Duration)) (*display, error) {
	d := &display{
		bus:         b,
		remap:       remapNibbles,
		firstColumn: byte(o.ColumnOffset),
		shown:       make([]byte, rowBytes*Height),
		next:        make([]byte, rowBytes*Height),
	}
	if o.Rotate != o.Mirror {
		d.remap |= remapColumns
	}
	if o.Rotate {
		// Reversing the columns counts them from the other end of the RAM.
		d.firstColumn = byte(ramColumns - columns - o.ColumnOffset)
	} else {
		d.remap |= remapRows
	}
	if err := d.initialize(o.Brightness, sleep); err != nil {
		b.Close()
		return nil, fmt.Errorf("ssd1322: start the display: %w", err)
	}
	d.refresh = time.NewTicker(time.Second / time.Duration(o.RefreshHz))
	return d, nil
}

func (d *display) initialize(brightness int, sleep func(time.Duration)) error {
	if err := d.bus.SetReset(false); err != nil {
		return err
	}
	sleep(resetTime)
	if err := d.bus.SetReset(true); err != nil {
		return err
	}
	sleep(resetTime)

	for _, c := range [][]byte{
		{cmdSetLock, 0x12},
		{cmdDisplayOff},
		// With 64 rows and the pulse lengths below, half the oscillator's frequency refreshes the panel at about
		// 100 Hz.
		{cmdSetClock, 0x91},
		{cmdSetMuxRatio, Height - 1},
		{cmdSetDisplayOffset, 0},
		{cmdSetStartLine, 0},
		{cmdSetRemap, d.remap, dualCOM},
		{cmdSelectFunction, 0x01},
		{cmdEnhanceA, 0xA0, 0xFD},
		{cmdSetMasterCurrent, 0x0F},
		append([]byte{cmdSetGreyTable}, pulseWidths[:]...),
		{cmdEnableGreyTable},
		{cmdSetPhaseLengths, 0xE2},
		{cmdEnhanceB, 0xA2, 0x20},
		{cmdSetPrechargeV, 0x1F},
		{cmdSetPrecharge2, 0x08},
		{cmdSetVCOMH, 0x07},
		{cmdNormalDisplay},
		{cmdExitPartial},
	} {
		if err := d.command(c[0], c[1:]...); err != nil {
			return err
		}
	}
	if err := d.SetBrightness(brightness); err != nil {
		return err
	}
	// The RAM holds noise after power-up, which would flash up if the display came on first.
	if err := d.writeRows(0, Height); err != nil {
		return err
	}
	return d.command(cmdDisplayOn)
}

func (d *display) command(c byte, args ...byte) error {
	if err := d.bus.SetDC(false); err != nil {
		return err
	}
	if err := d.bus.Write([]byte{c}); err != nil {
		return err
	}
	if len(args) == 0 {
		return nil
	}
	if err := d.bus.SetDC(true); err != nil {
		return err
	}
	for len(args) > 0 {
		n := min(len(args), maxTransfer)
		if err := d.bus.Write(args[:n]); err != nil {
			return err
		}
		args = args[n:]
	}
	return nil
}

// writeRows sends the rows of next from the first up to but not including end.
func (d *display) writeRows(first, end int) error {
	if err := d.command(cmdSetColumns, d.firstColumn, d.firstColumn+columns-1); err != nil {
		return err
	}
	if err := d.command(cmdSetRows, byte(first), byte(end-1)); err != nil {
		return err
	}
	pixels := d.next[first*rowBytes : end*rowBytes]
	if err := d.command(cmdWriteRAM, pixels...); err != nil {
		return err
	}
	copy(d.shown[first*rowBytes:], pixels)
	return nil
}

func (d *display) Size() (w, h int) { return Width, Height }

// Swap sends the rows that changed and then waits for the next refresh.
func (d *display) Swap(f *frame.Frame) error {
	if f.W != Width || f.H != Height {
		return fmt.Errorf("ssd1322: frame is %dx%d, display is %dx%d", f.W, f.H, Width, Height)
	}
	for i := range d.next {
		p := f.Pix[i*6 : i*6+6]
		d.next[i] = grey(p[0], p[1], p[2])<<4 | grey(p[3], p[4], p[5])
	}
	for y := 0; y < Height; y++ {
		first := y
		for y < Height && d.rowChanged(y) {
			y++
		}
		if y > first {
			if err := d.writeRows(first, y); err != nil {
				return fmt.Errorf("ssd1322: send a frame: %w", err)
			}
		}
	}
	return d.WaitVSync()
}

func (d *display) rowChanged(y int) bool {
	from, to := y*rowBytes, (y+1)*rowBytes
	return !bytes.Equal(d.next[from:to], d.shown[from:to])
}

// WaitVSync waits for the next refresh. A refresh that a slow transfer missed is skipped, so the animation, which
// follows the clock, drops a frame rather than falling behind.
func (d *display) WaitVSync() error {
	<-d.refresh.C
	return nil
}

// SetBrightness changes the current through every pixel, so it applies at once to the picture already shown.
func (d *display) SetBrightness(percent int) error {
	if percent < 1 || percent > 100 {
		return fmt.Errorf("ssd1322: brightness %d%% is outside 1-100", percent)
	}
	return d.command(cmdSetContrast, byte(math.Round(float64(percent)*255/100)))
}

// Close turns the display off and releases the devices. Without the first step, the controller would keep showing
// its last picture for as long as it had power.
func (d *display) Close() error {
	if d.closed {
		return nil
	}
	d.closed = true
	d.refresh.Stop()
	err := d.command(cmdDisplayOff)
	if closeErr := d.bus.Close(); err == nil {
		err = closeErr
	}
	return err
}

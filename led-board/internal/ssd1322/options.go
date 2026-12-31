// Package ssd1322 drives a 256x64 greyscale OLED module with an SSD1322
// controller over 4-wire SPI.
//
// The driver for the SPI and GPIO devices is only built on Linux. On every
// other platform, [Open] returns an error so that code depending on this
// package still compiles.
//
// # Privileges
//
// Opening the devices needs root, or membership of the groups that own them.
// Once they're open, and unless [Options.DropPrivileges] is false, a process
// running as root switches to the user and group "daemon", as package matrix
// does, so the same rules about file access apply.
package ssd1322

import (
	"errors"
	"flag"
	"fmt"
	"strings"
)

// Width and Height are the size of the display in pixels.
const (
	Width  = 256
	Height = 64
)

// pixelsPerColumn is how many pixels share one RAM column address, and ramColumns how many of those addresses the
// controller has for its 480 segments.
const (
	pixelsPerColumn = 4
	ramColumns      = 120
	columns         = Width / pixelsPerColumn
)

// maxClockMHz is the datasheet's limit: a serial clock cycle lasts at least 100 ns.
const maxClockMHz = 10

// Options configures the display. The mapstructure tags name the config file keys.
type Options struct {
	SPIDevice   string `mapstructure:"spi_device"`
	SPIClockMHz int    `mapstructure:"spi_clock_mhz"`

	// DCPin and ResetPin are BCM GPIO numbers, not positions on the header.
	DCPin    int `mapstructure:"dc_pin"`
	ResetPin int `mapstructure:"reset_pin"`

	// Rotate turns the picture by 180 degrees.
	Rotate bool `mapstructure:"rotate"`

	// Mirror reverses the picture from left to right, for a module whose
	// segments are wired in the opposite direction.
	Mirror bool `mapstructure:"mirror"`

	// ColumnOffset is the RAM column address of the left edge before Rotate is
	// applied. Each address covers four pixels. The controller has 480 segment
	// outputs, and modules differ in which 256 of them they use.
	ColumnOffset int `mapstructure:"column_offset"`

	// Brightness is a percentage, from 1 to 100.
	Brightness int `mapstructure:"-"`

	// RefreshHz is how often Swap and WaitVSync return. The controller refreshes
	// the panel by itself, and its frame sync signal isn't on most modules'
	// connectors, so this paces the animation rather than the panel.
	RefreshHz int `mapstructure:"-"`

	// DropPrivileges switches a process running as root to user "daemon" once
	// the devices are open.
	DropPrivileges bool `mapstructure:"-"`
}

// Default returns the settings for a common module on a Raspberry Pi's first SPI bus.
func Default() *Options {
	return &Options{
		SPIDevice:      "/dev/spidev0.0",
		SPIClockMHz:    maxClockMHz,
		DCPin:          24,
		ResetPin:       25,
		ColumnOffset:   28,
		Brightness:     60,
		RefreshHz:      60,
		DropPrivileges: true,
	}
}

// AddFlags registers the display's flags on fs and returns the Options they populate. Defaults come from [Default].
func AddFlags(fs *flag.FlagSet) *Options {
	o := Default()
	fs.StringVar(&o.SPIDevice, "oled-spi-device", o.SPIDevice, "SPI device that the OLED is connected to")
	fs.IntVar(&o.SPIClockMHz, "oled-spi-clock-mhz", o.SPIClockMHz, "OLED SPI clock in MHz (1-10)")
	fs.IntVar(&o.DCPin, "oled-dc-pin", o.DCPin, "GPIO number of the OLED's data/command (D/C) line")
	fs.IntVar(&o.ResetPin, "oled-reset-pin", o.ResetPin, "GPIO number of the OLED's reset line")
	fs.BoolVar(&o.Rotate, "oled-rotate", o.Rotate, "rotate the OLED picture by 180 degrees")
	fs.BoolVar(&o.Mirror, "oled-mirror", o.Mirror, "mirror the OLED picture from left to right, for modules that show text backwards")
	fs.IntVar(&o.ColumnOffset, "oled-column-offset", o.ColumnOffset, "first OLED RAM column, in steps of four pixels (0-56); change it if the picture is shifted sideways")
	return o
}

// Validate reports the first setting that can't work.
func (o *Options) Validate() error {
	if o.SPIDevice == "" {
		return errors.New("the OLED needs an SPI device, such as /dev/spidev0.0")
	}
	if o.SPIClockMHz < 1 || o.SPIClockMHz > maxClockMHz {
		return fmt.Errorf("OLED SPI clock must be 1–%d MHz", maxClockMHz)
	}
	if o.DCPin == o.ResetPin {
		return errors.New("the OLED's D/C and reset lines need different GPIO pins")
	}
	for _, pin := range []int{o.DCPin, o.ResetPin} {
		if pin < 0 || pin > 27 {
			return errors.New("OLED pins must be GPIO numbers from 0 to 27")
		}
		// The kernel lets a program take the clock and data pins from the SPI bus, which then fails silently.
		if strings.HasPrefix(o.SPIDevice, "/dev/spidev0.") && pin >= 7 && pin <= 11 {
			return fmt.Errorf("GPIO %d belongs to SPI bus 0; choose another pin for the OLED's D/C or reset line", pin)
		}
	}
	if o.ColumnOffset < 0 || o.ColumnOffset > ramColumns-columns {
		return fmt.Errorf("OLED column offset must be 0–%d", ramColumns-columns)
	}
	return nil
}

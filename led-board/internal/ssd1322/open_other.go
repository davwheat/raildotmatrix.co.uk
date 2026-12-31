//go:build !linux

package ssd1322

import (
	"errors"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

// ErrUnsupported is returned by Open on platforms without Linux's SPI and GPIO devices.
var ErrUnsupported = errors.New("ssd1322: the OLED display is only available on Linux")

// Open always fails on this platform.
func Open(*Options) (frame.Display, error) {
	return nil, ErrUnsupported
}

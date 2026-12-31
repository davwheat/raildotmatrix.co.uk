package ssd1322

import (
	"testing"
	"unsafe"
)

// The kernel rejects a request whose encoded size differs from its own structure's.
func TestRequestsMatchTheKernelStructures(t *testing.T) {
	const write, read = 1, 2
	encode := func(direction, size uintptr, kind byte, number uintptr) uintptr {
		return direction<<30 | size<<16 | uintptr(kind)<<8 | number
	}
	for name, tc := range map[string]struct{ request, want uintptr }{
		"SPI mode":   {spiSetMode, encode(write, 4, 'k', 5)},
		"SPI speed":  {spiSetMaxSpeed, encode(write, 4, 'k', 4)},
		"chip info":  {gpioGetChipInfo, encode(read, unsafe.Sizeof(gpioChipInfo{}), 0xB4, 0x01)},
		"get line":   {gpioGetLine, encode(read|write, unsafe.Sizeof(gpioLineRequest{}), 0xB4, 0x07)},
		"set values": {gpioSetValues, encode(read|write, unsafe.Sizeof(gpioLineValues{}), 0xB4, 0x0F)},
	} {
		if tc.request != tc.want {
			t.Errorf("%s = %#x, want %#x", name, tc.request, tc.want)
		}
	}
	if offset := unsafe.Offsetof(gpioLineRequest{}.lines); offset != 560 {
		t.Errorf("num_lines is at %d, want 560", offset)
	}
}

func TestOpenWithoutTheHardware(t *testing.T) {
	o := Default()
	o.SPIDevice = "/dev/spidev-missing"
	if _, err := Open(o); err == nil {
		t.Error("a missing SPI device must be an error")
	}
}

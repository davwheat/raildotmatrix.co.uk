package ssd1322

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

// Requests from linux/spi/spidev.h and version 2 of the interface in linux/gpio.h.
const (
	spiSetMode     = 0x40046B05
	spiSetMaxSpeed = 0x40046B04

	gpioGetChipInfo = 0x8044B401
	gpioGetLine     = 0xC250B407
	gpioSetValues   = 0xC010B40F

	gpioLineOutput = 1 << 3
)

type gpioChipInfo struct {
	name, label [32]byte
	lines       uint32
}

type gpioLineAttribute struct {
	id, padding uint32
	value       uint64
	mask        uint64
}

type gpioLineRequest struct {
	offsets         [64]uint32
	consumer        [32]byte
	flags           uint64
	attributeCount  uint32
	configPadding   [5]uint32
	attributes      [10]gpioLineAttribute
	lines           uint32
	eventBufferSize uint32
	padding         [5]uint32
	fd              int32
}

type gpioLineValues struct{ bits, mask uint64 }

const (
	lineDC = 1 << iota
	lineReset
)

type linuxBus struct {
	spi   *os.File
	lines int
}

// Open connects to the display and turns it on. It drops the process's privileges as the package comment describes.
func Open(o *Options) (frame.Display, error) {
	if o == nil {
		o = Default()
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	b, err := openBus(o)
	if err != nil {
		return nil, fmt.Errorf("ssd1322: %w", err)
	}
	if o.DropPrivileges && os.Geteuid() == 0 {
		if err := becomeDaemon(); err != nil {
			b.Close()
			return nil, fmt.Errorf("ssd1322: drop privileges: %w", err)
		}
	}
	d, err := start(b, o, time.Sleep)
	if err != nil {
		return nil, err
	}
	return d, nil
}

func openBus(o *Options) (*linuxBus, error) {
	spi, err := os.OpenFile(o.SPIDevice, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w; check that SPI is enabled, with dtparam=spi=on in config.txt", err)
	}
	if err != nil {
		return nil, err
	}
	if err := configureSPI(spi, o.SPIClockMHz*1_000_000); err != nil {
		spi.Close()
		return nil, fmt.Errorf("set up %s: %w", o.SPIDevice, err)
	}
	lines, err := openLines(o.DCPin, o.ResetPin)
	if err != nil {
		spi.Close()
		return nil, err
	}
	return &linuxBus{spi: spi, lines: lines}, nil
}

func configureSPI(spi *os.File, hz int) error {
	fd := int(spi.Fd())
	if err := unix.IoctlSetPointerInt(fd, spiSetMode, 0); err != nil {
		return err
	}
	return unix.IoctlSetPointerInt(fd, spiSetMaxSpeed, hz)
}

// openLines takes the D/C and reset lines as outputs. They start low, which holds the display in reset.
func openLines(dc, reset int) (int, error) {
	chip, err := openHeaderChip()
	if err != nil {
		return 0, err
	}
	defer chip.Close()
	request := gpioLineRequest{flags: gpioLineOutput, lines: 2}
	request.offsets[0], request.offsets[1] = uint32(dc), uint32(reset)
	copy(request.consumer[:], "departure-board")
	if err := ioctl(int(chip.Fd()), gpioGetLine, unsafe.Pointer(&request)); err != nil {
		return 0, fmt.Errorf("take GPIO %d and %d, which another program or overlay might be using: %w", dc, reset, err)
	}
	return int(request.fd), nil
}

// openHeaderChip finds the GPIO chip that the Pi's header is on. Its number differs between models and kernels, and
// other chips serve things such as the activity light.
func openHeaderChip() (*os.File, error) {
	paths, err := filepath.Glob("/dev/gpiochip*")
	if err != nil {
		return nil, err
	}
	var failure error
	for _, path := range paths {
		chip, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			failure = err
			continue
		}
		var info gpioChipInfo
		if err := ioctl(int(chip.Fd()), gpioGetChipInfo, unsafe.Pointer(&info)); err != nil {
			failure = fmt.Errorf("read %s: %w", path, err)
		} else if strings.HasPrefix(unix.ByteSliceToString(info.label[:]), "pinctrl-") {
			return chip, nil
		}
		chip.Close()
	}
	if failure != nil {
		return nil, failure
	}
	return nil, errors.New("no Raspberry Pi GPIO chip found in /dev")
}

func ioctl(fd int, request uint, arg unsafe.Pointer) error {
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(request), uintptr(arg)); errno != 0 {
		return errno
	}
	return nil
}

func becomeDaemon() error {
	daemon, err := user.Lookup("daemon")
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(daemon.Uid)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(daemon.Gid)
	if err != nil {
		return err
	}
	// Package unix changes only the calling thread; package syscall changes them all.
	if err := syscall.Setgroups([]int{gid}); err != nil {
		return err
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	return syscall.Setuid(uid)
}

func (b *linuxBus) SetDC(data bool) error    { return b.set(lineDC, data) }
func (b *linuxBus) SetReset(high bool) error { return b.set(lineReset, high) }

func (b *linuxBus) set(line uint64, high bool) error {
	values := gpioLineValues{mask: line}
	if high {
		values.bits = line
	}
	return ioctl(b.lines, gpioSetValues, unsafe.Pointer(&values))
}

func (b *linuxBus) Write(p []byte) error {
	_, err := b.spi.Write(p)
	return err
}

func (b *linuxBus) Close() error {
	return errors.Join(unix.Close(b.lines), b.spi.Close())
}

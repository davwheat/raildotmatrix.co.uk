# LED departure board

UK railway departure boards for a 256x64 HUB75 LED matrix (two chained 128x64 panels) driven by a Raspberry
Pi, fed by the Darwin Browser live WebSocket stream. They're the Daktronics Data Display and Infotec boards of
raildotmatrix.co.uk, whose website, in [`../website`](../website), runs this same code as WebAssembly.
A small [SSD1322 OLED display](#use-an-ssd1322-oled-display) can take the place of the panels.

It was developed on a Pi Zero 2 W, which has little CPU to spare, so the renderer redraws only when a dot changes, allocates nothing in the steady state, and
hands each frame to the panel in a single call.

## Layout

| Path | Purpose |
|---|---|
| `cmd/board` | The app: connects to the feed and drives the panel. |
| `cmd/preview` | Renders fixture boards to PNG contact sheets on a desktop. |
| `cmd/livedump` | Prints the live feed for a station as a table. |
| `cmd/panel-test` | Draws a moving test pattern to check the panel wiring. |
| `cmd/wasm` | The boards for a web page, as a WebAssembly module with a small JavaScript API. |
| `cmd/webbundle` | Compresses the WebAssembly module with Zopfli and writes the bundle a website serves. |
| `internal/board` | What every board format shares: the `Board` interface, colours, and dot-level text drawing. |
| `internal/formats` | Builds a board format by name, for the panel, the preview tool and the web page alike. |
| `internal/daktronics` | The Daktronics Data Display DMI board: state machine and renderer. |
| `internal/infotec` | The Infotec landscape DMI board (the GTR-style board with a service information row): state machine and renderer. |
| `internal/live` | WebSocket client, protobuf decoding, state reducer and departure selection. |
| `internal/font` | The Data Display and Infotec text and clock dot fonts. |
| `internal/frame` | The RGB framebuffer and the `Display` interface every output implements. |
| `internal/matrix` | `Display` for the LED matrix over `rpi-rgb-led-matrix`, plus a PNG display. |
| `internal/ssd1322` | `Display` for a 256x64 SSD1322 OLED over SPI. |
| `deploy` | systemd unit and example config file for the Pi. |

The renderer never talks to hardware. Anything that implements `frame.Display` can show the board, so a
different panel or an on-screen viewer is one small package.

The website's build runs `just web` to compile the boards for it, and `just manager` embeds the same build in the
Pi management UI for its previews; see [docs/build.md](docs/build.md#building-for-the-web).

## Build and deploy

For a ready-to-flash SD card, download the artifact from the **DietPi image** GitHub Actions workflow.
It starts the board and a **DepartureBoard** Wi-Fi hotspot (password **DotMatrix**). Join it and open
**http://192.168.4.1**. Setup asks for a new board password, checks the panel layout and colour order on
the board itself, and then sets the station and Wi-Fi. Once connected to your network, use
**http://departureboard.local**. The config also remains at the root of the card as `departure-board.toml`.

**Board settings** shows each display option as a picture of the board with that option, and a preview of the
board with every setting on the page, including changes that you haven't saved. Your browser draws them with the
board's own renderer, so the Pi's processor stays free for the panel. The preview plays example trains, which you
choose below it.
See [the DietPi image instructions](docs/build.md#dietpi-sd-card-image).

See [docs/build.md](docs/build.md). In short:

```sh
brew install go zig just
git submodule update --init third_party/rpi-rgb-led-matrix
just PI_HOST=pi@raspberrypi.local deploy
just PI_HOST=pi@raspberrypi.local install-service
```

To avoid repeating `PI_HOST`, put `PI_HOST=pi@raspberrypi.local` in a `local.env` file, which git ignores.

## Running on the Pi

The board reads `/etc/departure-board.toml`, or `departure-board.toml` in the working directory, or the file
named by `-config`. `deploy/departure-board.toml` is a commented example. `BOARD_*` environment variables
override the file (`BOARD_CRS=VIC`, `BOARD_LED_BRIGHTNESS=40`), and flags of the same names override both,
which is handy for trying a change. Stop the service first, because two copies driving the panel at once
fight over the GPIO:

```sh
sudo systemctl stop departure-board
sudo /opt/departure-board/board -config /etc/departure-board.toml -crs ECR
sudo /opt/departure-board/board -crs BTN -board daktronics -worldline -colour white
```

A config file isn't required; without one the board runs on its defaults and flags, but `crs` must be set
somewhere. Unknown keys in the file are an error, so a typo doesn't go unnoticed.

Enable **Hide terminating trains** in the web settings, set `hide_terminating = true` in the config, or pass
`-hide-terminating` to exclude trains ending their journey at this station. The default shows terminating trains.

To try a board without the live feed, set `fixture` to one of the built-in examples, such as `busy-board`,
`cancelled`, `dividing-service`, `stand-clear` or `first-departs`; run the board with `-h` for the full list. The
board then shows that example instead of connecting, and `crs` isn't needed. An example that changes, such as a
first train departing, plays again every 20 seconds:

```sh
sudo /opt/departure-board/board -fixture first-departs -board infotec
```

The board watches its config file. A change to `led.brightness` takes effect straight away; any other change
is logged and needs a restart. The board drops to user `daemon` once the panel is running, so the file must
be readable by everyone.

`board` selects the format and `colour` the text colour (`amber` or `white`):

- `daktronics` (the default) is the Daktronics Data Display board: four rows of trains with a calling-point
  line that scrolls behind a prefix.
- `infotec` is the Infotec landscape DMI, the board GTR stations use: the next train with a service
  information row beneath it, a separator, the 2nd and 3rd trains taking turns on one row, and a large
  HH:MM:SS clock. When every information page fits its row, each page rolls up into the next. If any page has to
  scroll, the pages take turns with a short gap between them instead.

`worldline` applies to the Daktronics board only. It shows destinations in capitals and puts the calling points and
service information in one message. The message scrolls in from the right and repeats without a pause: its next copy
follows after a gap of ten spaces, before the row has cleared.

On the Daktronics board, a later train is shown on the lower row only if its whole destination fits on one line, as
on the real board. A long destination or a dividing train's combined destinations that don't fit leave that train
out, along with every train after it. Set `page_destinations = true` to page through a dividing train's
destinations every 3 seconds instead, clipping any that are still too long. The website offers the same **Page
dividing trains' destinations** setting.

Each destination on the Daktronics board can use whatever space the expected time or status beside it leaves free,
so a destination beside a time, "Arrived" or "Delayed" has more room than one beside "Cancelled". Set
`reserve_etd_column = true` to keep every destination clear of the space that "Cancelled" needs, whether the row
shows a time or a status. The website offers the same **Reserve space for "Cancelled"** setting. In both cases, an expected time or "Arrived" keeps a 5-dot gap to its right.

A platform warning replaces the trains only when `platforms` lists its platform. With no platforms listed, the board
shows trains for the whole station and no warnings, because a large station nearly always has a warning in force.

When a platform warning ends on the Daktronics board, the pinwheel wipes it away before the trains return. If no
trains follow it, "CUSTOMER INFORMATION SYSTEM" replaces the warning at once. Set `clear_down_warning_to_cis = true`
to wipe the warning away with the pinwheel first in that case too. The message then appears when the wipe ends. The
website and Pi management UI offer the same **Clear down warnings when no trains follow** setting. The command-line
flag is `-clear-down-warning-to-cis`, and the browser API and shared URLs use `clearDownWarningToCis`.

`row_prefix` selects the single prefix before each train's scheduled time: `ordinals` (the default) shows
`1st`, `2nd` or `3rd`, and `platforms` shows the platform number, such as `Pl 1`. The platform column is wide
enough for a three-character platform such as `10A`. A platform that isn't published, or that Darwin
suppresses, leaves the prefix blank. Platform numbers and ordinals are never shown together in a row.

`warning_platform` names the platform in a stand clear or not-for-public-use warning: "to call at platform 2"
in place of "to call at this station" on the Daktronics board, and "MAY NOT STOP AT PLATFORM 2" in place of
"MAY NOT STOP HERE" on the Infotec board. A warning that covers trains at several platforms at once keeps the
general wording.

`platform_box` replaces the first Infotec train's row prefix with a box showing "Plat" and a larger platform
number. With exactly one requested platform the box stays fixed to that platform. With multiple platforms
or no filter, it follows the first service, retaining the outgoing service's platform during its slide-out.
The box stays fully lit when consecutive services use the same platform. An unknown or suppressed platform leaves the number blank. The website offers the same option in Infotec
settings. The lower train row uses the selected `row_prefix`.

The platform number uses the "Large Platform Number" face in `internal/font/fonts/infotec-platform.yaff`.
Its native patterns omit the shared blank top row of the original capture so the six-dot label gap stays exact.
The label and number are vertically centred together inside the platform box at every box height.
Three-character platforms use one-dot character spacing and three blank dots of horizontal padding on
each side; other platforms use two-dot character spacing and four blank dots of padding.

`align_platform_rows` (default `true`) aligns the lower row's time with the first service and centres its
prefix beneath the platform box. The compact row uses its normal spacing before the destination;
the full-size row also aligns destinations. Turn it off to keep the lower row's original columns and
left-aligned prefix. It only affects Infotec displays with an active platform box. The website settings
and Pi management UI expose the same toggle; the CLI flag is `-align-platform-rows=false`.

`service_separator` (default `true`) draws the dim line between the first train and the later trains on the
Infotec board. Set it to `false` to leave the line out; a platform box keeps its own outline. The website settings
and Pi management UI expose the same toggle; the CLI flag is `-service-separator=false`.

`compact_lower_row` (default `true`) places the lower service row beside a small clock when the platform
box is enabled, with the row and clock vertically centred between the separator and the bottom edge.
Disable it to put the main clock beneath the row. Both clocks use the corresponding
"Clock" and "Small Clock" faces in `internal/font/fonts/infotec-clock.yaff` and
`internal/font/fonts/infotec-small-clock.yaff`; the compact service row beside the clock uses
`infotec-10x4.yaff`. When a train formation is shown and the clock is beneath the lower service row, that
row draws its ordinal or platform prefix in `infotec-10x4.yaff` and the rest in `infotec-10x5.yaff`. The first row
draws the letters of an ordinal, such as the "st" in `1st`, in `infotec-10x4.yaff` too.

`clock_style` selects `normal`, `small-seconds`, or `small` (small everything). The small-seconds
layout displays HH:MM followed by small seconds with a gap and no second colon. The compact service row
reserves four dots between its expected-time text and the clock.

`ordinal_format` selects `suffix` (`1st`, `2nd`, `3rd`) or `dot` (`1.`, `2.`, `3.`), defaulting to `suffix`.
`service_count` selects how many services either format shows, from 1 to 6 (default 3). The first stays on the main
row while the lower service row rotates through services 2 to the selected limit. Daktronics rotates every 12
seconds. Its lower service row is
hidden when the first service's destination needs a second line. These settings are also available
in the website settings and Pi management UI.

Infotec boards also draw a train formation below the service information whenever the websocket supplies a
positive coach count or detailed formation. Each outlined carriage represents one coach; an unknown count leaves the diagram out.
`formation_count` selects `none` (the default), `number` (`(n)`), `coaches` (`(n coaches)`),
`coaches-no-brackets` (`n coaches`), `carriages` (`(n carriages)`), or `carriages-no-brackets` (`n carriages`).
The label sits four dots after the last coach, with its bottom aligned
to the graphic. Wording falls back to `(n)` when it cannot fit. Long formations narrow their coaches
to leave room for the number. The website and Pi management UI offer the same Formation count setting.
When details are available, all coaches share five-second pages: identifiers, loading, then facilities.
`coach_letter_tocs` limits the identifier page to the listed TOC codes, defaulting to
`["VT", "GR", "GW", "LD", "LF", "GC", "HT", "SR", "AW", "EM"]`. Other operators (including unknown ones)
skip that page, while loading and facilities remain visible. Set `coach_letter_tocs = []` to hide all coach letters.
The Pi management UI exposes this list; `-coach-letter-tocs VT,GR` and `BOARD_COACH_LETTER_TOCS=VT,GR`
override it. The browser uses the same defaults and accepts a `coachLetterTocs` array.
Loading shows a block that rises from the floor in proportion to the percentage, with a one-dot gap between the block
and the coach's outline. Any load above 0 percent shows at least one row. `loading_brightness` sets the block's
brightness: 50, 75 or 100 percent of the outline's, with a default of 100. The website offers the same **Loading fill
brightness** setting.
Unknown loads remain hollow. Facility pages use the "Small formation contents" font: `§` for accessibility,
`#` for cycles, `±` for toilets, `€` for food and `1st` for first class (including mixed-class coaches). Standard class is implicit.
Coaches with fewer facilities hold their highest-priority facility for the spare slots (accessibility,
then cycles, toilets, food and first class), so the whole formation stays synchronised.
The optional coach `food` flag is supported by the protocol and renderer; Darwin Browser does not yet populate it.

The structured websocket exposes coach identifiers, class, loading and toilets, plus wheelchair-space
and cycle-space flags enriched by Darwin Browser's Gemini allocation rules. The formation shows accessibility
when either wheelchair spaces or an accessible toilet are reported, and cycles when cycle spaces are reported.
Unset facility flags remain unknown. Coach order is retained as supplied.
The accessibility icon takes precedence over the toilet icon in the same coach.
Toilet icons identify their locations, not whether the toilets are currently in service.

`formation_icons` selects the enabled facility icons, defaulting to
`["accessibility", "cycles", "toilets", "food", "first-class"]`. Remove `"toilets"` to hide standard toilet
icons while keeping accessibility, or use `[]` to hide all facility icons. Coach letters and loading are
unaffected, and disabled icons do not add rotation pages. If accessibility is disabled, a coach with a toilet
can show the toilet icon instead. Icon order remains accessibility, cycles, toilets, food, then first class.
The website offers individual Formation icons checkboxes, and the Pi management UI accepts the list.
`-formation-icons accessibility,cycles,food,first-class` and `BOARD_FORMATION_ICONS=accessibility,cycles,food,first-class`
override the file setting. The browser API and shared URLs use `formationIcons` (an array in the API,
a comma-separated list in URLs; an empty value disables all facility icons).

The protocol adapter also retains the complete NRCC station-notice list, replacing it on every snapshot
and update (an empty list clears it). Notices are not currently rendered by the boards.

`scroll_speed` sets how fast text scrolls, in dots per second. The defaults are 48 for Daktronics (the web
board's 550 px/s) and 60 for Infotec (the web's 77 dots/s reads too fast on the panel).

`small_scrolling_text = true` uses the "Infotec 10x5" font for calling points and service
information, including their prefixes and pages that fit without scrolling. It defaults to `false`.
The website and Pi management UI offer a Use smaller scrolling text toggle. The command-line flag is
`-small-scrolling-text`, the environment variable is `BOARD_SMALL_SCROLLING_TEXT=true`, and the browser
API and shared URLs use `smallScrollingText`. The compact service row beside the clock keeps the narrower
"Infotec 10x4" font. Widths, clipping and scroll duration follow the selected font.

When a formation or platform box is shown, the selected font also sets the gaps between the rows. The regular
font has equal gaps around the information row and formation: four blank dots each on a 256x64 panel with the
clock beside the lower row, or one with the clock below. The smaller font has two-dot gaps with the clock beside,
which leaves the spare space above the separator, or one-dot gaps with the clock below.

`ampersand_calling_points = true` joins the last two Infotec calling points with "&" in place of "and", such as
"Gatwick Airport (19:56) & Horsham (20:05).". It defaults to `false`. The website and Pi management UI offer a
Use "&" in calling points toggle. The command-line flag is `-ampersand-calling-points`, the environment variable
is `BOARD_AMPERSAND_CALLING_POINTS=true`, and the browser API and shared URLs use `ampersandCallingPoints`.

Unless `led.limit_refresh` or `led.pwm_bits` is set, the panel timing follows the board. The refresh rate is
the lowest whole multiple of the scroll speed from 60 Hz up, so that every scroll step lasts the same number
of refreshes, and the PWM bit depth is the most the panel manages at that rate: 11 bits at 60 Hz for Infotec,
8 bits at 96 Hz for Daktronics. The depth sets how many shades the panel can show, which is what fades and
the half-brightness separator need.

The panel defaults suit two chained 128x64 panels on a bare adapter board (`--led-rows=64 --led-cols=128
--led-chain=2 --led-slowdown-gpio=2 --led-pwm-lsb-nanoseconds=100`). If the colours come out wrong, use
**Identify the colour order** in the management UI's LED panels settings, or set `rgb_sequence`, such as `"BGR"`, in
the `[led]` table; for a HAT, set `gpio_mapping`. Every `rpi-rgb-led-matrix` flag
is available under its usual name, and as a key in the `[led]` table without the `led-` prefix. Run
`/opt/departure-board/board -h` for the full list.

To start it at boot, run `just install-service` from the Mac. It installs `deploy/departure-board.service`
and, if the Pi has no config file yet, `deploy/departure-board.toml` as `/etc/departure-board.toml`, then
enables and starts the service. Set `crs` in the config afterwards. From then on, `just deploy` restarts the
service with the new binary, and the board's log is in the journal:

```sh
journalctl -u departure-board -f
systemctl restart departure-board
```

## Use an SSD1322 OLED display

The board can run on a 256x64 greyscale OLED module with an SSD1322 controller, in place of the LED panels. The
layouts are the same, in the module's own colour and 16 shades.

This output follows the controller's datasheet but hasn't been tested on a real module.

The [DietPi images](docs/build.md#dietpi-sd-card-image) support the OLED on every Pi that they run on. If you install
the board yourself, use a 64-bit OS, or
[build it for a first-generation Pi](docs/build.md#build-for-a-first-generation-pi), such as the Zero W.

### Set the module to 4-wire SPI

Many modules support several interfaces, and choose one with solder jumpers or resistors marked `BS0` and `BS1`. For
4-wire SPI, connect both to ground. The module's documentation or the back of its circuit board shows which resistors
to move. The board doesn't support the 3-wire SPI and parallel settings.

### Connect the module

Turn off the Pi before you connect anything. The table shows the default pins. Names differ between modules, so check
yours against its documentation.

| Module | Raspberry Pi | Header pin |
|---|---|---|
| `GND` | Ground | 20 |
| `VCC` or `VDD` | 3.3 V | 17 |
| `SCLK`, `SCL`, `CLK` or `D0` | GPIO 11 (SPI0 SCLK) | 23 |
| `SDIN`, `SDA`, `MOSI` or `D1` | GPIO 10 (SPI0 MOSI) | 19 |
| `CS` | GPIO 8 (SPI0 CE0) | 24 |
| `D/C` or `DC` | GPIO 24 | 18 |
| `RES` or `RST` | GPIO 25 | 22 |

- The Pi's signals are 3.3 V. Use a module that accepts 3.3 V logic, and never connect a 5 V signal to a GPIO pin.
- Use the supply voltage in the module's documentation. Connect 5 V only if the documentation says that the module
  accepts it.
- If a bare module has pins for `D2` to `D7`, `E/RD` and `R/W`, follow its documentation for 4-wire SPI. The
  controller's datasheet leaves `D2` unconnected and connects the others to ground.
- Keep the wires short. Long wires can corrupt the picture at the default clock.

### Turn on SPI

Add this line to `/boot/firmware/config.txt`, replacing any line that sets `dtparam=spi=off`, and then restart the Pi:

```ini
dtparam=spi=on
```

If you use the DietPi image, `config.txt` is at the root of the SD card. The image leaves SPI off, because the SPI pins
are the ones that LED panels use on a `regular` adapter. For the same reason, don't connect an OLED and LED panels to
one Pi.

To check that SPI is on, look for `/dev/spidev0.0`:

```sh
ls /dev/spidev*
```

### Configure the board

Set `display` in the config file, or choose **SSD1322 OLED** under **Advanced settings & diagnostics** in the
management UI:

```toml
crs = "BTN"
display = "ssd1322"

[led]
brightness = 60
```

With the DietPi image, edit `departure-board.toml` on the SD card before you start the Pi for the first time. If you
set `crs` too, the board skips the setup steps for LED panels.

These settings go in the `[oled]` table. As flags, they start with `-oled-`, such as `-oled-dc-pin`.

| Setting | Default | Purpose |
|---|---|---|
| `spi_device` | `"/dev/spidev0.0"` | The SPI device. `/dev/spidev0.1` uses chip select CE1 (GPIO 7) instead of CE0. |
| `spi_clock_mhz` | `10` | The SPI clock, from 1 to 10. The controller's limit is 10 MHz. |
| `dc_pin` | `24` | The GPIO number of the D/C line. |
| `reset_pin` | `25` | The GPIO number of the reset line. |
| `rotate` | `false` | Turns the picture by 180 degrees. |
| `mirror` | `false` | Reverses the picture from left to right. |
| `column_offset` | `28` | The left edge of the picture in the controller's memory, in steps of 4 pixels, from 0 to 56. |

`led.brightness` sets the OLED's contrast, and a change to it applies straight away. `led.no_drop_privs` also applies.
The other `[led]` settings have no effect.

If the picture isn't right, change one setting at a time:

- **Upside down:** set `rotate = true`.
- **Text reads backwards:** set `mirror = true`.
- **Shifted sideways, or a blank strip at one edge:** change `column_offset`. Some 2.7-inch modules sold as ZJY need
  `column_offset = 24` and `mirror = true`.
- **Stray dots or shifted rows:** reduce `spi_clock_mhz`, and shorten the wires.
- **Nothing at all:** check the interface jumpers, then `dc_pin`, `reset_pin` and the wiring. The board can't detect
  the module, so the log doesn't report one that's missing.

### Speed

A full frame is 8,192 bytes, which takes 6.6 ms at 10 MHz, so the bus can carry about 150 full frames each second. The
board sends only the rows that changed. A line of scrolling text is about 770 bytes on the Daktronics board and 1,150
bytes on the Infotec board, or less than 1 ms. That leaves room for the default scroll speeds of 48 and 60 dots per
second, even at a clock of 4 MHz.

### Avoid burn-in

OLED pixels fade with use, so parts of the picture that rarely change, such as the clock's colons and the platform box,
can leave a permanent mark. To slow this down, use a low `brightness`, and turn off the board when nobody is looking at
it.

## Development

```sh
go test ./...
go run ./cmd/preview -fixture busy-board -seconds 20 -out /tmp/preview
go run ./cmd/preview -board daktronics -worldline -fixture dividing-service -out /tmp/preview
go run ./cmd/preview -board infotec -fixture first-departs -seconds 6 -every 0.1 -out /tmp/preview
go run ./cmd/livedump -crs BTN
```

### Run the board in a desktop window

To watch the board without a Pi or LED panel, run `cmd/board` with `-display window`. It opens a window that
draws each LED as a round dot, and it accepts the same config file, environment variables and flags as on the
Pi. Press Esc or close the window to quit.

```sh
go run ./cmd/board -display window -crs BTN
go run ./cmd/board -display window -board infotec -platform-box -crs BTN
go run ./cmd/board -display window -fixture first-departs -board infotec
```

The `-scale` flag sets the number of pixels per LED (default 5), and the `-led-*` flags set the board size, so
the layout matches the real panel. To write every frame to numbered PNG files instead, use `-display png`
and name the directory with `-png-dir` (default `board-out`).

The window uses [Ebitengine](https://ebitengine.org), which is only compiled on non-Linux builds, so
`-display window` works on macOS and Windows but fails on the Pi. For more information, see
[Running on a desktop](docs/build.md#running-on-a-desktop).

`go test` compares every board format, drawn through every fixture at the panel and web sizes and with each display
option, against the round-dot images in `internal/formats/testdata/golden`. They're ordinary PNGs, so a change to how
a board looks shows up as a reviewable image in the diff. A frame that doesn't match is written to
`build/golden-failures`. To rewrite the images after an intended change, run:

```sh
go test ./internal/formats -update
```

On GitHub, the board screenshots workflow rewrites them and commits any change to the branch under test.

`go generate ./internal/live` regenerates the protobuf code. It needs `protoc` and the protobuf-go-lite plugin:

```sh
go install github.com/aperturerobotics/protobuf-go-lite/cmd/protoc-gen-go-lite@v0.19.0
```

All eleven native dot fonts are YAFF files in [`internal/font/fonts`](internal/font/fonts). Go embeds and
parses them once at startup using `github.com/davwheat/yaff-go`; there is no font-generation step.
Edit these files directly, or open `../tools/font-builder.html`, import a `.yaff` file, edit its glyphs,
and download the selected font as YAFF. The editor preserves metadata, glyph metrics, comments and
additional labels. It also accepts old JSON exports for migration.

The board adapter supports monochrome, single-character glyphs up to 16 dots wide, with uniform
spacing and a fixed line height. `ascent`, `line-height`, `shift-up`, `right-bearing` and
`default-char` describe the existing rendering geometry. The parser itself
supports the complete YAFF syntax, including codepages, graphemes, legacy syntax and greyscale.

Run `go test ./internal/font ./internal/formats` after editing fonts, and
`node --test ../tools/*.test.cjs` for editor persistence checks. Browser outline fonts and the
upstream LED-matrix library's BDF samples retain their native formats.

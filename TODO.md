# Board improvements

This list covers feedback received between October 16 and December 21, 2026. File paths are relative to `led-board/`
unless stated otherwise. The reference images, videos and fonts named here are in the Downloads folder, not in this
repository.

## To do

### 1. Name the correct end of a dividing train

- [ ] Get the date and time of a Southern train to Hastings that showed the wrong end. None of the trains checked from
  October 16, 2026 divided.

### 2. Remove geographical suffixes from station names

- [ ] Decide whether to do this, and then remove suffixes such as "(Kent)", "(Dorset)", "(Elizabeth Line)" and
  "(T&W Metro)" from destinations and calling points.

The reporter suggests keeping the suffix for Gillingham (Kent) and Gillingham (Dorset), because South Western Railway
still shows it. Apply the change where names are created (`locationName` in `internal/live/display.go`) so that both
boards get it. Identify exceptions by CRS code.

`divisions`, `portionCalls` and `callingPointPages` compare station names, so check that two different stations on one
route can't end up with the same name.

### 3. Show short-platform information

- [ ] Find footage or documentation that shows where this message appears in the Daktronics sequence.

The reporter knows how the Ferrograph boards did this, but not the Daktronics ones. Don't start until there's a
reference to copy.

### 4. Add a Ferrograph board

- [ ] Decide whether to build this board. The reporter has supplied `ferrograph-dmi-text.yaff.txt` and
  `ferrograph-dmi-clock.yaff.txt`.

This needs a new package beside `internal/daktronics`, an entry in `internal/formats`, and reference footage for the
layout and animations.

### 5. Support an SSD1322 OLED display

- [ ] Test `display = "ssd1322"` on a real 256x64 module with a Pi 3B.

The output is in `internal/ssd1322`, and the README describes the wiring and settings. It follows the datasheet and other
drivers, and its tests use a simulated bus, because nobody has tried it on a module. Ask the reporter to confirm that the
module uses 4-wire SPI, and then check these points:

- The picture is the right way up, isn't mirrored, and fills the display with no blank strip at either side. If not, note
  which of `rotate`, `mirror` and `column_offset` fix it, and whether the defaults need to change.
- Text is sharp, with no stray dots, shifted rows or faint lines beside bright text, at the default 10 MHz clock.
- Scrolling is smooth on both boards, without visible tearing, and the board uses little of the Pi's processor.
- The Infotec separator and fades are visible but clearly dimmer than the text, at a `led.brightness` of 60 and lower.
- `led.brightness` changes the display without a restart, and 60 is a sensible default.
- The display turns off when the service stops, and comes back when it starts.
- The service works after it changes to user `daemon`, on both Raspberry Pi OS and the DietPi image.

## Fixed

### Train information

- **Three-way splits (`09efbda`):** both portions that left from the rear were labelled "Rear". The first to leave is now
  "Rear" and later ones are "Middle", with the same rule mirrored at the front. Parts are listed from front to rear. The
  Worldline board shows the calling points of the two destinations that it names.
- **Coach count of the part that runs through (`b1e7550`, `1a049bf`):** Darwin's length at the last call can be wrong. On
  `Y27124` on December 21, 2026, it gave 2 where the allocation had 3. The boards now subtract the coaches left behind
  from the train's length and compare. If the two disagree, they leave out the number: "Front coaches calling at". If a
  count is missing, or another service joins, divides off or links on the way, they use what Darwin gives.
- **Coaches left behind at the front (`ba597c7` in Darwin Browser):** the feed ignored Darwin's `detachFront`, so it said
  "rear" for coaches that a train left from its front. On October 16, 2026, `1V23` from London Waterloo to Yeovil Junction
  left its front 3 coaches at Salisbury. The boards use the end that the feed gives, so they needed no change.
- **Destination order (`7c300f2`):** a dividing train's destinations are named from the front of the train to the rear, the
  same order as its calling points. `1J15` from Birmingham International on November 7, 2026 said "Aberystwyth &
  Pwllheli", although the front 2 coaches were for Pwllheli.
- **Permanent warnings (`5e7cb4b`):** a board with no platform selected showed a warning for any platform, which hid the
  trains at large stations such as London Bridge. It now shows no platform warnings and keeps every train listed.
- **Full stops (`2595fdb`):** delay and cancellation reasons end with a full stop on both boards, unless they already
  end with punctuation.
- **"A" or "An" (`2d1817d`):** both boards choose by the operator name's first letter, with "One" and "Eurostar" as
  exceptions. The Worldline board always wrote "A".
- **CGT (`a5d3e46`):** the Daktronics name is "Catterick G Tesco", not "Cattering Tesco".
- **West Midlands LCD board (`bb50c2c`, `d7e15c8`):** the website's own copy of the split labels, coach count and warning
  rules has the same fixes.

### Infotec board

- **Colon spacing (`4d59beb`):** times had two blank dots before the colon and one after it. They now have one on each
  side. The cause was the width of the colon's cell, not the fonts.
- **Row spacing (`b28eb42`):** the "g" in "Calling at:" no longer touches the formation. The gaps between rows follow the
  real boards for each clock position and scrolling font.
- **Scheduled time (`dc032e6`):** without a platform box, the time starts 3 dots further left, closer to the ordinal. The
  destination hasn't moved.
- **Ordinal suffix (`6d7b01f`):** the first row draws a full-height number with a smaller suffix, such as "1st".
- **Small scrolling text (`9c11f20`):** it uses the 10x5 font instead of 10x4. The compact lower row keeps 10x4.
- **Loading indicator (`9666d63`):** the fill leaves a one-dot gap inside the coach outline. The default brightness is 100
  instead of 50. A saved setting of 50 still applies.
- **Static pages (`ec40014`):** when every information page fits without scrolling, each page rolls up into the next
  instead of fading to a blank row.

### Daktronics board

- **Worldline scrolling (`583d039`):** the message repeats continuously, with a gap of ten spaces, instead of leaving the
  row and pausing.

### Fonts

- **Updated glyphs (`75c72e7`):** `*`, `+`, `-`, `/`, `=` and `\` in the Data Display font, and `/`, `M` and `\` in the
  Infotec 10x4 font.

### Checked, no change needed

- **"Calling at:" fade-in on the Infotec board:** already fixed in `eb724d6`.

# Board improvements to make

Checked items are finished.

This list covers feedback received between October 16 and December 21, 2026. Each item was checked against the code at
commit `70b130f`. File paths are relative to `led-board/` unless stated otherwise.

The reference images, videos and fonts named here are in the Downloads folder, not in this repository. Dot
measurements come from photos taken at an angle, so treat them as accurate to about one dot.

After you change how a board looks, run `go test ./internal/formats -update` and review the golden images.

## Summary

| # | Change | Board | Type |
|---|---|---|---|
| 1 | [Label three-way splits correctly](#1-label-three-way-splits-correctly) | Both | Bug |
| 2 | [Name the correct end of a dividing train](#2-name-the-correct-end-of-a-dividing-train) | Both | Bug, needs feed data |
| 3 | [Stop permanent warnings at busy stations](#3-stop-permanent-warnings-at-busy-stations) | Both | Bug |
| 4 | [End delay and cancellation reasons with a full stop](#4-end-delay-and-cancellation-reasons-with-a-full-stop) | Both | Bug |
| 5 | [Use "An" where the operator name needs it](#5-use-an-where-the-operator-name-needs-it) | Both | Bug |
| 6 | [Correct the name for CGT](#6-correct-the-name-for-cgt) | Daktronics | Bug |
| 7 | [Remove geographical suffixes from station names](#7-remove-geographical-suffixes-from-station-names) | Both | Feature, needs a decision |
| 8 | [Remove the extra dot before the colon in times](#8-remove-the-extra-dot-before-the-colon-in-times) | Infotec | Bug |
| 9 | [Stop "Calling at:" touching the formation](#9-stop-calling-at-touching-the-formation) | Infotec | Layout |
| 10 | [Match the real row spacing](#10-match-the-real-row-spacing) | Infotec | Layout |
| 11 | [Move the scheduled time towards the ordinal](#11-move-the-scheduled-time-towards-the-ordinal) | Infotec | Layout |
| 12 | [Use the 10x5 font for small scrolling text](#12-use-the-10x5-font-for-small-scrolling-text) | Infotec | Font |
| 13 | [Draw a smaller ordinal suffix on the first row](#13-draw-a-smaller-ordinal-suffix-on-the-first-row) | Infotec | Font |
| 14 | [Redraw the loading indicator](#14-redraw-the-loading-indicator) | Infotec | Appearance |
| 15 | [Roll between static information pages](#15-roll-between-static-information-pages) | Infotec | Animation |
| 16 | [Scroll the Worldline text continuously](#16-scroll-the-worldline-text-continuously) | Daktronics | Animation |
| 17 | [Show short-platform information](#17-show-short-platform-information) | Daktronics | Feature, needs research |
| 18 | [Import the updated fonts](#18-import-the-updated-fonts) | Both | Font |
| 19 | [Add a Ferrograph board](#19-add-a-ferrograph-board) | New board | Feature, optional |
| 20 | [Support an SSD1322 OLED display](#20-support-an-ssd1322-oled-display) | Hardware | Feature |

## Train information

### 1. Label three-way splits correctly

- [x] Give each part of a train that divides twice its own label, coach count and place in the order.

Reported for service `Y27124` on December 21, 2026, which leaves portions at Salisbury and then Yeovil Junction:

| Shown | Expected |
|---|---|
| Front **2** coaches: Exeter St Davids | Front **3** coaches: Exeter St Davids |
| **Rear** 2 coaches: Salisbury | **Middle** 3 coaches: Yeovil Junction |
| **Rear** 3 coaches: Yeovil Junction | **Rear** 2 coaches: Salisbury |

- **Labels:** `PortionLabels` in `internal/board/text.go` labels every portion that the feed places at the rear as
  "Rear". Each portion is at the rear when it leaves, so both get the same label. When several portions leave from the
  rear, the first to leave is the rear and the later ones are in the middle. The reverse applies at the front.
- **Order:** `PortionRank` sorts by label, so correct labels also fix the order for a three-way split. With more than
  one middle portion, sort those by position too.
- **Coach count:** the front count comes from `CoachCount` at the train's last calling point. Check what the feed sends
  for this service. If that value is wrong, one option is to subtract the portions from the total: 8 - 2 - 3 = 3.

Add a `PortionLabels` test for `{"rear", "rear"}`. The existing `three-way-split` fixture is a starting point for a
board test. The Worldline variant deliberately shows only two portions, so check which two it keeps after reordering.

### 2. Name the correct end of a dividing train

- [ ] Fix Darwin Browser so that it uses Darwin's `detachFront` for coaches that a train leaves behind.

On October 16, 2026, `1V23` from London Waterloo to Yeovil Junction left its front 3 coaches at Salisbury. Darwin set
`detachFront`, but the feed's `formation_change` said "rear". The fix belongs in `formationChanges` in Darwin Browser's
`internal/storage/gemini_movements.go`. The board needs no change.

- [ ] Get the date and time of a Southern train to Hastings that showed the wrong end. None of the trains checked from
  October 16, 2026 divided.
- [x] Check the report about `1J15` from Birmingham International. The board's labels were correct: the train reverses at
  Shrewsbury, so the front 2 coaches from Birmingham are the ones for Pwllheli.

### 3. Stop permanent warnings at busy stations

- [x] Don't replace the whole board with a platform warning when no platform is selected.

At London Bridge with no platform set, the board is stuck on a warning. With no platform selected, `activeOverrides` in
`internal/live/display.go` accepts a warning for any platform, and a large station nearly always has one active.

Recommended change: when `Options.Platforms` is empty, return no notice. `visitServices` also hides trains at a platform
that has a warning, so keep those trains in the list in this case. Tests in `internal/live/live_test.go` expect
whole-station warnings and need updating. The trade-off is that a small station with no platform selected no longer
shows warnings.

### 4. End delay and cancellation reasons with a full stop

- [x] Add a full stop to a reason that doesn't already end with one.

Neither board adds one. Update `reasonText` in `internal/daktronics/content.go` and `serviceInfo` in
`internal/infotec/content.go`, ideally through one shared helper in `internal/board`. This also covers replacement
buses, terminating trains and the Worldline variant.

### 5. Use "An" where the operator name needs it

- [x] Show "An Elizabeth line service", not "A Elizabeth line service", on the Worldline Daktronics board.

`worldlineInfo` in `internal/daktronics/content.go` always writes "A". The Infotec board has an `article` function, but
it matches four exact names. It misses "Elizabeth line" with a lowercase "l", and the legacy names "East Midlands Trains"
and "Arriva Trains Wales".

Move `article` to `internal/board`, use it on both boards, and choose by first letter with exceptions. "One" and
"Eurostar" start with a vowel but take "A".

### 6. Correct the name for CGT

- [x] In `internal/daktronics/stations.go`, change `"CGT": "Cattering Tesco"` to `"CGT": "Catterick G Tesco"`.

### 7. Remove geographical suffixes from station names

- [ ] Decide whether to do this, and then remove suffixes such as "(Kent)", "(Dorset)", "(Elizabeth Line)" and
  "(T&W Metro)" from destinations and calling points.

The reporter suggests keeping the suffix for Gillingham (Kent) and Gillingham (Dorset), because South Western Railway
still shows it. Apply the change where names are created (`locationName` in `internal/live/display.go`) so that both
boards get it. Identify exceptions by CRS code.

`divisions`, `portionCalls` and `callingPointPages` compare station names, so check that two different stations on one
route can't end up with the same name.

## Infotec layout

These items affect the same code, `geometry` in `internal/infotec/board.go`, so plan them together. "Clock below" means
that the clock has its own row. "Clock beside" means that the clock shares the lower service row, which is the default
with a platform box.

### 8. Remove the extra dot before the colon in times

- [x] Put one blank dot on each side of the colon, instead of two before it and one after it.

Reference: `5x10-1px-gap.png`, which shows the gap in "19:51".

The fonts aren't at fault. `drawTime` in `internal/infotec/render.go` centres each 5-dot digit in a 6-dot cell, which
leaves a blank dot after the digit, and then centres the 1-dot colon in a 3-dot cell. Use a 2-dot cell with the colon at
its left edge, as `compactLayout` already does. The time becomes one dot narrower, so `timeW` changes too. This affects
scheduled and expected times on both rows.

### 9. Stop "Calling at:" touching the formation

- [x] With the clock below and the normal scrolling font, move the formation, separator and lower row down.

The descender of the "g" in "Calling at:" touches the top of the formation because there are no blank rows between them.
These positions fit on a 64-row panel:

| Element | Current first row | Proposed first row |
|---|---|---|
| Calling points | 13 | 13 |
| Formation (11 rows) | 25 | 26 |
| Separator | 37 | 38 |
| Lower service row (10 rows) | 39 | 40 |
| Clock (12 rows) | 52 | 52 |

The lower row's font has a blank top row, so this leaves the requested two blank dots below the separator.

### 10. Match the real row spacing

- [x] Adjust the gaps for each combination of clock position and scrolling font.

References: `InfotecTallSpacing.jpeg` for the clock beside, and `ClockBelow+SmallFont.jpeg` and
`PXL_20240928_172017045.MP.jpg` for the clock below.

The current gaps are in blank rows between font boxes, for a 256x64 panel with a formation:

| Layout | Gap | Current | Target |
|---|---|---|---|
| Clock beside, normal font | First row to calling points | 5 | 4 |
| | Calling points to formation | 11 | 4 |
| | Formation to separator | 1 | 4 |
| Clock beside, small font | First row to calling points | 4 | 2 |
| | Calling points to formation | 5 | 2 |
| | Formation to separator | 5 | The remaining space |
| Clock below, small font | First row to calling points | 0 | 1 |
| | Calling points to formation | 1 | 1 |
| | Formation to separator | 2 | 1 |
| | Separator to lower row | 2 | 1 |

The reporter requested the clock-beside targets, and the clock-below targets come from the photos. In
the photos, the real panel appears to be about 78 rows high rather than 64, so not every gap can match exactly.

### 11. Move the scheduled time towards the ordinal

- [x] Without a platform box, move the scheduled time about 3 dots left and leave the destination where it is.

Reference: `PXL_20240928_172017045.MP.jpg`. The real board starts the time about 21 dots from the left edge and the
destination at about 55. This board starts the time at 24 and the destination at 55. In `newGeometry`, change `stdX` from
23 to about 20 without changing `destX`. The widest ordinal, "2nd", is 17 dots wide, so it still fits. Check the
platform-number prefix separately, because its column has a different width.

### 12. Use the 10x5 font for small scrolling text

- [x] Change `infoFace` in `internal/infotec/board.go` from `Infotec10x4` to `Infotec10x5` when small scrolling text is on.

The lower service row already uses 10x5 when the clock is below, but the scrolling text still uses 10x4.
`PlatformZoneReference.jpeg` shows the wider font for scrolling text even with a platform box, while the lower row beside
the clock uses the narrower one. Keep 10x4 for that compact row. Update the `small_scrolling_text` description in
`README.md`.

### 13. Draw a smaller ordinal suffix on the first row

- [x] In "1st" on the first row, keep the full-height "1" and draw a shorter "st".

Reference: `PXL_20240928_172017045.MP.jpg`. The reporter's older photos show the small suffix without a formation too, so
apply it to every layout without a platform box. `drawRow` draws the whole prefix in one font, so split the number from
the suffix and align their baselines.

### 14. Redraw the loading indicator

- [x] Leave a one-dot gap between the loading fill and the coach's sides and floor.
- [x] Change the default `loading_brightness` from 50 to 100.

References: `LoadingIndicator.jpeg` and `PlatformZoneReference.jpeg`. On the real board, the fill is a solid block as
bright as the outline, with a dark border around it. This board fills the coach from edge to edge at half brightness.

Change `drawFormationContents` in `internal/infotec/formation.go`. Scale the fill to the reduced height, and keep at
least one dot of width for the narrow coaches of a long train. Update the default in the command-line flag, website,
management UI and `README.md`.

### 15. Roll between static information pages

- [x] When every information page fits without scrolling, roll from one to the next as the lower service row does.

An example is "Calling at: ... only." followed by "A Southern service formed of 3 coaches." Each page currently fades
out, leaves the row blank for half a second, and then the next one rises. On the real board, the old page moves up and
out as the new page moves in. Change `internal/infotec/scroll.go`, and keep the existing behaviour if any page scrolls.

## Daktronics board

### 16. Scroll the Worldline text continuously

- [x] Let the start of the message follow its end across the row, without clearing the row first.

Reference: `207943-2b1ba28d7d76c829992f911deea71768.mp4`. In the video, "Calling at Charing Cross only." enters from the
right while "No onboard toilets." is still leaving. The gap before the message repeats is wider than the gap between its
sentences, at roughly a third of the row.

`internal/daktronics/scroll.go` instead scrolls the whole message off, pauses for a second and starts again. Add a
looping mode for the Worldline variant that draws two copies of the text. Decide what happens when the message changes
partway through, and check rendering time on a Pi Zero 2 W.

### 17. Show short-platform information

- [ ] Find footage or documentation that shows where this message appears in the Daktronics sequence.

The reporter knows how the Ferrograph boards did this, but not the Daktronics ones. Don't start until there's a
reference to copy.

## Fonts

### 18. Import the updated fonts

- [x] Replace the changed glyphs in `internal/font/fonts/data-display-text.yaff` from `data-display-text.yaff.txt`.
  The changed characters are `*`, `+`, `-`, `/`, `=` and `\`.
- [x] Replace the changed glyphs in `internal/font/fonts/infotec-10x4.yaff` from `infotec-10x4.yaff.txt`. The changed
  characters are `/`, `M` and `\`. Keep the name "Infotec 10x4", because the supplied file calls it "Small main row".

References: `daktronics-slash.png` for the slash in "Portsmouth S/S", and `hxx-daktronics.jpg` for the asterisks in
"\*\*\* Train now departing \*\*\*".

The new `*`, `+`, `/`, `=` and `\` in the Data Display font are 5 dots wide instead of 3, so check that abbreviated names
containing a slash still fit. `hxx-daktronics.jpg` is a watermarked stock photo, so don't commit it.

### 19. Add a Ferrograph board

- [ ] Decide whether to build this board. The reporter has supplied `ferrograph-dmi-text.yaff.txt` and
  `ferrograph-dmi-clock.yaff.txt`.

This needs a new package beside `internal/daktronics`, an entry in `internal/formats`, and reference footage for the
layout and animations.

## Hardware

### 20. Support an SSD1322 OLED display

- [ ] Add an output for a 256x64 SSD1322 OLED, for use with a Pi 3B.

The resolution matches the LED panels, so the layouts don't need to change. Implement `frame.Display` in a new package,
convert the frame to the display's 16 grey levels, and add a value to the `-display` option. Before you start, confirm
that the module uses SPI, which the reporter wasn't sure about, and check that the bus can keep up with scrolling text.

## Already done

These points from the same feedback need no more work:

- **"Calling at:" fade-in on the Infotec board:** fixed in commit `eb724d6`.
- **10x5 font on the lower service row with the clock below:** already in use. Item 12 covers the scrolling text.
- **Revised "T" in the small Infotec font, and the updated large font:** confirmed as imported in the conversation on
  October 16, 2026.

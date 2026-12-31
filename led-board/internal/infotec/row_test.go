package infotec

import (
	"testing"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/frame"
)

func litColumn(f *frame.Frame, x int) bool {
	for y := range f.H {
		if f.At(x, y) != frame.Black {
			return true
		}
	}
	return false
}

func TestTimeColonHasOneBlankDotEachSide(t *testing.T) {
	for _, face := range []*font.Face{font.InfotecRegular, font.Infotec10x5} {
		b := newTestBoard(t)
		f := frame.New(40, 12)
		b.drawTime(f, face, 0, 0, "0000", board.Clip{X1: f.W, Y1: f.H}, board.White)
		for x := range b.geo.timeW {
			want := x != 5 && x != 11 && x != 13 && x != 19 && x != 25
			if got := litColumn(f, x); got != want {
				t.Errorf("%d-dot face: column %d lit = %v, want %v", face.Height, x, got, want)
			}
		}
		if litColumn(f, b.geo.timeW) {
			t.Errorf("%d-dot face: the time is wider than timeW", face.Height)
		}
	}
}

func TestFirstRowDrawsOrdinalSuffixSmaller(t *testing.T) {
	number, suffix := font.InfotecRegular, font.Infotec10x4
	for _, tc := range []struct{ prefix, number, suffix string }{
		{"1st", "1", "st"}, {"2nd", "2", "nd"}, {"12th", "12", "th"},
		{"1.", "1.", ""}, {"Pl 1", "Pl 1", ""}, {"Pl 10A", "Pl 10A", ""}, {"", "", ""},
	} {
		b := newTestBoard(t)
		got, want := frame.New(60, 14), frame.New(60, 14)
		clip := board.Clip{X1: got.W, Y1: got.H}
		b.drawRow(got, &rowScene{prefix: tc.prefix}, &geometry{w: got.W, h: got.H, ch: 6, prefixW: 40}, prefixFaces{number, suffix}, number, 0, clip, board.White)
		x := board.DrawText(want, number, 0, 0, tc.number, board.White, clip)
		board.DrawText(want, suffix, x, number.Baseline-suffix.Baseline, tc.suffix, board.White, clip)
		if !got.Equal(want) {
			t.Errorf("%q isn't drawn as a full-height %q and a smaller %q on one baseline", tc.prefix, tc.number, tc.suffix)
		}
	}
}

func TestLowerRowDrawsOrdinalInOneFace(t *testing.T) {
	for _, details := range []bool{false, true} {
		b := newTestBoard(t)
		g := b.geometry(details)
		if faces := g.lowerPrefixFaces(); faces.number != faces.suffix {
			t.Errorf("formation %v: the lower row's prefix mixes faces", details)
		}
	}
}

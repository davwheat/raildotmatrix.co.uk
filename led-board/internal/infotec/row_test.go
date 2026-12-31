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

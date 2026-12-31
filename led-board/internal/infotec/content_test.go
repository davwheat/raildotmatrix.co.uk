package infotec

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/fixtures"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

// The train leaves its rear coaches at Gatwick Airport for Bognor Regis, and then the rear of what's left at
// Horsham for Littlehampton.
func TestCallingPointPagesForATrainThatDividesTwiceFromTheRear(t *testing.T) {
	view := fixtures.Steps("three-way-split")[0]
	s := &view.Services[0]
	gatwick, horsham := &s.CallPoints[0], &s.CallPoints[1]
	littlehampton, bognor := horsham.Divides[0], horsham.Divides[1]
	littlehampton.Position, bognor.Position = "rear", "rear"
	gatwick.Divides, horsham.Divides = []model.Portion{bognor}, []model.Portion{littlehampton}
	horsham.Length = 3

	var got []string
	for _, p := range (&Board{cfg: Config{Zone: time.UTC}}).callingPointPages(s) {
		terminus, _, _ := strings.Cut(p.points[len(p.points)-1], " (")
		got = append(got, p.prefix+" "+terminus)
	}
	want := []string{"Front 3 coaches: Horsham", "Middle 4 coaches: Littlehampton", "Rear 2 coaches: Bognor Regis"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("pages = %q, want %q", got, want)
	}
}

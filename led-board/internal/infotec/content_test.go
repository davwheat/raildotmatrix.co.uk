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

func TestServiceInfoEndsReasonsWithAFullStop(t *testing.T) {
	s := &model.Service{TOC: "Southern", Cancelled: true, CancelReason: "This is due to a fault on this train"}
	if got, want := serviceInfo(s), "A Southern service. This is due to a fault on this train."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	s.TerminatesHere, s.Origins = true, []model.Location{{Name: "Brighton"}}
	if got, want := serviceInfo(s), "Southern service. This is the service from Brighton. This is due to a fault on this train."; got != want {
		t.Errorf("terminating: got %q, want %q", got, want)
	}
}

func TestServiceInfoNamesTheOperatorWithTheRightArticle(t *testing.T) {
	for _, tt := range []struct{ toc, want, terminating string }{
		{"Elizabeth line", "An Elizabeth line service formed of 9 coaches.", "Elizabeth line service. This is the service from Brighton."},
		{"One", "A One service formed of 9 coaches.", "One service. This is the service from Brighton."},
		{"", "A service formed of 9 coaches.", "This is the service from Brighton."},
	} {
		now := time.Now()
		s := &model.Service{TOC: tt.toc, Length: 9, Scheduled: now, Estimated: &now, Origins: []model.Location{{Name: "Brighton"}}}
		if got := serviceInfo(s); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
		s.TerminatesHere = true
		if got := serviceInfo(s); got != tt.terminating {
			t.Errorf("terminating: got %q, want %q", got, tt.terminating)
		}
	}
}

package board

import (
	"testing"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

func TestDisruptionReasonIsASentence(t *testing.T) {
	scheduled := time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)
	for _, tt := range []struct{ name, reason, want string }{
		{"no reason", "", ""},
		{"a blank reason", " \n", ""},
		{"no full stop", "This is due to a fault on this train", "This is due to a fault on this train."},
		{"trailing whitespace", "This is due to a fault on this train ", "This is due to a fault on this train."},
		{"a full stop", "This is due to a fault on this train.", "This is due to a fault on this train."},
		{"a full stop and trailing whitespace", "This is due to a fault on this train. ", "This is due to a fault on this train."},
		{"an exclamation mark", "Mind the gap!", "Mind the gap!"},
		{"a question mark", "Going anywhere nice?", "Going anywhere nice?"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cancelled := &model.Service{Cancelled: true, CancelReason: tt.reason, DelayReason: "Not this"}
			if got := DisruptionReason(cancelled); got != tt.want {
				t.Errorf("cancelled: got %q, want %q", got, tt.want)
			}
			delayed := &model.Service{CancelReason: "Not this", DelayReason: tt.reason}
			if got := DisruptionReason(delayed); got != tt.want {
				t.Errorf("delayed: got %q, want %q", got, tt.want)
			}
		})
	}
	onTime := &model.Service{Scheduled: scheduled, Estimated: &scheduled, CancelReason: "Not this", DelayReason: "Not this"}
	if got := DisruptionReason(onTime); got != "" {
		t.Errorf("on time: got %q, want nothing", got)
	}
}

func TestOperatorService(t *testing.T) {
	for _, tt := range []struct{ toc, want string }{
		{"Southern", "A Southern service"},
		{"Elizabeth line", "An Elizabeth line service"},
		{"Elizabeth Line", "An Elizabeth Line service"},
		{"Avanti West Coast", "An Avanti West Coast service"},
		{"East Midlands Railway", "An East Midlands Railway service"},
		{"East Midlands Trains", "An East Midlands Trains service"},
		{"Arriva Trains Wales", "An Arriva Trains Wales service"},
		{"Island Line", "An Island Line service"},
		{"One", "A One service"},
		{"Eurostar", "A Eurostar service"},
		{"c2c", "A c2c service"},
		{" Island Line ", "An Island Line service"},
		{"", "A service"},
		{" ", "A service"},
	} {
		if got := OperatorService(tt.toc); got != tt.want {
			t.Errorf("OperatorService(%q) = %q, want %q", tt.toc, got, tt.want)
		}
	}
}

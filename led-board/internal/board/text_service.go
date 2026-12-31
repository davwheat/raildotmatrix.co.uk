package board

import (
	"strings"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

// DisruptionReason is why a train is cancelled or delayed, or empty. The feed sends reasons without a full
// stop, which the real boards show.
func DisruptionReason(s *model.Service) string {
	reason := ""
	switch {
	case s.Cancelled:
		reason = s.CancelReason
	case s.Delayed():
		reason = s.DelayReason
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || strings.ContainsAny(reason[len(reason)-1:], ".!?") {
		return reason
	}
	return reason + "."
}

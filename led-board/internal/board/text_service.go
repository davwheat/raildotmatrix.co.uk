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

// OperatorService opens a sentence about an operator's train: "A Southern service", or "A service" when nothing
// names the operator.
func OperatorService(toc string) string {
	toc = strings.TrimSpace(toc)
	if toc == "" {
		return "A service"
	}
	return article(toc) + " " + toc + " service"
}

func article(name string) string {
	first, _, _ := strings.Cut(strings.ToLower(name), " ")
	// These open with a consonant sound: "wun" and "yoo".
	if first == "one" || first == "eurostar" {
		return "A"
	}
	if strings.ContainsAny(first[:1], "aeiou") {
		return "An"
	}
	return "A"
}

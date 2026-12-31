package daktronics

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/board"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/font"
	"github.com/davwheat/raildotmatrix.co.uk/led-board/internal/model"
)

// row is one train's line as the board shows it, derived once per view so that ticks only copy strings.
type row struct {
	id     string
	prefix string
	std    string
	// pages are the destination texts a later train cycles through every three seconds: each destination with
	// its ", " or " & " suffix, as TrainService.tsx builds them.
	pages []string
	// line1 and line2 are the first train's destinations as one wrapped text; line2 is empty unless the text
	// needs the "triple line" layout. line2Lead is drawn in the scheduled-time column beside line2.
	line1, line2, line2Lead string
	etd                     string
	// centred replaces the columns with one centred text: the warning's first line as the pinwheel wipes it.
	centred string
}

// page is one screen of the information row: a prefix that drops in at the right edge, then the text that
// scrolls behind it. A page that holds stays still at the left edge when its text fits the row.
type page struct {
	prefix, text string
	hold         bool
}

// content is everything derived from a view that the renderer reads.
type content struct {
	rows  []row
	pages []page
	// lower is how many trains after the first the lower row cycles through.
	lower   int
	warning [3]string
}

func (b *Board) derive(v model.View) content {
	var c content
	c.warning = warningLines(v.Notice, b.warningPlatform(v))
	// The real board shows later trains in order only while each destination fits on its one line, so a train
	// that doesn't fit also hides every train after it.
	lowerFits := true
	for i := range min(len(v.Services), b.cfg.ServiceCount) {
		s := &v.Services[i]
		r := row{
			id:     s.ID,
			prefix: b.cfg.RowPrefix.Text(i, s.Platform, b.cfg.OrdinalFormat),
			std:    b.std(s),
			etd:    s.ETD(b.cfg.Zone),
			pages:  destinationPages(s, b.cfg.WorldlinePowered),
		}
		if i == 0 {
			if b.cfg.WorldlinePowered && len(r.pages) == 2 {
				r.line1, r.line2Lead, r.line2 = r.pages[0], "and", strings.TrimPrefix(r.pages[1], "and ")
			} else {
				r.line1, r.line2 = b.wrapDestination(strings.Join(r.pages, ""), r.etd)
			}
			c.pages = b.infoPages(s)
		} else if !b.cfg.PageDestinations {
			r.pages = []string{joinDestinations(r.pages, b.cfg.WorldlinePowered)}
			lowerFits = lowerFits && font.Text.Width(r.pages[0]) <= b.geo.destWidth(r.etd)
		}
		if i > 0 && lowerFits {
			c.lower++
		}
		c.rows = append(c.rows, r)
	}
	return c
}

func joinDestinations(pages []string, worldline bool) string {
	if worldline {
		return strings.Join(pages, " ")
	}
	return strings.Join(pages, "")
}

// std is the scheduled-time column, which the real board fills with "BUS" for a replacement bus and leaves the
// time to the expected-time column.
func (b *Board) std(s *model.Service) string {
	if s.Bus && !b.cfg.WorldlinePowered {
		return "BUS"
	}
	return s.STD(b.cfg.Zone)
}

func destinationPages(s *model.Service, upper bool) []string {
	pages := make([]string, 0, len(s.Destinations))
	if s.TerminatesHere && !upper {
		return []string{"TERMINATES"}
	}
	if upper && len(s.Destinations) > 1 {
		return worldlineSplitPages(s)
	}
	for i, d := range s.Destinations {
		name := stationName(d.CRS, d.Name)
		if upper {
			name = strings.ToUpper(name)
		}
		switch remaining := len(s.Destinations) - i; {
		case remaining == 2:
			name += " & "
		case remaining > 2:
			name += ", "
		}
		pages = append(pages, name)
	}
	return pages
}

// worldlineDestinations are the destinations that the Worldline board has room to name: the first two, unless that
// leaves out where the train itself goes.
func worldlineDestinations(s *model.Service) []model.Location {
	if len(s.Destinations) <= 2 || len(s.CallPoints) == 0 {
		return s.Destinations[:min(2, len(s.Destinations))]
	}
	terminus := s.CallPoints[len(s.CallPoints)-1].Name
	own := slices.IndexFunc(s.Destinations, func(d model.Location) bool { return d.Name == terminus })
	return []model.Location{s.Destinations[0], s.Destinations[max(1, own)]}
}

// worldlineSplitPages names two destinations of a dividing train, the second after "and".
func worldlineSplitPages(s *model.Service) []string {
	named := worldlineDestinations(s)
	first := strings.ToUpper(stationName(named[0].CRS, named[0].Name))
	second := strings.ToUpper(stationName(named[1].CRS, named[1].Name))
	return []string{first, "and " + second}
}

// wrapDestination splits the first train's destination text the way the browser wraps it: the first line is
// limited to the destination column, and a second line may run under the ETD column to the board's edge. Lines
// break at spaces and after hyphens, and a word that fits no line is clipped where it stands rather than broken.
func (b *Board) wrapDestination(text, etd string) (line1, line2 string) {
	width := b.geo.destWidth(etd)
	if font.Text.Width(text) <= width {
		return text, ""
	}
	fit := 0
	for _, end := range lineBreaks(text) {
		if font.Text.Width(text[:end]) > width && fit > 0 {
			break
		}
		fit = end
	}
	return text[:fit], strings.TrimPrefix(text[fit:], " ")
}

// lineBreaks lists the lengths of text that a line may end at: before each space, after each hyphen, and at the
// end.
func lineBreaks(text string) []int {
	var ends []int
	for i, r := range text {
		switch r {
		case ' ':
			ends = append(ends, i)
		case '-':
			ends = append(ends, i+1)
		}
	}
	return append(ends, len(text))
}

func (b *Board) infoPages(s *model.Service) []page {
	if b.cfg.WorldlinePowered {
		return []page{{text: worldlineInfo(s)}}
	}
	if s.TerminatesHere {
		return []page{{text: b.arrivalInfo(s), hold: true}}
	}
	if s.Bus {
		return busInfo(s)
	}
	pages := []page{{prefix: infoPrefix(s), text: serviceInfo(s)}}
	for _, cp := range callingPointPages(s) {
		pages = append(pages, page{prefix: cp.prefix + ":", text: " " + joinCalls(cp.points, false)})
	}
	return pages
}

// busInfo is the real board's message for a replacement bus, which names neither the operator nor the coaches.
func busInfo(s *model.Service) []page {
	var pages []page
	if reason := board.DisruptionReason(s); reason != "" {
		pages = append(pages, page{text: reason})
	}
	calls := make([]string, len(s.CallPoints))
	for i, cp := range s.CallPoints {
		calls[i] = cp.Name
	}
	return append(pages, page{prefix: "A replacement bus will be calling at:", text: " " + joinCalls(calls, false)})
}

func infoPrefix(s *model.Service) string {
	if s.TOC == "" {
		return "A"
	}
	return s.TOC
}

// arrivalInfo is the real board's message for a terminating train, which names neither the operator nor the
// coaches. The time is the train's departure from its origin.
func (b *Board) arrivalInfo(s *model.Service) string {
	text := "This is the service from " + board.CombineNames(s.Origins) + "."
	if len(s.Origins) > 0 && s.Origins[0].Departs != nil {
		text = "This is the " + s.Origins[0].Departs.In(b.cfg.Zone).Format("15:04") + " from " + board.CombineNames(s.Origins) + "."
	}
	if reason := board.DisruptionReason(s); reason != "" {
		text += " " + reason
	}
	return text
}

// serviceInfo mirrors getServiceInfo in TrainServiceAdditionalInfo.tsx: the operator name is supplied by the
// prefix, so the text opens mid-sentence.
func serviceInfo(s *model.Service) string {
	parts := []string{" service."}
	if s.Length > 0 {
		parts = append(parts, "Formed of "+strconv.Itoa(s.Length)+" coaches.")
	}
	if reason := board.DisruptionReason(s); reason != "" {
		parts = append(parts, reason)
	}
	return strings.Join(parts, " ")
}

func worldlineInfo(s *model.Service) string {
	var parts []string
	for _, cp := range worldlineCallingPages(s) {
		parts = append(parts, cp.prefix+" "+joinCalls(cp.points, true))
	}
	switch {
	case s.TerminatesHere:
		parts = append(parts, board.OperatorService(s.TOC)+".", "This is the service from "+board.CombineNames(s.Origins)+".")
	case s.Length > 0:
		parts = append(parts, board.OperatorService(s.TOC)+" which has "+strconv.Itoa(s.Length)+" coaches.")
	default:
		parts = append(parts, board.OperatorService(s.TOC)+".")
	}
	if reason := board.DisruptionReason(s); reason != "" {
		parts = append(parts, reason)
	}
	return strings.Join(parts, " ")
}

// worldlineCallingPages lists the calling points for the two destinations that worldlineSplitPages names. The rest
// are left out, as those are.
func worldlineCallingPages(s *model.Service) []callingPage {
	pages := callingPointPages(s)
	if len(pages) <= 2 {
		return pages
	}
	named := worldlineDestinations(s)
	other := slices.IndexFunc(pages, func(p callingPage) bool {
		terminus := p.points[len(p.points)-1]
		return !p.own && slices.ContainsFunc(named, func(d model.Location) bool { return d.Name == terminus })
	})
	if other == -1 {
		other = slices.IndexFunc(pages, func(p callingPage) bool { return !p.own })
	}
	var kept []callingPage
	for i, p := range pages {
		if p.own || i == other {
			kept = append(kept, p)
		}
	}
	return kept
}

type callingPage struct {
	prefix string
	// own is set on the page for the train's own part when portions divide from it.
	own    bool
	points []string
}

// callingPointPages lists the calling points of each portion of a train, as the web board does: the whole
// train's calls first, then each portion's calls from the point it divides.
func callingPointPages(s *model.Service) []callingPage {
	if s.TerminatesHere {
		return nil
	}
	all := make([]string, len(s.CallPoints))
	for i, cp := range s.CallPoints {
		all[i] = cp.Name
	}
	var portions []model.Portion
	var pages []callingPage
	for i, cp := range s.CallPoints {
		for _, p := range cp.Divides {
			calls := append([]string{}, all[:i+1]...)
			for j, pc := range p.CallPoints {
				if j == 0 && pc.Name == cp.Name {
					continue
				}
				calls = append(calls, pc.Name)
			}
			portions = append(portions, p)
			pages = append(pages, callingPage{points: calls})
		}
	}
	if len(pages) == 0 {
		return []callingPage{{prefix: "Calling at", points: all}}
	}
	positions := make([]string, len(portions))
	for i, p := range portions {
		positions[i] = p.Position
	}
	own, labels := board.PortionLabels(positions)
	for i := range pages {
		pages[i].prefix = coaches(labels[i], portions[i].Length)
	}
	parts := append([]callingPage{{prefix: coaches(own, s.CallPoints[len(s.CallPoints)-1].Length), points: all, own: true}}, pages...)
	ordered := make([]callingPage, 0, len(parts))
	for _, part := range board.PortionOrder(positions) {
		ordered = append(ordered, parts[part])
	}
	return ordered
}

func coaches(position string, length int) string {
	if length > 0 {
		return position + " " + strconv.Itoa(length) + " coaches calling at"
	}
	return position + " coaches calling at"
}

// joinCalls formats calling points as CallingPoint in CallingPoints.tsx does: comma separated and ending in a
// full stop, with the last one in capitals; the Worldline variant instead joins the last two with "and", and
// says "only" after a single calling point.
func joinCalls(points []string, worldline bool) string {
	if worldline && len(points) == 1 {
		return points[0] + " only."
	}
	var sb strings.Builder
	for i, p := range points {
		last := i == len(points)-1
		switch {
		case last && !worldline:
			sb.WriteString(strings.ToUpper(p))
			sb.WriteString(".")
		case last:
			sb.WriteString(p)
			sb.WriteString(".")
		case worldline && i == len(points)-2:
			sb.WriteString(p)
			sb.WriteString(" and ")
		default:
			sb.WriteString(p)
			sb.WriteString(", ")
		}
	}
	return sb.String()
}

func (b *Board) warningPlatform(v model.View) string {
	if !b.cfg.WarningPlatform {
		return ""
	}
	return v.NoticePlatform
}

// warningLines names platform in place of "this station" when it's set.
func warningLines(n model.Notice, platform string) [3]string {
	switch {
	case n == model.NotForPublicUse && platform != "":
		return [3]string{"PLEASE STAND CLEAR", "The next train at platform " + platform, "is not for public use"}
	case n == model.NotForPublicUse:
		return [3]string{"PLEASE STAND CLEAR", "The next train is not", "for public use"}
	case platform != "":
		return [3]string{"PLEASE STAND CLEAR", "The next train is not scheduled", "to call at platform " + platform}
	}
	return [3]string{"PLEASE STAND CLEAR", "The next train is not scheduled", "to call at this station"}
}

func clockDigits(now time.Time, zone *time.Location) [8]byte {
	var d [8]byte
	now.In(zone).AppendFormat(d[:0], "15:04:05")
	return d
}

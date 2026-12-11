package dc

import (
	"fmt"
	"strings"
)

// Render draws the rack as plain ASCII text, width characters wide.
// you is the unit id of the device doing the drawing, so it can be
// marked "(you)".
func Render(s State, you, width int) string {
	if width < 34 {
		width = 34
	}
	if width > 72 {
		width = 72
	}
	inner := width - 4 // space between "| " and " |"
	var b strings.Builder
	rule := "+" + strings.Repeat("-", width-2) + "+\n"
	heavy := "+" + strings.Repeat("=", width-2) + "+\n"
	line := func(text string) {
		if len(text) > inner {
			text = text[:inner]
		}
		b.WriteString("| " + text + strings.Repeat(" ", inner-len(text)) + " |\n")
	}
	split := func(left, right string) {
		gap := inner - len(left) - len(right)
		if gap < 1 {
			gap = 1
		}
		line(left + strings.Repeat(" ", gap) + right)
	}

	b.WriteString(rule)
	split("POCKET DATA CENTER", fmt.Sprintf("%d unit%s", len(s.Units), plural(len(s.Units))))
	if s.Title == "" { // a state written by hand, the way earlier pages did
		s.Title = "count primes below " + Commas(s.N)
		s.Detail = fmt.Sprintf("in %d chunks of %s numbers", s.Chunks, Commas(s.ChunkSize))
	}
	for i, l := range wrapWords("job: "+s.Title, inner) {
		if i > 0 {
			l = "     " + l
		}
		line(l)
	}
	line(s.Detail)
	b.WriteString(rule)

	barWidth := inner - 6
	for i, u := range s.Units {
		name := u.Name
		if u.ID == you {
			name += " (you)"
		}
		status := "[IDLE]"
		switch {
		case u.SitOut:
			status = "[SAT OUT]"
		case !u.Online:
			status = "[OFFLINE]"
		case u.Busy > 0:
			status = "[BUSY]"
		}
		split(fmt.Sprintf("U%d  %s", i+1, name), status)
		share := 0.0
		if s.Done > 0 {
			share = float64(u.Done) * 100 / float64(s.Done)
		}
		noun := s.Noun
		if noun == "" {
			noun = "chunks"
		}
		line(fmt.Sprintf("    share %5.1f%%  %5.1f %s/s  %d done", share, u.Rate, noun, u.Done))
		line("    " + Bar(u.Done, s.Chunks, barWidth))
		b.WriteString(rule)
	}
	if len(s.Units) == 0 {
		line("(no units yet)")
		b.WriteString(rule)
	}

	b.WriteString(heavy)
	noun := s.Noun
	if noun == "" {
		noun = "chunks"
	}
	split("ALL", fmt.Sprintf("%d/%d %s", s.Done, s.Chunks, noun))
	line(fmt.Sprintf("throughput %.1f %s/s", throughput(s), noun))
	line("    " + Bar(s.Done, s.Chunks, barWidth))
	for _, l := range resultLines(s) {
		line(l)
	}
	if s.Error != "" {
		for _, l := range wrapWords("stopped: "+s.Error, inner) {
			line(l)
		}
	}
	switch {
	case s.Error != "":
		line(fmt.Sprintf("stopped after %.1f s", s.Seconds))
	case s.Finished:
		line(fmt.Sprintf("done in %.1f s", s.Seconds))
	case s.Running:
		line(fmt.Sprintf("running... %.1f s", s.Seconds))
	default:
		line("waiting for start")
	}
	b.WriteString(rule)
	return b.String()
}

// throughput is the combined speed of every unit, in chunks per second.
func throughput(s State) float64 {
	sum := 0.0
	for _, u := range s.Units {
		sum += u.Rate
	}
	return sum
}

// Bar draws a progress bar like [####......] for done out of total.
func Bar(done, total, width int) string {
	if width < 3 {
		width = 3
	}
	cells := width - 2
	filled := 0
	if total > 0 {
		filled = done * cells / total
	}
	if filled > cells {
		filled = cells
	}
	return "[" + strings.Repeat("#", filled) + strings.Repeat(".", cells-filled) + "]"
}

// Commas writes 1234567 as 1,234,567.
func Commas(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	var out []byte
	for i := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// wrapWords breaks text into lines of at most width characters, at
// spaces where it can.
func wrapWords(text string, width int) []string {
	var out []string
	cur := ""
	for _, w := range strings.Fields(text) {
		for len(w) > width {
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			out = append(out, w[:width])
			w = w[width:]
		}
		switch {
		case cur == "":
			cur = w
		case len(cur)+1+len(w) <= width:
			cur += " " + w
		default:
			out = append(out, cur)
			cur = w
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

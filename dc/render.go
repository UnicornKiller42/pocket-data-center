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
	line("job: count primes below " + Commas(s.N))
	line(fmt.Sprintf("in %d chunks of %s numbers", s.Chunks, Commas(s.ChunkSize)))
	b.WriteString(rule)

	barWidth := inner - 6
	for i, u := range s.Units {
		name := u.Name
		if u.ID == you {
			name += " (you)"
		}
		status := "[IDLE]"
		switch {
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
		line(fmt.Sprintf("    share %5.1f%%  %5.1f chunks/s  %d done", share, u.Rate, u.Done))
		line("    " + Bar(u.Done, s.Chunks, barWidth))
		b.WriteString(rule)
	}
	if len(s.Units) == 0 {
		line("(no units yet)")
		b.WriteString(rule)
	}

	b.WriteString(heavy)
	split("ALL", fmt.Sprintf("%d/%d chunks", s.Done, s.Chunks))
	line("    " + Bar(s.Done, s.Chunks, barWidth))
	line("primes found: " + Commas(s.Total))
	switch {
	case s.Finished && s.Known > 0 && s.Known == s.Total:
		line("known answer: " + Commas(s.Known) + "  [MATCH]")
	case s.Finished && s.Known > 0:
		line("known answer: " + Commas(s.Known) + "  [WRONG]")
	case s.Known > 0:
		line("known answer: " + Commas(s.Known))
	}
	switch {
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

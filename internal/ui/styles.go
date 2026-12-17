package ui

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// Adaptive color palette designed to stay crisp and minimal on both dark and
// light terminals.
var (
	colorPrimary = lipgloss.AdaptiveColor{Light: "#0369A1", Dark: "#38BDF8"}
	colorText    = lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F3F4F6"}
	colorMuted   = lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	colorSubtle  = lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#4B5563"}
	colorBorder  = lipgloss.AdaptiveColor{Light: "#D1D5DB", Dark: "#374151"}
	colorFocus   = lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}
	colorSelBg   = lipgloss.AdaptiveColor{Light: "#F3F4F6", Dark: "#1F2937"}

	colorGradeHigh = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#4ADE80"}
	colorGradeMid  = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FACC15"}
	colorGradeLow  = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}

	colorWarn  = lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	colorError = lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
)

type styles struct {
	appTitle       lipgloss.Style
	sectionTitle   lipgloss.Style
	text           lipgloss.Style
	bold           lipgloss.Style
	muted          lipgloss.Style
	subtle         lipgloss.Style
	accent         lipgloss.Style
	warn           lipgloss.Style
	err            lipgloss.Style
	card           lipgloss.Style
	loginCard      lipgloss.Style
	bannerWarn     lipgloss.Style
	bannerErr      lipgloss.Style
	demoBadge      lipgloss.Style
	closedBadge    lipgloss.Style
	formativeBadge lipgloss.Style
	footer         lipgloss.Style
	cursor         lipgloss.Style
	selectedRow    lipgloss.Style
	pillBox        lipgloss.Style
	feedback       lipgloss.Style
}

func defaultStyles() styles {
	return styles{
		appTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(colorPrimary),
		sectionTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(colorText),
		text: lipgloss.NewStyle().
			Foreground(colorText),
		bold: lipgloss.NewStyle().
			Bold(true).
			Foreground(colorText),
		muted: lipgloss.NewStyle().
			Foreground(colorMuted),
		subtle: lipgloss.NewStyle().
			Foreground(colorSubtle),
		accent: lipgloss.NewStyle().
			Foreground(colorPrimary),
		warn: lipgloss.NewStyle().
			Foreground(colorWarn),
		err: lipgloss.NewStyle().
			Foreground(colorError),
		card: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(0, 1),
		loginCard: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorBorder).
			Padding(1, 2),
		bannerWarn: lipgloss.NewStyle().
			Foreground(colorWarn).
			Border(lipgloss.NormalBorder(), false, false, false, true).
			BorderForeground(colorWarn).
			PaddingLeft(1),
		bannerErr: lipgloss.NewStyle().
			Foreground(colorError).
			Border(lipgloss.NormalBorder(), false, false, false, true).
			BorderForeground(colorError).
			PaddingLeft(1),
		demoBadge: lipgloss.NewStyle().
			Foreground(colorPrimary).
			Bold(true),
		closedBadge: lipgloss.NewStyle().
			Foreground(colorWarn),
		formativeBadge: lipgloss.NewStyle().
			Foreground(colorMuted).
			Italic(true),
		footer: lipgloss.NewStyle().
			Foreground(colorMuted),
		cursor: lipgloss.NewStyle().
			Bold(true).
			Foreground(colorFocus),
		selectedRow: lipgloss.NewStyle().
			Background(colorSelBg),
		pillBox: lipgloss.NewStyle().
			Foreground(colorText),
		feedback: lipgloss.NewStyle().
			Foreground(colorMuted).
			Italic(true),
	}
}

// gradeColor returns the terminal-adaptive color for an Ontario grade:
// >= 80% green, 70-79.9% yellow, < 70% red.
func gradeColor(pct float64) lipgloss.AdaptiveColor {
	switch {
	case pct >= 80.0:
		return colorGradeHigh
	case pct >= 70.0:
		return colorGradeMid
	default:
		return colorGradeLow
	}
}

// gradeStyle returns a lipgloss style for rendering a percentage value.
func gradeStyle(pct float64, bold bool) lipgloss.Style {
	st := lipgloss.NewStyle().Foreground(gradeColor(pct))
	if bold {
		st = st.Bold(true)
	}
	return st
}

// renderProgressBar renders a crisp Unicode progress bar (█ and ░) of width n.
func renderProgressBar(fraction float64, width int, fillColor lipgloss.AdaptiveColor) string {
	if width <= 0 {
		return ""
	}
	if fraction < 0 {
		fraction = 0
	}
	if fraction > 1 {
		fraction = 1
	}
	filled := int(math.Round(fraction * float64(width)))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	empty := width - filled

	filledPart := lipgloss.NewStyle().Foreground(fillColor).Render(strings.Repeat("█", filled))
	emptyPart := lipgloss.NewStyle().Foreground(colorSubtle).Render(strings.Repeat("░", empty))
	return filledPart + emptyPart
}

// formatMark formats a percentage mark to 1 decimal place (e.g. "88.4%").
func formatMark(v float64) string {
	return fmt.Sprintf("%.1f%%", v)
}

// formatNum trims trailing zeros cleanly (e.g. 20 -> "20", 8.5 -> "8.5", 16.86 -> "16.86").
func formatNum(v float64) string {
	rounded := math.Round(v*100) / 100
	if math.Abs(rounded-math.Round(rounded)) < 1e-9 {
		return fmt.Sprintf("%.0f", rounded)
	}
	s := fmt.Sprintf("%.2f", rounded)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s
}

// formatRelativeTime renders a concise sync timestamp relative to now.
func formatRelativeTime(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2")
	}
}

// truncateString truncates s to at most maxRunes display runes with "…" when clipped.
func truncateString(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	runes := []rune(s)
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

// wrapText performs clean word wrapping to maxWidth runes per line.
func wrapText(text string, maxWidth int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if maxWidth < 8 {
		maxWidth = 8
	}

	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}

	var lines []string
	current := ""
	currentLen := 0

	for _, w := range words {
		wLen := utf8.RuneCountInString(w)
		if current == "" {
			if wLen <= maxWidth {
				current = w
				currentLen = wLen
			} else {
				// Hard-break overly long word/token.
				runes := []rune(w)
				for len(runes) > maxWidth {
					lines = append(lines, string(runes[:maxWidth]))
					runes = runes[maxWidth:]
				}
				current = string(runes)
				currentLen = len(runes)
			}
			continue
		}

		if currentLen+1+wLen <= maxWidth {
			current += " " + w
			currentLen += 1 + wLen
		} else {
			lines = append(lines, current)
			if wLen <= maxWidth {
				current = w
				currentLen = wLen
			} else {
				runes := []rune(w)
				for len(runes) > maxWidth {
					lines = append(lines, string(runes[:maxWidth]))
					runes = runes[maxWidth:]
				}
				current = string(runes)
				currentLen = len(runes)
			}
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

// spaceBetween places left and right on one line separated by spaces to fill width.
func spaceBetween(left, right string, width int) string {
	if width <= 0 {
		return left
	}
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	gap := width - lw - rw
	if gap < 1 {
		return left + " " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// contentWidth returns a clean, bounded layout width for the terminal.
func contentWidth(termWidth int) int {
	if termWidth <= 0 {
		return 80
	}
	w := termWidth - 2
	if w > 106 {
		w = 106
	}
	if w < 20 {
		w = termWidth
	}
	if w < 10 {
		w = 10
	}
	return w
}

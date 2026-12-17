package ui

import (
	"fmt"
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/nathankaran/tui-assist/internal/ta"
)

func (m Model) updateCourses(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	sem := m.currentSemester()
	courseCount := 0
	if sem != nil {
		courseCount = len(sem.Courses)
	}

	switch keyMsg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "up", "k":
		if courseCount > 0 && m.courseCursor > 0 {
			m.courseCursor--
		}
		return m, nil

	case "down", "j":
		if courseCount > 0 && m.courseCursor < courseCount-1 {
			m.courseCursor++
		}
		return m, nil

	case "g", "home":
		m.courseCursor = 0
		m.courseListScroll = 0
		return m, nil

	case "G", "end":
		if courseCount > 0 {
			m.courseCursor = courseCount - 1
		}
		return m, nil

	case "enter", "l", "right":
		if sem != nil && m.courseCursor >= 0 && m.courseCursor < len(sem.Courses) {
			m.selectedCourseID = sem.Courses[m.courseCursor].ID
			m.detailScroll = 0
			m.view = ViewDetail
		}
		return m, nil

	case "[":
		if len(m.semesters) > 1 {
			m.selectedSemIndex = (m.selectedSemIndex + 1) % len(m.semesters)
			m.courseCursor = 0
			m.courseListScroll = 0
		}
		return m, nil

	case "]":
		if len(m.semesters) > 1 {
			m.selectedSemIndex = (m.selectedSemIndex - 1 + len(m.semesters)) % len(m.semesters)
			m.courseCursor = 0
			m.courseListScroll = 0
		}
		return m, nil

	case "r":
		return m, m.triggerRefresh()

	case "L":
		return m, m.performLogout()
	}

	return m, nil
}

func (m Model) viewCourses() string {
	w := contentWidth(m.width)
	innerW := w - 4 // rounded border (2) + horizontal padding (2)
	if innerW < 14 {
		innerW = 14
	}

	sem := m.currentSemester()

	// --- Top Header Card ---
	header := m.renderCoursesHeader(sem, w, innerW)

	// --- Optional Non-Fatal Sync Error Banner ---
	var sections []string
	sections = append(sections, header)

	if m.syncErr != "" {
		errText := "Sync failed: " + m.syncErr + " (press r to retry)"
		wrapped := wrapText(errText, innerW)
		banner := m.styles.bannerErr.Render(strings.Join(wrapped, "\n"))
		sections = append(sections, banner)
	}

	// --- Footer ---
	footerText := "↑/↓ or j/k navigate • enter open class • r refresh • L logout • q quit"
	if len(m.semesters) > 1 && w >= 88 {
		footerText = "↑/↓ or j/k navigate • enter open • [/] term • r refresh • L logout • q quit"
	}
	footer := m.styles.footer.Render(truncateString(footerText, w))

	// Calculate remaining height for the class list so the view fits cleanly in the terminal.
	usedLines := 0
	for _, s := range sections {
		usedLines += lipgloss.Height(s) + 1
	}
	usedLines += lipgloss.Height(footer) + 1
	availH := m.height - usedLines
	if availH < 4 {
		availH = 4
	}

	// --- Class List ---
	listView := m.renderCourseList(sem, w, availH)
	sections = append(sections, listView)

	body := strings.Join(sections, "\n\n")

	// Pad between body and bottom-pinned footer if terminal has extra vertical space.
	bodyH := lipgloss.Height(body)
	footerH := lipgloss.Height(footer)
	gap := m.height - bodyH - footerH - 1
	if gap < 1 {
		gap = 1
	}

	full := body + strings.Repeat("\n", gap) + footer
	return lipgloss.NewStyle().Padding(0, 1).Render(full)
}

func (m Model) renderCoursesHeader(sem *ta.Semester, cardW, innerW int) string {
	// Line 1: title + semester label (left) | status / demo badge (right)
	leftTitle := m.styles.appTitle.Render("tui-assist")
	if sem != nil && sem.Label != "" {
		label := sem.Label
		if len(m.semesters) > 1 {
			label = fmt.Sprintf("%s (%d/%d)", label, m.selectedSemIndex+1, len(m.semesters))
		}
		leftTitle += m.styles.muted.Render(" · ") + m.styles.bold.Render(truncateString(label, maxInt(10, innerW-26)))
	}

	var rightStatus string
	switch {
	case m.demoMode:
		rightStatus = m.styles.demoBadge.Render("[demo]")
	case m.syncing:
		rightStatus = m.spinner.View() + " " + m.styles.accent.Render("Syncing...")
	case m.lastSyncedAt != nil:
		rightStatus = m.styles.muted.Render("Synced " + formatRelativeTime(*m.lastSyncedAt, m.now()))
	}

	line1 := spaceBetween(leftTitle, rightStatus, innerW)

	// Line 2: Total Average prominently displayed
	avgLabel := m.styles.muted.Render("Total Average: ")
	var avgVal string
	if sem != nil {
		if avg := sem.AverageMark(); avg != nil {
			avgVal = gradeStyle(*avg, true).Render(formatMark(*avg))
		} else {
			avgVal = m.styles.muted.Render("—")
		}
		courseWord := "courses"
		if len(sem.Courses) == 1 {
			courseWord = "course"
		}
		avgVal += m.styles.muted.Render(fmt.Sprintf("  (%d %s)", len(sem.Courses), courseWord))
	} else {
		avgVal = m.styles.muted.Render("—")
	}
	line2 := avgLabel + avgVal

	headerLines := []string{line1, line2}

	// Line 3: Semester % to completion bar
	if sem != nil {
		if prog := ta.CalculateProgress(*sem, m.now()); prog != nil {
			pctText := fmt.Sprintf("%.0f%%", math.Round(prog.Percent))
			showSubtitle := prog.Subtitle != "" && innerW >= 28
			suffix := pctText
			if showSubtitle {
				suffix += " · " + prog.Subtitle
			}
			prefix := "Semester "
			if innerW < 42 {
				prefix = ""
			}
			barWidth := innerW - lipgloss.Width(prefix) - lipgloss.Width(suffix) - 2
			if barWidth > 28 {
				barWidth = 28
			}
			if barWidth < 6 {
				barWidth = 6
			}
			bar := renderProgressBar(prog.Fraction, barWidth, colorPrimary)
			line3 := m.styles.muted.Render(prefix) + bar + " " + m.styles.text.Render(pctText)
			if showSubtitle {
				line3 += m.styles.muted.Render(" · " + prog.Subtitle)
			}
			headerLines = append(headerLines, line3)
		}
	}

	return m.styles.card.Width(cardW - 2).Render(strings.Join(headerLines, "\n"))
}

func (m Model) renderCourseList(sem *ta.Semester, width, availH int) string {
	if sem == nil || len(sem.Courses) == 0 {
		if m.syncing {
			return "  " + m.spinner.View() + " " + m.styles.muted.Render("Fetching your courses from TeachAssist...")
		}
		return "  " + m.styles.muted.Render("No courses found for this semester. Press r to refresh.")
	}

	// Each course renders as a crisp 2-line block (+1 blank spacer between rows on comfortable heights).
	rowHeight := 2
	compact := availH < len(sem.Courses)*3
	stride := rowHeight
	if !compact {
		stride = 3
	}

	maxVisible := availH / stride
	if maxVisible < 1 {
		maxVisible = 1
	}
	if len(sem.Courses) > maxVisible && availH > stride {
		// Reserve 1 line for the "Showing X–Y of Z courses" indicator.
		if adjusted := (availH - 1) / stride; adjusted >= 1 {
			maxVisible = adjusted
		}
	}

	start := m.courseListScroll
	if m.courseCursor < start {
		start = m.courseCursor
	}
	if m.courseCursor >= start+maxVisible {
		start = m.courseCursor - maxVisible + 1
	}
	if start < 0 {
		start = 0
	}
	end := start + maxVisible
	if end > len(sem.Courses) {
		end = len(sem.Courses)
	}

	var blocks []string
	for i := start; i < end; i++ {
		blocks = append(blocks, m.renderCourseRow(sem.Courses[i], i == m.courseCursor, width))
	}

	sep := "\n\n"
	if compact {
		sep = "\n"
	}
	out := strings.Join(blocks, sep)

	if len(sem.Courses) > maxVisible {
		indicator := m.styles.subtle.Render(fmt.Sprintf("  Showing %d–%d of %d courses", start+1, end, len(sem.Courses)))
		out += "\n" + indicator
	}
	return out
}

func (m Model) renderCourseRow(c ta.Course, selected bool, width int) string {
	prefix := "  "
	if selected {
		prefix = m.styles.cursor.Render("▸ ")
	}
	innerW := width - 2
	if innerW < 16 {
		innerW = 16
	}

	// Right side: grade + optional inline mark bar
	showBar := innerW >= 54
	var rightParts []string
	if mark := c.DisplayMark(); mark != nil {
		if showBar {
			rightParts = append(rightParts, renderProgressBar(*mark/100.0, 10, gradeColor(*mark)))
		}
		rightParts = append(rightParts, gradeStyle(*mark, true).Render(fmt.Sprintf("%5.1f%%", *mark)))
	} else {
		rightParts = append(rightParts, m.styles.muted.Render("  —  "))
	}
	rightStr := strings.Join(rightParts, " ")
	rightW := lipgloss.Width(rightStr)

	// Left line 1: Code + Name
	leftAvail := innerW - rightW - 2
	if leftAvail < 8 {
		leftAvail = 8
	}

	codeText := strings.TrimSpace(c.Code)
	nameText := strings.TrimSpace(c.Name)
	var leftLine1 string
	if codeText != "" && nameText != "" {
		codeStyle := m.styles.bold
		if selected {
			codeStyle = m.styles.accent.Bold(true)
		}
		rem := leftAvail - len([]rune(codeText)) - 2
		if rem >= 4 {
			leftLine1 = codeStyle.Render(codeText) + "  " + m.styles.text.Render(truncateString(nameText, rem))
		} else {
			leftLine1 = codeStyle.Render(truncateString(codeText, leftAvail))
		}
	} else {
		label := codeText
		if label == "" {
			label = nameText
		}
		if label == "" {
			label = "Course"
		}
		style := m.styles.bold
		if selected {
			style = m.styles.accent.Bold(true)
		}
		leftLine1 = style.Render(truncateString(label, leftAvail))
	}

	line1 := prefix + spaceBetween(leftLine1, rightStr, innerW)

	// Line 2: Block/room metadata + optional closed/hidden badge
	var metaParts []string
	if meta := ta.FormatCourseMeta(c); meta != "" {
		metaParts = append(metaParts, m.styles.muted.Render(meta))
	}
	switch c.Status {
	case ta.StatusClosedCached:
		badge := "[closed · saved]"
		if c.LastSyncedAt != nil && !c.LastSyncedAt.IsZero() {
			badge = fmt.Sprintf("[closed · saved %s]", c.LastSyncedAt.Format("Jan 2"))
		}
		metaParts = append(metaParts, m.styles.closedBadge.Render(badge))
	case ta.StatusHiddenNoData:
		metaParts = append(metaParts, m.styles.muted.Render("[hidden]"))
	}

	metaLine := ""
	if len(metaParts) > 0 {
		metaLine = "  " + strings.Join(metaParts, "  ")
	} else {
		metaLine = "  " + m.styles.subtle.Render("Press enter for details")
	}

	row := line1 + "\n" + metaLine
	if selected {
		return m.styles.selectedRow.Width(width).Render(row)
	}
	return row
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

package ui

import (
	"fmt"
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/nathankaran/tui-assist/internal/ta"
)

func (m Model) updateDetail(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	course := m.currentCourse()
	total := 0
	if course != nil {
		total = len(course.Assignments)
	}

	maxScroll := m.detailMaxScroll(course)

	switch keyMsg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "esc", "h", "backspace", "left":
		m.view = ViewCourses
		m.detailScroll = 0
		return m, nil

	case "up", "k":
		if m.detailScroll > 0 {
			m.detailScroll--
		}
		return m, nil

	case "down", "j":
		if m.detailScroll < maxScroll {
			m.detailScroll++
		}
		return m, nil

	case "pgup", "ctrl+u", "b":
		step := m.detailPageSize(course)
		m.detailScroll -= step
		if m.detailScroll < 0 {
			m.detailScroll = 0
		}
		return m, nil

	case "pgdown", "ctrl+d", "f":
		step := m.detailPageSize(course)
		m.detailScroll += step
		if m.detailScroll > maxScroll {
			m.detailScroll = maxScroll
		}
		return m, nil

	case "g", "home":
		m.detailScroll = 0
		return m, nil

	case "G", "end":
		if total > 0 {
			m.detailScroll = maxScroll
		}
		return m, nil

	case "r":
		return m, m.triggerRefresh()

	case "L":
		return m, m.performLogout()
	}

	return m, nil
}

func (m Model) viewDetail() string {
	w := contentWidth(m.width)
	innerW := w - 4
	if innerW < 14 {
		innerW = 14
	}

	course := m.currentCourse()
	if course == nil {
		return lipgloss.NewStyle().Padding(1, 2).Render(
			m.styles.muted.Render("No course selected. Press esc to go back."),
		)
	}

	sections, footer := m.detailHeaderSections(*course, w, innerW)

	// Calculate remaining vertical space for assignments viewport.
	// sections are joined with single "\n", plus 1 gap line before footer and 1 footer line.
	listBudget := m.detailListBudget(sections, footer)

	// 5. Scrollable Assignments List
	assignmentsView := m.renderAssignmentsViewport(*course, w, listBudget)
	sections = append(sections, assignmentsView)

	body := strings.Join(sections, "\n")
	bodyH := lipgloss.Height(body)
	footerH := lipgloss.Height(footer)
	gap := m.height - bodyH - footerH
	if gap < 1 {
		gap = 1
	}

	full := body + strings.Repeat("\n", gap) + footer
	return lipgloss.NewStyle().Padding(0, 1).Render(full)
}

func (m Model) detailHeaderSections(course ta.Course, w, innerW int) ([]string, string) {
	var sections []string
	sections = append(sections, m.renderDetailHeader(course, w, innerW))
	if course.Status == ta.StatusClosedCached {
		bannerText := "Marks closed on TeachAssist · showing saved grades"
		if course.LastSyncedAt != nil && !course.LastSyncedAt.IsZero() {
			bannerText = fmt.Sprintf("Marks closed on TeachAssist · showing saved grades from %s", course.LastSyncedAt.Format("Jan 2"))
		}
		wrapped := wrapText(bannerText, innerW)
		sections = append(sections, m.styles.bannerWarn.Render(strings.Join(wrapped, "\n")))
	}
	if m.syncErr != "" {
		wrapped := wrapText("Sync failed: "+m.syncErr+" (press r to retry)", innerW)
		sections = append(sections, m.styles.bannerErr.Render(strings.Join(wrapped, "\n")))
	}
	if catStrip := m.renderCategoryStrip(course, w, innerW); catStrip != "" {
		sections = append(sections, catStrip)
	}
	footer := m.styles.footer.Render(
		truncateString("↑/↓ or j/k scroll • esc/h back • r refresh • q quit", w),
	)
	return sections, footer
}

func (m Model) detailListBudget(sections []string, footer string) int {
	usedH := 0
	for _, s := range sections {
		usedH += lipgloss.Height(s)
	}
	// Reserve footer height + 1 blank separator line + 2 lines for "Assignments" header & divider.
	usedH += lipgloss.Height(footer) + 1 + 2
	budget := m.height - usedH
	if budget < 2 {
		budget = 2
	}
	return budget
}

func (m Model) renderDetailHeader(c ta.Course, cardW, innerW int) string {
	titleText := strings.TrimSpace(c.Code)
	if name := strings.TrimSpace(c.Name); name != "" {
		if titleText != "" {
			titleText += " · " + name
		} else {
			titleText = name
		}
	}
	if titleText == "" {
		titleText = "Course"
	}

	var rightTop string
	switch {
	case m.demoMode:
		rightTop = m.styles.demoBadge.Render("[demo]")
	case m.syncing:
		rightTop = m.spinner.View() + " " + m.styles.accent.Render("Syncing...")
	}

	leftTop := m.styles.appTitle.Render(truncateString(titleText, maxInt(10, innerW-lipgloss.Width(rightTop)-2)))
	line1 := spaceBetween(leftTop, rightTop, innerW)

	// Line 2: Prominent color-coded average + Midterm/Final + block/room
	var markParts []string
	if mark := c.DisplayMark(); mark != nil {
		markParts = append(markParts, m.styles.muted.Render("Average: ")+gradeStyle(*mark, true).Render(formatMark(*mark)))
	} else {
		markParts = append(markParts, m.styles.muted.Render("Average: —"))
	}
	if c.MidtermMark != nil {
		markParts = append(markParts, m.styles.muted.Render("Midterm: ")+gradeStyle(*c.MidtermMark, false).Render(formatMark(*c.MidtermMark)))
	}
	if c.FinalMark != nil {
		markParts = append(markParts, m.styles.muted.Render("Final: ")+gradeStyle(*c.FinalMark, false).Render(formatMark(*c.FinalMark)))
	}

	leftLine2 := strings.Join(markParts, m.styles.subtle.Render("  ·  "))
	meta := ta.FormatCourseMeta(c)
	var line2 string
	if meta != "" && lipgloss.Width(leftLine2)+len(meta)+3 <= innerW {
		line2 = spaceBetween(leftLine2, m.styles.muted.Render(meta), innerW)
	} else {
		line2 = leftLine2
	}

	lines := []string{line1, line2}
	if meta != "" && lipgloss.Width(leftLine2)+len(meta)+3 > innerW {
		lines = append(lines, m.styles.muted.Render(meta))
	}

	return m.styles.card.Width(cardW - 2).Render(strings.Join(lines, "\n"))
}

func (m Model) renderCategoryStrip(c ta.Course, width, innerW int) string {
	weightMap := make(map[ta.CategoryType]ta.CategoryWeight, len(c.CategoryWeights))
	for _, cw := range c.CategoryWeights {
		weightMap[cw.Category] = cw
	}
	avgMap := c.CategoryAverages()

	var items []string
	for _, cat := range ta.AllCategories {
		cw, hasW := weightMap[cat]
		avg, hasAvg := avgMap[cat]
		if !hasAvg && (!hasW || cw.CourseWeight <= 0) {
			continue
		}

		label := m.styles.accent.Bold(true).Render(cat.ShortCode())
		var val string
		if hasAvg {
			val = gradeStyle(avg, true).Render(formatMark(avg))
		} else {
			val = m.styles.muted.Render("—")
		}

		entry := label + " " + val
		if hasW && cw.CourseWeight > 0 {
			entry += " " + m.styles.muted.Render(fmt.Sprintf("(%s%%)", formatNum(cw.CourseWeight)))
		}
		items = append(items, entry)
	}

	if len(items) == 0 {
		return ""
	}

	// Flow-wrap category items across lines so narrow terminals never clip.
	sep := "   "
	var lines []string
	cur := ""
	for _, item := range items {
		if cur == "" {
			cur = item
			continue
		}
		if lipgloss.Width(cur)+len(sep)+lipgloss.Width(item) <= innerW {
			cur += sep + item
		} else {
			lines = append(lines, cur)
			cur = item
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}

	return m.styles.card.Width(width - 2).Render(strings.Join(lines, "\n"))
}

func (m Model) renderAssignmentsViewport(c ta.Course, width, listBudget int) string {
	total := len(c.Assignments)
	if total == 0 {
		msg := "No assignments posted yet."
		if c.Status == ta.StatusHiddenNoData {
			msg = "Marks are currently hidden by your teacher."
		}
		return "\n  " + m.styles.muted.Render(msg)
	}

	// Render every assignment block once to measure exact line heights.
	rendered := make([]string, total)
	heights := make([]int, total)
	for i, a := range c.Assignments {
		rendered[i] = m.renderAssignmentBlock(a, width)
		heights[i] = lipgloss.Height(rendered[i])
	}

	if listBudget < 2 {
		listBudget = 2
	}

	start := m.detailScroll
	maxStart := detailMaxScrollForHeights(heights, listBudget)
	if start > maxStart {
		start = maxStart
	}
	if start < 0 {
		start = 0
	}

	var visible []string
	used := 0
	end := start
	for i := start; i < total; i++ {
		h := heights[i]
		extra := 0
		if len(visible) > 0 {
			extra = 1 // blank line between assignments
		}
		if len(visible) > 0 && used+extra+h > listBudget {
			break
		}
		visible = append(visible, rendered[i])
		used += extra + h
		end = i + 1
	}
	if end <= start {
		end = start + 1
	}

	scrollIndicator := fmt.Sprintf("%d–%d of %d", start+1, end, total)
	headerLine := spaceBetween(
		m.styles.sectionTitle.Render("Assignments"),
		m.styles.muted.Render(scrollIndicator),
		width,
	)

	divider := m.styles.subtle.Render(strings.Repeat("─", maxInt(4, width)))

	return headerLine + "\n" + divider + "\n" + strings.Join(visible, "\n\n")
}

func (m Model) renderAssignmentBlock(a ta.Assignment, width int) string {
	// Line 1: Title (left) + Weighted Average or [formative] badge (right)
	var rightStr string
	avg := a.WeightedAverage()
	switch {
	case a.IsFormativeOnly():
		if avg != nil {
			rightStr = m.styles.muted.Render(formatMark(*avg)) + " " + m.styles.formativeBadge.Render("[formative]")
		} else {
			rightStr = m.styles.formativeBadge.Render("[formative]")
		}
	case avg != nil:
		rightStr = gradeStyle(*avg, true).Render(formatMark(*avg))
	default:
		rightStr = m.styles.muted.Render("—")
	}

	rightW := lipgloss.Width(rightStr)
	titleAvail := width - rightW - 2
	if titleAvail < 10 {
		titleAvail = 10
	}
	title := strings.TrimSpace(a.Title)
	if title == "" {
		title = "Untitled Assignment"
	}
	line1 := spaceBetween(m.styles.bold.Render(truncateString(title, titleAvail)), rightStr, width)

	lines := []string{line1}

	// Line 2+: Compact K/T/C/A/O score pills, wrapped to width
	if len(a.Scores) > 0 {
		var pills []string
		for _, s := range a.Scores {
			pills = append(pills, m.renderScorePill(s))
		}
		sep := "  "
		cur := "  "
		for _, p := range pills {
			if cur == "  " {
				cur += p
				continue
			}
			if lipgloss.Width(cur)+len(sep)+lipgloss.Width(p) <= width {
				cur += sep + p
			} else {
				lines = append(lines, cur)
				cur = "  " + p
			}
		}
		if cur != "  " {
			lines = append(lines, cur)
		}
	}

	// Optional wrapped feedback line
	if fb := strings.TrimSpace(a.Feedback); fb != "" {
		fbWidth := width - 2
		if fbWidth < 12 {
			fbWidth = 12
		}
		wrapped := wrapText("Feedback: "+fb, fbWidth)
		for _, wl := range wrapped {
			lines = append(lines, "  "+m.styles.feedback.Render(wl))
		}
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderScorePill(s ta.CategoryScore) string {
	cat := m.styles.accent.Bold(true).Render(s.Category.ShortCode())
	if s.IsNoMark || s.Possible <= 0 {
		return cat + " " + m.styles.muted.Render("no mark")
	}

	pct := s.Percentage()
	pctStr := ""
	if pct != nil {
		rounded := math.Round(*pct)
		if s.IsFormative() {
			pctStr = m.styles.muted.Render(fmt.Sprintf("(%.0f%%)", rounded))
		} else {
			pctStr = gradeStyle(*pct, false).Render(fmt.Sprintf("(%.0f%%)", rounded))
		}
	}

	ratio := fmt.Sprintf("%s/%s", formatNum(s.Earned), formatNum(s.Possible))
	if s.IsFormative() {
		return cat + " " + m.styles.muted.Render(ratio) + " " + pctStr + " " + m.styles.subtle.Render("w=0")
	}
	return cat + " " + m.styles.text.Render(ratio) + " " + pctStr + " " + m.styles.muted.Render("w="+formatNum(s.Weight))
}

func (m Model) detailMaxScroll(course *ta.Course) int {
	if course == nil || len(course.Assignments) <= 1 {
		return 0
	}
	w := contentWidth(m.width)
	innerW := w - 4
	if innerW < 14 {
		innerW = 14
	}
	sections, footer := m.detailHeaderSections(*course, w, innerW)
	budget := m.detailListBudget(sections, footer)

	heights := make([]int, len(course.Assignments))
	for i, a := range course.Assignments {
		heights[i] = lipgloss.Height(m.renderAssignmentBlock(a, w))
	}
	return detailMaxScrollForHeights(heights, budget)
}

func detailMaxScrollForHeights(heights []int, budget int) int {
	n := len(heights)
	if n <= 1 {
		return 0
	}
	used := 0
	first := n - 1
	for i := n - 1; i >= 0; i-- {
		extra := 0
		if i < n-1 {
			extra = 1
		}
		if i < n-1 && used+extra+heights[i] > budget {
			break
		}
		used += extra + heights[i]
		first = i
	}
	return first
}

func (m Model) detailPageSize(course *ta.Course) int {
	if course == nil || len(course.Assignments) == 0 {
		return 1
	}
	// Estimate ~3-4 lines per assignment block.
	est := (m.height - 12) / 4
	if est < 1 {
		est = 1
	}
	return est
}

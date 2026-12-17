package ta

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var (
	subjectIDRe       = regexp.MustCompile(`subject_id=(\d+)`)
	lunchCodeRe       = regexp.MustCompile(`(?i)^LUNCH(?:[0-9A-Z\-_\s]*)$`)
	lunchNameRe       = regexp.MustCompile(`(?i)^lunch(?:\b|[\s:\-/])`)
	courseCodeRe      = regexp.MustCompile(`[A-Z]{3}\d[A-Z0-9]{1,3}`)
	courseCodeWordRe  = regexp.MustCompile(`\b([A-Z]{3}\d[A-Z0-9\-]+)\b`)
	dateYMDRe         = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	colonSplitRe      = regexp.MustCompile(`^([A-Za-z0-9\-]+)(?:\s*:\s*|\s+[-–—]\s+)(.+)$`)
	leadingPunctRe    = regexp.MustCompile(`^[\s:\-–—]+`)
	metaLineRe        = regexp.MustCompile(`(?i)^(?:block|period|rm\.?|room)\b`)
	metaCleanBlockRe  = regexp.MustCompile(`(?i)^(.*?)(?:[\s,;:\-–—]+)\b(?:Block|Period)\s*(?:[:#]\s*[A-Za-z0-9]+|\d+[A-Za-z]?|[A-Z]\b)`)
	metaCleanRoomRe   = regexp.MustCompile(`(?i)^(.*?)(?:[\s,;:\-–—]+)\b(?:rm\.\s*|rm\s*[:#]\s*|rm\s+|room\s*[:#]\s*|room\s+)[A-Za-z0-9\-]+`)
	blockExtractRe    = regexp.MustCompile(`(?i)\b(?:Block|Period)(?:\s*[:#]\s*|\s+)([A-Za-z0-9]+)`)
	roomExtractRe     = regexp.MustCompile(`(?i)\b(?:rm\.\s*|rm\s*[:#]\s*|rm\s+|room\s*[:#]\s*|room\s+)([A-Za-z0-9\-]+)`)
	currentMarkRe     = regexp.MustCompile(`(?i)current\s+mark\s*[:=]\s*(\d+(?:\.\d+)?)\s*%?`)
	stripMidFinalRe   = regexp.MustCompile(`(?i)(?:midterm|final)\s+mark\s*[:=]\s*\d+(?:\.\d+)?\s*%?`)
	midtermMarkRe     = regexp.MustCompile(`(?i)midterm\s+mark\s*[:=]\s*(\d+(?:\.\d+)?)\s*%?`)
	finalMarkRe       = regexp.MustCompile(`(?i)final\s+mark\s*[:=]\s*(\d+(?:\.\d+)?)\s*%?`)
	overallMarkRe     = regexp.MustCompile(`(?i)(?:current\s+mark|overall\s+mark|course\s+average)\s*[:=]\s*(\d+(?:\.\d+)?)\s*%?`)
	firstPercentRe    = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*%`)
	fractionRe        = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*/\s*(\d+(?:\.\d+)?)`)
	weightRe          = regexp.MustCompile(`(?i)weight\s*[=:]\s*(\d+(?:\.\d+)?)`)
	feedbackPrefixRe  = regexp.MustCompile(`(?i)^feedback\s*:\s*`)
	nonAlnumRe        = regexp.MustCompile(`[^a-z0-9]+`)
	spacesTabsRe      = regexp.MustCompile(`[ \t]+`)
	aroundNewlineRe   = regexp.MustCompile(` *\n *`)
	multiNewlineRe    = regexp.MustCompile(`\n+`)
)

// IsLoginPage returns true when the HTML appears to be the TeachAssist login screen.
func IsLoginPage(htmlStr string) bool {
	lower := strings.ToLower(htmlStr)
	hasPasswordInput := strings.Contains(lower, `type="password"`) || strings.Contains(lower, `type='password'`)
	hasLoginAction := strings.Contains(lower, `name="username"`) ||
		strings.Contains(lower, `name='username'`) ||
		strings.Contains(lower, `submit=login`)
	return hasPasswordInput && hasLoginAction
}

// ParseLoginError extracts a human-readable login error message from the login page HTML, if present.
func ParseLoginError(htmlStr string) string {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return ""
	}
	body := findFirstTag(doc, "body")
	if body == nil {
		body = doc
	}
	lower := strings.ToLower(nodeText(body))
	if strings.Contains(lower, "invalid") ||
		strings.Contains(lower, "incorrect") ||
		strings.Contains(lower, "failed") {
		return "Invalid student number or password."
	}
	return ""
}

// ExtractLoginForm parses the TeachAssist login page to extract the form's
// resolved action URL and all hidden fields (such as Barracuda WAF
// `__ncforminfo` and `subject_id`).
func ExtractLoginForm(htmlStr string, pageURL *url.URL) (*url.URL, map[string]string) {
	hiddenFields := make(map[string]string)
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return cloneURL(pageURL), hiddenFields
	}

	forms := findAllTags(doc, "form")
	var loginForm *html.Node
	for _, f := range forms {
		id := strings.ToLower(getAttr(f, "id"))
		name := strings.ToLower(getAttr(f, "name"))
		if id == "loginform" || name == "loginform" || hasInputNamed(f, "username") {
			loginForm = f
			break
		}
	}
	if loginForm == nil && len(forms) > 0 {
		loginForm = forms[0]
	}

	actionURL := cloneURL(pageURL)
	if loginForm != nil {
		if actionAttr := strings.TrimSpace(getAttr(loginForm, "action")); actionAttr != "" {
			if ref, parseErr := url.Parse(actionAttr); parseErr == nil {
				if pageURL != nil {
					actionURL = pageURL.ResolveReference(ref)
				} else {
					actionURL = ref
				}
			}
		}

		for _, inp := range findAllTags(loginForm, "input") {
			if strings.ToLower(strings.TrimSpace(getAttr(inp, "type"))) != "hidden" {
				continue
			}
			name := strings.TrimSpace(getAttr(inp, "name"))
			if name != "" {
				hiddenFields[name] = getAttr(inp, "value")
			}
		}
	}

	return actionURL, hiddenFields
}

// IsLunchCourse reports whether a course entry represents a non-academic lunch period.
func IsLunchCourse(code, name string) bool {
	trimmedCode := strings.TrimSpace(code)
	if trimmedCode != "" && lunchCodeRe.MatchString(trimmedCode) {
		return true
	}
	trimmedName := strings.TrimSpace(name)
	if trimmedName != "" && (strings.EqualFold(trimmedName, "lunch") || lunchNameRe.MatchString(trimmedName)) {
		return true
	}
	return false
}

// ParseDashboard parses the main TeachAssist student dashboard (`listReports.php`).
func ParseDashboard(htmlStr string, now time.Time) []Course {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	var courses []Course
	for _, table := range findAllTags(doc, "table") {
		for _, row := range directTableRows(table) {
			cells := directRowCells(row, false)
			if len(cells) < 3 {
				continue
			}
			// Skip outer layout wrapper rows containing nested tables.
			if hasDescendantTag(cells[0], "table") {
				continue
			}

			courseText := nodeText(cells[0])
			dateText := nodeText(cells[1])
			gradeCell := cells[2]
			gradeText := nodeText(gradeCell)

			if courseText == "" ||
				strings.HasPrefix(strings.ToLower(courseText), "course") ||
				!looksLikeCourseRow(courseText, dateText) {
				continue
			}

			code, name, block, room := parseCourseInfoCell(courseText)
			if IsLunchCourse(code, name) {
				continue
			}
			startDate, endDate := parseDateRange(dateText)
			semInfo := InferSemesterKey(startDate, endDate, now)

			var subjectID, reportURL string
			for _, a := range findAllTags(gradeCell, "a") {
				href := strings.TrimSpace(getAttr(a, "href"))
				if href == "" {
					continue
				}
				if m := subjectIDRe.FindStringSubmatch(href); m != nil {
					subjectID = m[1]
					reportURL = href
					break
				}
				if reportURL == "" && strings.Contains(strings.ToLower(href), "viewreport") {
					reportURL = href
				}
			}

			currentMark := extractCurrentMark(gradeText)
			midtermMark := extractMarkWithRegex(gradeText, midtermMarkRe)
			finalMark := extractMarkWithRegex(gradeText, finalMarkRe)

			lowerGrade := strings.ToLower(gradeText)
			isExplicitlyClosed := strings.Contains(lowerGrade, "please see teacher") ||
				strings.Contains(lowerGrade, "not available") ||
				strings.Contains(lowerGrade, "closed") ||
				(currentMark == nil && finalMark == nil && midtermMark == nil && subjectID == "" && reportURL == "")

			status := StatusOpen
			statusNote := ""
			if isExplicitlyClosed {
				status = StatusHiddenNoData
				statusNote = gradeText
			}

			courseID := BuildCourseID(semInfo.ID, code, block, subjectID)

			courses = append(courses, Course{
				ID:          courseID,
				SemesterID:  semInfo.ID,
				Code:        code,
				Name:        name,
				SubjectID:   subjectID,
				ReportURL:   reportURL,
				Block:       block,
				Room:        room,
				StartDate:   startDate,
				EndDate:     endDate,
				CurrentMark: currentMark,
				MidtermMark: midtermMark,
				FinalMark:   finalMark,
				Status:      status,
				StatusNote:  statusNote,
			})
		}
	}

	return courses
}

// ParseCourseReport parses a course detail report page (`viewReport.php` / `viewReportOE.php`).
func ParseCourseReport(htmlStr string) ([]CategoryWeight, []Assignment, *float64) {
	doc, err := html.Parse(strings.NewReader(htmlStr))
	if err != nil {
		return nil, nil, nil
	}

	weights := parseWeightTable(doc)
	assignments := parseAssignmentsTable(doc)

	var reportedMark *float64
	body := findFirstTag(doc, "body")
	if body == nil {
		body = doc
	}
	bodyText := nodeText(body)
	if m := overallMarkRe.FindStringSubmatch(bodyText); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			reportedMark = &v
		}
	}

	return weights, assignments, reportedMark
}

func parseWeightTable(doc *html.Node) []CategoryWeight {
	weights := make(map[CategoryType]CategoryWeight)

	for _, table := range findAllTags(doc, "table") {
		rows := directTableRows(table)
		if len(rows) < 2 {
			continue
		}

		firstRowCells := directRowCells(rows[0], true)
		if len(firstRowCells) == 0 {
			continue
		}
		firstCellHeader := strings.ToLower(nodeText(firstRowCells[0]))

		// Explicitly exclude the Assignments table (starts with Assignment/Assessment/Title
		// or has K/T/C/A across column headers).
		if strings.Contains(firstCellHeader, "assignment") ||
			strings.Contains(firstCellHeader, "assessment") ||
			strings.Contains(firstCellHeader, "title") {
			continue
		}
		headerCatColumns := 0
		for i := 1; i < len(firstRowCells); i++ {
			if _, ok := ParseCategory(nodeText(firstRowCells[i])); ok {
				headerCatColumns++
			}
		}
		if headerCatColumns >= 3 {
			continue
		}

		// Inspect header row(s) before the first category data row.
		var headerBuf strings.Builder
		headerRowsToInspect := 1
		if len(rows) >= 2 {
			headerRowsToInspect = 2
		}
		for r := 0; r < headerRowsToInspect; r++ {
			hCells := directRowCells(rows[r], true)
			if r > 0 && len(hCells) >= 2 {
				if _, ok := ParseCategory(nodeText(hCells[0])); ok {
					hasPct := false
					for _, c := range hCells[1:] {
						if extractFirstPercent(nodeText(c)) != nil {
							hasPct = true
							break
						}
					}
					if hasPct {
						break
					}
				}
			}
			for _, hc := range hCells {
				headerBuf.WriteString(strings.ToLower(nodeText(hc)))
				headerBuf.WriteByte(' ')
			}
		}
		headerText := headerBuf.String()
		if !strings.Contains(headerText, "weight") {
			continue
		}
		if !strings.Contains(headerText, "category") &&
			!strings.Contains(headerText, "weighting") &&
			!strings.Contains(headerText, "course") &&
			!strings.Contains(headerText, "achievement") {
			continue
		}

		for r := 1; r < len(rows); r++ {
			cells := directRowCells(rows[r], true)
			if len(cells) < 2 {
				continue
			}
			hasNestedTable := false
			for _, c := range cells {
				if hasDescendantTag(c, "table") {
					hasNestedTable = true
					break
				}
			}
			if hasNestedTable {
				continue
			}

			cat, ok := ParseCategory(nodeText(cells[0]))
			if !ok {
				continue
			}

			var percents []float64
			for i := 1; i < len(cells); i++ {
				if pct := extractFirstPercent(nodeText(cells[i])); pct != nil {
					percents = append(percents, *pct)
				}
			}
			if len(percents) == 0 {
				continue
			}

			courseWeight := percents[0]
			var currentWeight, studentAverage *float64
			if len(cells) >= 4 {
				if cw := extractFirstPercent(nodeText(cells[1])); cw != nil {
					courseWeight = *cw
				}
				currentWeight = extractFirstPercent(nodeText(cells[2]))
				studentAverage = extractFirstPercent(nodeText(cells[3]))
			} else if len(cells) == 3 {
				if cw := extractFirstPercent(nodeText(cells[1])); cw != nil {
					courseWeight = *cw
				}
				studentAverage = extractFirstPercent(nodeText(cells[2]))
			}

			weights[cat] = CategoryWeight{
				Category:       cat,
				CourseWeight:   courseWeight,
				CurrentWeight:  currentWeight,
				StudentAverage: studentAverage,
			}
		}

		if len(weights) > 0 {
			break
		}
	}

	var ordered []CategoryWeight
	for _, cat := range AllCategories {
		if w, ok := weights[cat]; ok {
			ordered = append(ordered, w)
		}
	}
	return ordered
}

func parseAssignmentsTable(doc *html.Node) []Assignment {
	var targetTable *html.Node
	var columnCategories []CategoryType
	var columnHasCategory []bool

	for _, table := range findAllTags(doc, "table") {
		directRows := directTableRows(table)
		if len(directRows) == 0 {
			continue
		}
		headerCells := directRowCells(directRows[0], true)
		if len(headerCells) < 4 {
			continue
		}

		firstHeader := strings.ToLower(nodeText(headerCells[0]))
		mappedCats := make([]CategoryType, len(headerCells))
		mappedOk := make([]bool, len(headerCells))
		catCount := 0

		for i := 1; i < len(headerCells); i++ {
			if cat, ok := ParseCategory(nodeText(headerCells[i])); ok {
				mappedCats[i] = cat
				mappedOk[i] = true
				catCount++
			}
		}

		if catCount >= 3 && (strings.Contains(firstHeader, "assignment") ||
			strings.Contains(firstHeader, "assessment") ||
			strings.Contains(firstHeader, "title") ||
			firstHeader == "") {
			targetTable = table
			columnCategories = mappedCats
			columnHasCategory = mappedOk
			break
		}
	}

	if targetTable == nil {
		return nil
	}

	var assignments []Assignment
	rows := directTableRows(targetTable)
	orderIndex := 0

	for r := 1; r < len(rows); r++ {
		directCells := directRowCells(rows[r], false)
		if len(directCells) == 0 {
			continue
		}

		firstCellText := nodeText(directCells[0])
		if len(directCells) == 1 || strings.HasPrefix(strings.ToLower(firstCellText), "feedback:") {
			feedbackText := strings.TrimSpace(feedbackPrefixRe.ReplaceAllString(firstCellText, ""))
			if feedbackText != "" && len(assignments) > 0 {
				last := &assignments[len(assignments)-1]
				if last.Feedback == "" {
					last.Feedback = feedbackText
				} else {
					last.Feedback = last.Feedback + "\n" + feedbackText
				}
			}
			continue
		}

		if firstCellText == "" {
			continue
		}

		var scores []CategoryScore
		var inlineFeedback string

		for c := 1; c < len(directCells); c++ {
			cell := directCells[c]
			cellText := nodeText(cell)
			if cellText == "" {
				continue
			}

			if c >= len(columnHasCategory) || !columnHasCategory[c] {
				if strings.HasPrefix(strings.ToLower(cellText), "feedback") {
					inlineFeedback = strings.TrimSpace(feedbackPrefixRe.ReplaceAllString(cellText, ""))
				}
				continue
			}

			parsedScores := parseScoreCell(cell, columnCategories[c])
			scores = append(scores, parsedScores...)
		}

		if len(scores) == 0 && inlineFeedback == "" {
			continue
		}

		assignments = append(assignments, Assignment{
			ID:         stableAssignmentID(orderIndex, firstCellText),
			Title:      firstCellText,
			Scores:     scores,
			Feedback:   inlineFeedback,
			OrderIndex: orderIndex,
		})
		orderIndex++
	}

	return assignments
}

func parseScoreCell(cell *html.Node, cat CategoryType) []CategoryScore {
	// Select leaf <td> elements only so doubly-nested score tables are never counted twice.
	var leafTDs []*html.Node
	for _, td := range findAllTags(cell, "td") {
		if td == cell {
			continue
		}
		if !hasDescendantTag(td, "td") {
			leafTDs = append(leafTDs, td)
		}
	}

	var chunks []string
	if len(leafTDs) > 0 {
		for _, td := range leafTDs {
			if t := nodeText(td); t != "" {
				chunks = append(chunks, t)
			}
		}
	} else {
		if t := nodeText(cell); t != "" {
			chunks = append(chunks, t)
		}
	}

	var results []CategoryScore
	for _, text := range chunks {
		if text == "" {
			continue
		}
		lower := strings.ToLower(text)

		if strings.Contains(lower, "no mark") {
			results = append(results, CategoryScore{
				Category: cat,
				Earned:   0,
				Possible: 0,
				Weight:   0,
				IsNoMark: true,
			})
			continue
		}

		fm := fractionRe.FindStringSubmatch(text)
		if fm == nil {
			continue
		}
		earned, _ := strconv.ParseFloat(fm[1], 64)
		possible, _ := strconv.ParseFloat(fm[2], 64)

		weight := 1.0
		if strings.Contains(lower, "no weight") {
			weight = 0.0
		} else if wm := weightRe.FindStringSubmatch(text); wm != nil {
			if w, err := strconv.ParseFloat(wm[1], 64); err == nil {
				weight = w
			}
		}

		results = append(results, CategoryScore{
			Category: cat,
			Earned:   earned,
			Possible: possible,
			Weight:   weight,
		})
	}

	return results
}

func looksLikeCourseRow(courseText, dateText string) bool {
	return courseCodeRe.MatchString(strings.ToUpper(courseText)) || dateYMDRe.MatchString(dateText)
}

func parseCourseInfoCell(text string) (code, name, block, room string) {
	rawLines := strings.Split(text, "\n")
	var lines []string
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}

	firstLine := text
	if len(lines) > 0 {
		firstLine = lines[0]
	}
	code = firstLine

	// Patterns like "MHF4U1-02 : Advanced Functions" or "MHF4U1-02 - Advanced Functions".
	// Only split on ":" or whitespace-surrounded "-" so bare codes like "MHF4U1-02" stay intact.
	if m := colonSplitRe.FindStringSubmatch(firstLine); m != nil {
		code = strings.TrimSpace(m[1])
		name = strings.TrimSpace(m[2])
	} else if m := courseCodeWordRe.FindStringSubmatch(firstLine); m != nil {
		code = m[1]
		rest := strings.Replace(firstLine, code, "", 1)
		name = strings.TrimSpace(leadingPunctRe.ReplaceAllString(rest, ""))
	}

	if name == "" && len(lines) > 1 {
		secondLine := lines[1]
		if !metaLineRe.MatchString(secondLine) {
			name = secondLine
		}
	}

	// Strip trailing Block/Period/Room metadata if everything was on one line.
	if m := metaCleanBlockRe.FindStringSubmatch(name); m != nil {
		name = strings.TrimSpace(m[1])
	}
	if m := metaCleanRoomRe.FindStringSubmatch(name); m != nil {
		name = strings.TrimSpace(m[1])
	}

	if m := blockExtractRe.FindStringSubmatch(text); m != nil {
		block = strings.TrimSpace(m[1])
	}
	if m := roomExtractRe.FindStringSubmatch(text); m != nil {
		room = strings.TrimSpace(m[1])
	}

	if name == "" {
		name = code
	}

	return code, name, block, room
}

func parseDateRange(text string) (*time.Time, *time.Time) {
	matches := dateYMDRe.FindAllString(text, -1)
	if len(matches) == 0 {
		return nil, nil
	}
	var start, end *time.Time
	if t, err := time.Parse("2006-01-02", matches[0]); err == nil {
		start = &t
	}
	if len(matches) > 1 {
		if t, err := time.Parse("2006-01-02", matches[1]); err == nil {
			end = &t
		}
	}
	return start, end
}

func extractCurrentMark(gradeText string) *float64 {
	if m := currentMarkRe.FindStringSubmatch(gradeText); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return &v
		}
	}
	stripped := strings.TrimSpace(stripMidFinalRe.ReplaceAllString(gradeText, ""))
	return extractFirstPercent(stripped)
}

func extractMarkWithRegex(text string, re *regexp.Regexp) *float64 {
	if m := re.FindStringSubmatch(text); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return &v
		}
	}
	return nil
}

func extractFirstPercent(text string) *float64 {
	if m := firstPercentRe.FindStringSubmatch(text); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return &v
		}
	}
	return nil
}

func stableAssignmentID(orderIndex int, title string) string {
	slug := nonAlnumRe.ReplaceAllString(strings.ToLower(title), "_")
	slug = strings.Trim(slug, "_")
	if len(slug) > 40 {
		slug = slug[:40]
	}
	if slug == "" {
		slug = "item"
	}
	return fmt.Sprintf("asgn_%d_%s", orderIndex, slug)
}

// --- HTML DOM helpers ---

func findAllTags(root *html.Node, tag string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

func findFirstTag(root *html.Node, tag string) *html.Node {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil || found != nil {
			return
		}
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, tag) {
			found = n
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return found
}

func hasDescendantTag(root *html.Node, tag string) bool {
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if findFirstTag(c, tag) != nil {
			return true
		}
	}
	return false
}

func hasInputNamed(root *html.Node, name string) bool {
	for _, inp := range findAllTags(root, "input") {
		if strings.EqualFold(strings.TrimSpace(getAttr(inp, "name")), name) {
			return true
		}
	}
	return false
}

func directTableRows(table *html.Node) []*html.Node {
	var rows []*html.Node
	for c := table.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		tag := strings.ToLower(c.Data)
		if tag == "tbody" || tag == "thead" || tag == "tfoot" {
			for gc := c.FirstChild; gc != nil; gc = gc.NextSibling {
				if gc.Type == html.ElementNode && strings.EqualFold(gc.Data, "tr") {
					rows = append(rows, gc)
				}
			}
		} else if tag == "tr" {
			rows = append(rows, c)
		}
	}
	return rows
}

func directRowCells(row *html.Node, includeTH bool) []*html.Node {
	var cells []*html.Node
	for c := row.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		tag := strings.ToLower(c.Data)
		if tag == "td" || (includeTH && tag == "th") {
			cells = append(cells, c)
		}
	}
	return cells
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *html.Node) string {
	var sb strings.Builder
	extractText(n, &sb)
	return cleanText(sb.String())
}

func extractText(n *html.Node, sb *strings.Builder) {
	if n == nil {
		return
	}
	switch n.Type {
	case html.TextNode:
		sb.WriteString(n.Data)
		return
	case html.ElementNode:
		tag := strings.ToLower(n.Data)
		if tag == "script" || tag == "style" {
			return
		}
		if tag == "br" || tag == "hr" {
			sb.WriteByte('\n')
			return
		}
		isBlock := tag == "p" || tag == "div" || tag == "tr" || tag == "td" ||
			tag == "th" || tag == "li" || tag == "h1" || tag == "h2" ||
			tag == "h3" || tag == "h4" || tag == "h5" || tag == "h6"
		if isBlock {
			sb.WriteByte('\n')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			extractText(c, sb)
		}
		if isBlock {
			sb.WriteByte('\n')
		}
		return
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			extractText(c, sb)
		}
	}
}

func cleanText(raw string) string {
	s := strings.ReplaceAll(raw, "\u00A0", " ")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = spacesTabsRe.ReplaceAllString(s, " ")
	s = aroundNewlineRe.ReplaceAllString(s, "\n")
	s = multiNewlineRe.ReplaceAllString(s, "\n")
	return strings.TrimSpace(s)
}

func cloneURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	cp := *u
	return &cp
}

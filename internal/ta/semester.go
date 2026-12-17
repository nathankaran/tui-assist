package ta

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SemesterKeyInfo identifies a semester inferred from course start/end dates.
type SemesterKeyInfo struct {
	ID        string
	Label     string
	StartDate *time.Time
	EndDate   *time.Time
}

var whitespaceRe = regexp.MustCompile(`\s+`)

// InferSemesterKey computes a stable semester ID and human-readable Ontario
// secondary term label from a course's start and end dates.
func InferSemesterKey(start, end *time.Time, fallbackNow time.Time) SemesterKeyInfo {
	if fallbackNow.IsZero() {
		fallbackNow = time.Now()
	}
	var ref time.Time
	switch {
	case start != nil:
		ref = *start
	case end != nil:
		ref = *end
	default:
		ref = fallbackNow
	}

	// Detect full-year courses (e.g. Sep -> Jun, >= 220 days) and short
	// late-June -> July/August summer school courses (< 45 days spanning Jul).
	if start != nil && end != nil {
		spanDays := utcDateDiffDays(*start, *end)
		if spanDays >= 220 && start.Month() >= time.August {
			y1 := start.Year()
			y2 := end.Year()
			return SemesterKeyInfo{
				ID:        fmt.Sprintf("%d-%d-full", y1, y2),
				Label:     fmt.Sprintf("%d–%d Full Year", y1, y2),
				StartDate: timePtr(*start),
				EndDate:   timePtr(*end),
			}
		}
		if spanDays >= 0 && spanDays < 45 &&
			((start.Month() == time.June && (end.Month() == time.July || end.Month() == time.August)) ||
				(start.Month() == time.July && end.Month() == time.August)) {
			year := end.Year()
			return SemesterKeyInfo{
				ID:        fmt.Sprintf("%d-summer", year),
				Label:     fmt.Sprintf("%d Summer School", year),
				StartDate: timePtr(*start),
				EndDate:   timePtr(*end),
			}
		}
	}

	// Semester 1 (Fall: Aug - Jan)
	if ref.Month() >= time.August || ref.Month() == time.January {
		startYear := ref.Year()
		if ref.Month() == time.January {
			startYear--
		}
		endYear := startYear + 1
		sDate := start
		if sDate == nil {
			t := time.Date(startYear, time.September, 1, 0, 0, 0, 0, time.UTC)
			sDate = &t
		}
		eDate := end
		if eDate == nil {
			t := time.Date(endYear, time.January, 31, 0, 0, 0, 0, time.UTC)
			eDate = &t
		}
		return SemesterKeyInfo{
			ID:        fmt.Sprintf("%d-%d-s1", startYear, endYear),
			Label:     fmt.Sprintf("%d–%d Semester 1", startYear, endYear),
			StartDate: timePtr(*sDate),
			EndDate:   timePtr(*eDate),
		}
	}

	// Semester 2 (Winter/Spring: Feb - Jun)
	if ref.Month() >= time.February && ref.Month() <= time.June {
		startYear := ref.Year() - 1
		endYear := ref.Year()
		sDate := start
		if sDate == nil {
			t := time.Date(endYear, time.February, 1, 0, 0, 0, 0, time.UTC)
			sDate = &t
		}
		eDate := end
		if eDate == nil {
			t := time.Date(endYear, time.June, 30, 0, 0, 0, 0, time.UTC)
			eDate = &t
		}
		return SemesterKeyInfo{
			ID:        fmt.Sprintf("%d-%d-s2", startYear, endYear),
			Label:     fmt.Sprintf("%d–%d Semester 2", startYear, endYear),
			StartDate: timePtr(*sDate),
			EndDate:   timePtr(*eDate),
		}
	}

	// Summer School (Jul)
	sDate := start
	if sDate == nil {
		t := time.Date(ref.Year(), time.July, 1, 0, 0, 0, 0, time.UTC)
		sDate = &t
	}
	eDate := end
	if eDate == nil {
		t := time.Date(ref.Year(), time.July, 31, 0, 0, 0, 0, time.UTC)
		eDate = &t
	}
	return SemesterKeyInfo{
		ID:        fmt.Sprintf("%d-summer", ref.Year()),
		Label:     fmt.Sprintf("%d Summer School", ref.Year()),
		StartDate: timePtr(*sDate),
		EndDate:   timePtr(*eDate),
	}
}

// IsInProgress returns true when start <= today <= end using UTC date-only
// comparison to avoid timezone/DST drift.
func IsInProgress(sem Semester, now time.Time) bool {
	start := sem.EffectiveStartDate()
	end := sem.EffectiveEndDate()
	if start == nil || end == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	today := toUTCDate(now)
	startDay := toUTCDate(*start)
	endDay := toUTCDate(*end)
	if endDay.Before(startDay) {
		return false
	}
	return !today.Before(startDay) && !today.After(endDay)
}

// IsUpcoming returns true when start > today using UTC date-only comparison.
func IsUpcoming(sem Semester, now time.Time) bool {
	start := sem.EffectiveStartDate()
	if start == nil {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	today := toUTCDate(now)
	startDay := toUTCDate(*start)
	return startDay.After(today)
}

// SelectCurrentSemester picks the most relevant current semester using
// date-aware priority on non-archived semesters (falling back to all semesters
// only if all are archived):
//
//  1. In-progress semesters (start <= today <= end): prefers more graded
//     courses, then more total courses, then shorter term span (so a regular
//     semester beats a full-year course), then latest start date.
//  2. Started / recently ended semesters vs upcoming with live marks: if an
//     upcoming semester already has live marks and no started semester ended
//     within 14 days, picks earliest upcoming with marks; else picks most
//     recently ended started semester.
//  3. Only upcoming semesters: picks earliest starting semester.
//  4. Fallback: newest semester by CompareSemestersDesc.
func SelectCurrentSemester(semesters []Semester, now time.Time) *Semester {
	if len(semesters) == 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	var active []Semester
	for _, s := range semesters {
		if !s.IsArchived {
			active = append(active, s)
		}
	}
	pool := active
	if len(pool) == 0 {
		pool = append([]Semester(nil), semesters...)
	}

	today := toUTCDate(now)

	// 1. In-progress semesters (start <= today <= end)
	var inProgress []Semester
	for _, s := range pool {
		if IsInProgress(s, today) {
			inProgress = append(inProgress, s)
		}
	}
	if len(inProgress) > 0 {
		sort.SliceStable(inProgress, func(i, j int) bool {
			a, b := inProgress[i], inProgress[j]
			aGraded := countGradedCourses(a)
			bGraded := countGradedCourses(b)
			if aGraded != bGraded {
				return aGraded > bGraded
			}
			if len(a.Courses) != len(b.Courses) {
				return len(a.Courses) > len(b.Courses)
			}
			aSpan, aOk := semesterSpanDays(a)
			bSpan, bOk := semesterSpanDays(b)
			if aOk && bOk && aSpan != bSpan {
				return aSpan < bSpan
			}
			aStart := toUTCDate(*a.EffectiveStartDate())
			bStart := toUTCDate(*b.EffectiveStartDate())
			if !aStart.Equal(bStart) {
				return aStart.After(bStart)
			}
			return CompareSemestersDesc(a, b) < 0
		})
		chosen := inProgress[0]
		return &chosen
	}

	// Partition remaining pool into started and upcoming semesters.
	var started, upcoming []Semester
	for _, s := range pool {
		if IsUpcoming(s, today) {
			upcoming = append(upcoming, s)
			continue
		}
		start := s.EffectiveStartDate()
		end := s.EffectiveEndDate()
		hasLiveMarks := countGradedCourses(s) > 0
		var hasStarted bool
		if start != nil {
			hasStarted = !toUTCDate(*start).After(today)
		} else {
			hasStarted = (end != nil && !toUTCDate(*end).After(today)) || hasLiveMarks
		}
		if hasStarted {
			started = append(started, s)
		}
	}

	// 2. Started / recently ended semesters vs upcoming with live marks
	var upcomingWithMarks []Semester
	for _, s := range upcoming {
		if countGradedCourses(s) > 0 {
			upcomingWithMarks = append(upcomingWithMarks, s)
		}
	}
	hasRecentStarted := false
	for _, s := range started {
		end := s.EffectiveEndDate()
		if end == nil {
			hasRecentStarted = true
			break
		}
		daysSinceEnd := utcDateDiffDays(*end, today)
		if daysSinceEnd >= 0 && daysSinceEnd <= 14 {
			hasRecentStarted = true
			break
		}
	}

	if len(upcomingWithMarks) > 0 && !hasRecentStarted {
		sort.SliceStable(upcomingWithMarks, func(i, j int) bool {
			return compareUpcomingAsc(upcomingWithMarks[i], upcomingWithMarks[j]) < 0
		})
		chosen := upcomingWithMarks[0]
		return &chosen
	}

	if len(started) > 0 {
		sort.SliceStable(started, func(i, j int) bool {
			return CompareSemestersDesc(started[i], started[j]) < 0
		})
		chosen := started[0]
		return &chosen
	}

	// 3. Only upcoming semesters -> pick earliest starting semester
	if len(upcoming) > 0 {
		sort.SliceStable(upcoming, func(i, j int) bool {
			return compareUpcomingAsc(upcoming[i], upcoming[j]) < 0
		})
		chosen := upcoming[0]
		return &chosen
	}

	// 4. Fallback
	sorted := append([]Semester(nil), pool...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return CompareSemestersDesc(sorted[i], sorted[j]) < 0
	})
	chosen := sorted[0]
	return &chosen
}

// CalculateProgress calculates DST-safe UTC date-only calendar progress across a
// semester's effective start and end dates.
func CalculateProgress(sem Semester, now time.Time) *SemesterProgress {
	start := sem.EffectiveStartDate()
	end := sem.EffectiveEndDate()
	if start == nil || end == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	todayUTC := toUTCDate(now)
	startDayUTC := toUTCDate(*start)
	endDayUTC := toUTCDate(*end)

	totalDays := int(endDayUTC.Sub(startDayUTC) / (24 * time.Hour))
	if totalDays <= 0 {
		return nil
	}

	elapsedDays := int(todayUTC.Sub(startDayUTC) / (24 * time.Hour))
	clampedElapsed := elapsedDays
	if clampedElapsed < 0 {
		clampedElapsed = 0
	} else if clampedElapsed > totalDays {
		clampedElapsed = totalDays
	}

	fraction := float64(clampedElapsed) / float64(totalDays)
	remainingDays := totalDays - clampedElapsed
	if remainingDays < 0 {
		remainingDays = 0
	} else if remainingDays > totalDays {
		remainingDays = totalDays
	}

	isComplete := elapsedDays >= totalDays
	hasNotStarted := elapsedDays < 0

	var subtitle string
	switch {
	case hasNotStarted:
		daysUntil := -elapsedDays
		if daysUntil == 1 {
			subtitle = "Starts in 1 day"
		} else {
			subtitle = fmt.Sprintf("Starts in %d days", daysUntil)
		}
	case isComplete:
		subtitle = "Semester complete"
	default:
		if remainingDays == 1 {
			subtitle = "1 day left"
		} else {
			subtitle = fmt.Sprintf("%d days left", remainingDays)
		}
	}

	return &SemesterProgress{
		Fraction:      fraction,
		Percent:       fraction * 100.0,
		DaysRemaining: remainingDays,
		DaysElapsed:   elapsedDays,
		TotalDays:     totalDays,
		StartDate:     startDayUTC,
		EndDate:       endDayUTC,
		IsComplete:    isComplete,
		HasNotStarted: hasNotStarted,
		Subtitle:      subtitle,
	}
}

// BuildCourseID generates a stable course key scoped to a semester so courses
// can be cleanly merged even when subject_id disappears after marks close.
func BuildCourseID(semesterID, code, block, subjectID string) string {
	normCode := whitespaceRe.ReplaceAllString(strings.ToUpper(strings.TrimSpace(code)), "")
	if normCode != "" {
		normBlock := whitespaceRe.ReplaceAllString(strings.ToUpper(strings.TrimSpace(block)), "")
		if normBlock != "" {
			return semesterID + "::" + normCode + "::" + normBlock
		}
		return semesterID + "::" + normCode
	}
	normSubj := strings.TrimSpace(subjectID)
	if normSubj != "" {
		return semesterID + "::subj_" + normSubj
	}
	return fmt.Sprintf("%s::unknown_%d", semesterID, time.Now().UnixMilli())
}

// CompareSemestersDesc compares two semesters newest-first.
// Returns < 0 if a should sort before b, > 0 if b before a, 0 if equal.
func CompareSemestersDesc(a, b Semester) int {
	aDate := a.EffectiveEndDate()
	if aDate == nil {
		aDate = a.EffectiveStartDate()
	}
	bDate := b.EffectiveEndDate()
	if bDate == nil {
		bDate = b.EffectiveStartDate()
	}

	var aVal, bVal time.Time
	if aDate != nil {
		aVal = toUTCDate(*aDate)
	} else {
		aVal = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if bDate != nil {
		bVal = toUTCDate(*bDate)
	} else {
		bVal = time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	}

	if !aVal.Equal(bVal) {
		if aVal.After(bVal) {
			return -1
		}
		return 1
	}
	if a.ID > b.ID {
		return -1
	}
	if a.ID < b.ID {
		return 1
	}
	return 0
}

// FormatCourseMeta formats a concise course metadata summary (e.g. "Block 2 · Rm 214").
func FormatCourseMeta(c Course) string {
	var parts []string
	if b := strings.TrimSpace(c.Block); b != "" {
		lower := strings.ToLower(b)
		if strings.Contains(lower, "block") || strings.Contains(lower, "period") {
			parts = append(parts, b)
		} else {
			parts = append(parts, "Block "+b)
		}
	}
	if r := strings.TrimSpace(c.Room); r != "" {
		lower := strings.ToLower(r)
		if strings.Contains(lower, "rm") || strings.Contains(lower, "room") {
			parts = append(parts, r)
		} else {
			parts = append(parts, "Rm "+r)
		}
	}
	return strings.Join(parts, " · ")
}

func toUTCDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func utcDateDiffDays(from, to time.Time) int {
	return int(toUTCDate(to).Sub(toUTCDate(from)) / (24 * time.Hour))
}

func countGradedCourses(s Semester) int {
	n := 0
	for _, c := range s.Courses {
		if c.DisplayMark() != nil {
			n++
		}
	}
	return n
}

func semesterSpanDays(s Semester) (int, bool) {
	start := s.EffectiveStartDate()
	end := s.EffectiveEndDate()
	if start == nil || end == nil {
		return 0, false
	}
	days := utcDateDiffDays(*start, *end)
	if days < 0 {
		return 0, false
	}
	return days, true
}

func compareUpcomingAsc(a, b Semester) int {
	aStart := a.EffectiveStartDate()
	if aStart == nil {
		aStart = a.EffectiveEndDate()
	}
	bStart := b.EffectiveStartDate()
	if bStart == nil {
		bStart = b.EffectiveEndDate()
	}

	var aVal, bVal time.Time
	if aStart != nil {
		aVal = toUTCDate(*aStart)
	} else {
		aVal = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if bStart != nil {
		bVal = toUTCDate(*bStart)
	} else {
		bVal = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	}

	if !aVal.Equal(bVal) {
		if aVal.Before(bVal) {
			return -1
		}
		return 1
	}

	aSpan, aOk := semesterSpanDays(a)
	bSpan, bOk := semesterSpanDays(b)
	if aOk && bOk && aSpan != bSpan {
		if aSpan < bSpan {
			return -1
		}
		return 1
	}

	if a.ID < b.ID {
		return -1
	}
	if a.ID > b.ID {
		return 1
	}
	return 0
}

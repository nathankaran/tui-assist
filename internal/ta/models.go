package ta

import (
	"strings"
	"time"
)

// CategoryType represents an Ontario assessment achievement category.
type CategoryType string

const (
	CategoryK CategoryType = "K"
	CategoryT CategoryType = "T"
	CategoryC CategoryType = "C"
	CategoryA CategoryType = "A"
	CategoryO CategoryType = "O"
)

// AllCategories lists all categories in canonical K/T/C/A/O display order.
var AllCategories = []CategoryType{
	CategoryK,
	CategoryT,
	CategoryC,
	CategoryA,
	CategoryO,
}

// ShortCode returns the single-letter code ("K", "T", "C", "A", "O").
func (c CategoryType) ShortCode() string {
	return string(c)
}

// Label returns the human-readable Ontario category name.
func (c CategoryType) Label() string {
	switch c {
	case CategoryK:
		return "Knowledge / Understanding"
	case CategoryT:
		return "Thinking"
	case CategoryC:
		return "Communication"
	case CategoryA:
		return "Application"
	case CategoryO:
		return "Other / Culminating"
	default:
		return string(c)
	}
}

// ParseCategory maps a TeachAssist header or label string into a CategoryType.
// It strictly rejects "Comments" so teacher feedback columns are never mistaken
// for Communication.
func ParseCategory(raw string) (CategoryType, bool) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return "", false
	}
	if strings.Contains(norm, "comment") || strings.Contains(norm, "feedback") {
		return "", false
	}
	if norm == "k" || norm == "ku" || norm == "k/u" ||
		strings.Contains(norm, "knowledge") ||
		strings.Contains(norm, "understanding") {
		return CategoryK, true
	}
	if norm == "t" || norm == "ti" || norm == "t/i" ||
		strings.Contains(norm, "thinking") ||
		strings.Contains(norm, "inquiry") {
		return CategoryT, true
	}
	if norm == "c" || norm == "co" || norm == "comm" ||
		strings.Contains(norm, "communicat") {
		return CategoryC, true
	}
	if norm == "a" || norm == "ap" || norm == "app" ||
		strings.Contains(norm, "application") ||
		strings.Contains(norm, "applying") {
		return CategoryA, true
	}
	if norm == "o" || norm == "of" || norm == "o/f" || norm == "f" ||
		strings.Contains(norm, "other") ||
		strings.Contains(norm, "final") ||
		strings.Contains(norm, "culminat") ||
		strings.Contains(norm, "exam") {
		return CategoryO, true
	}
	return "", false
}

// CategoryScore represents a single category mark entry inside an assignment.
type CategoryScore struct {
	Category CategoryType `json:"category"`
	Earned   float64      `json:"earned"`
	Possible float64      `json:"possible"`
	Weight   float64      `json:"weight"`
	IsNoMark bool         `json:"isNoMark,omitempty"`
}

// Percentage returns the percentage score (0-100+), or nil if ungraded / no mark.
func (s CategoryScore) Percentage() *float64 {
	if s.IsNoMark || s.Possible <= 0 {
		return nil
	}
	pct := (s.Earned / s.Possible) * 100.0
	return &pct
}

// IsFormative returns true when the score does not count toward the course grade.
func (s CategoryScore) IsFormative() bool {
	return s.Weight <= 0 || s.IsNoMark
}

// Assignment represents a single graded or formative assessment in a course.
type Assignment struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	Scores     []CategoryScore `json:"scores"`
	Feedback   string          `json:"feedback,omitempty"`
	OrderIndex int             `json:"orderIndex"`
}

// IsFormativeOnly returns true when the assignment has no summative scores.
func (a Assignment) IsFormativeOnly() bool {
	if len(a.Scores) == 0 {
		return true
	}
	for _, s := range a.Scores {
		if !s.IsFormative() {
			return false
		}
	}
	return true
}

// WeightedAverage computes the weighted percentage across summative scores in
// the assignment, falling back to a simple mean of valid formative scores if
// all scores have zero weight.
func (a Assignment) WeightedAverage() *float64 {
	var weightedSum, totalWeight float64
	for _, s := range a.Scores {
		pct := s.Percentage()
		if pct != nil && s.Weight > 0 {
			weightedSum += *pct * s.Weight
			totalWeight += s.Weight
		}
	}
	if totalWeight > 0 {
		avg := weightedSum / totalWeight
		return &avg
	}

	var sum float64
	var count int
	for _, s := range a.Scores {
		if pct := s.Percentage(); pct != nil {
			sum += *pct
			count++
		}
	}
	if count == 0 {
		return nil
	}
	avg := sum / float64(count)
	return &avg
}

// CategoryWeight stores a category's syllabus weighting and optional TeachAssist
// reported current weight and student average.
type CategoryWeight struct {
	Category       CategoryType `json:"category"`
	CourseWeight   float64      `json:"courseWeight"`
	CurrentWeight  *float64     `json:"currentWeight,omitempty"`
	StudentAverage *float64     `json:"studentAverage,omitempty"`
}

// CourseStatus indicates whether a course's live grades are currently open,
// closed on TeachAssist with preserved cached grades, or hidden with no data.
type CourseStatus string

const (
	StatusOpen         CourseStatus = "open"
	StatusClosedCached CourseStatus = "closedCached"
	StatusHiddenNoData CourseStatus = "hiddenNoData"
)

// Course represents a single TeachAssist course and its detailed breakdown.
type Course struct {
	ID              string           `json:"id"`
	SemesterID      string           `json:"semesterId"`
	Code            string           `json:"code"`
	Name            string           `json:"name"`
	SubjectID       string           `json:"subjectId,omitempty"`
	ReportURL       string           `json:"reportUrl,omitempty"`
	Block           string           `json:"block,omitempty"`
	Room            string           `json:"room,omitempty"`
	StartDate       *time.Time       `json:"startDate,omitempty"`
	EndDate         *time.Time       `json:"endDate,omitempty"`
	CurrentMark     *float64         `json:"currentMark,omitempty"`
	MidtermMark     *float64         `json:"midtermMark,omitempty"`
	FinalMark       *float64         `json:"finalMark,omitempty"`
	Status          CourseStatus     `json:"status"`
	StatusNote      string           `json:"statusNote,omitempty"`
	LastSyncedAt    *time.Time       `json:"lastSyncedAt,omitempty"`
	LastMarkDelta   *float64         `json:"lastMarkDelta,omitempty"`
	CategoryWeights []CategoryWeight `json:"categoryWeights,omitempty"`
	Assignments     []Assignment     `json:"assignments,omitempty"`
}

// DisplayMark returns the primary mark to show: Final > Current > Midterm.
func (c Course) DisplayMark() *float64 {
	if c.FinalMark != nil {
		v := *c.FinalMark
		return &v
	}
	if c.CurrentMark != nil {
		v := *c.CurrentMark
		return &v
	}
	if c.MidtermMark != nil {
		v := *c.MidtermMark
		return &v
	}
	return nil
}

// HasSavedDetails reports whether the course has any preserved marks, weights,
// or assignments worth protecting when TeachAssist hides grades.
func (c Course) HasSavedDetails() bool {
	return c.DisplayMark() != nil || len(c.Assignments) > 0 || len(c.CategoryWeights) > 0
}

// CategoryAverages returns weighted category averages computed from summative
// assignment scores, falling back to reported CategoryWeight.StudentAverage
// for categories that have no graded assignment entries yet.
func (c Course) CategoryAverages() map[CategoryType]float64 {
	weightedSums := make(map[CategoryType]float64)
	totalWeights := make(map[CategoryType]float64)

	for _, asgn := range c.Assignments {
		for _, score := range asgn.Scores {
			if score.IsFormative() {
				continue
			}
			pct := score.Percentage()
			if pct == nil {
				continue
			}
			weightedSums[score.Category] += *pct * score.Weight
			totalWeights[score.Category] += score.Weight
		}
	}

	result := make(map[CategoryType]float64)
	for cat, w := range totalWeights {
		if w > 0 {
			result[cat] = weightedSums[cat] / w
		}
	}
	for _, cw := range c.CategoryWeights {
		if _, exists := result[cw.Category]; !exists && cw.StudentAverage != nil {
			result[cw.Category] = *cw.StudentAverage
		}
	}
	return result
}

// Semester groups courses belonging to a single Ontario school term.
type Semester struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	StartDate  *time.Time `json:"startDate,omitempty"`
	EndDate    *time.Time `json:"endDate,omitempty"`
	IsArchived bool       `json:"isArchived,omitempty"`
	Courses    []Course   `json:"courses"`
}

// AverageMark computes the unweighted mean of DisplayMark across courses with
// a mark, or returns nil if no courses have a mark.
func (s Semester) AverageMark() *float64 {
	var sum float64
	var count int
	for _, c := range s.Courses {
		if m := c.DisplayMark(); m != nil {
			sum += *m
			count++
		}
	}
	if count == 0 {
		return nil
	}
	avg := sum / float64(count)
	return &avg
}

// EffectiveStartDate returns StartDate if set, otherwise the earliest course StartDate.
func (s Semester) EffectiveStartDate() *time.Time {
	if s.StartDate != nil {
		t := *s.StartDate
		return &t
	}
	var earliest *time.Time
	for _, c := range s.Courses {
		if c.StartDate == nil {
			continue
		}
		if earliest == nil || c.StartDate.Before(*earliest) {
			t := *c.StartDate
			earliest = &t
		}
	}
	return earliest
}

// EffectiveEndDate returns EndDate if set, otherwise the latest course EndDate.
func (s Semester) EffectiveEndDate() *time.Time {
	if s.EndDate != nil {
		t := *s.EndDate
		return &t
	}
	var latest *time.Time
	for _, c := range s.Courses {
		if c.EndDate == nil {
			continue
		}
		if latest == nil || c.EndDate.After(*latest) {
			t := *c.EndDate
			latest = &t
		}
	}
	return latest
}

// SemesterProgress holds DST-safe calendar progress metrics for a semester.
type SemesterProgress struct {
	Fraction      float64
	Percent       float64
	DaysRemaining int
	DaysElapsed   int
	TotalDays     int
	StartDate     time.Time
	EndDate       time.Time
	IsComplete    bool
	HasNotStarted bool
	Subtitle      string
}

func floatPtr(v float64) *float64 {
	return &v
}

func timePtr(t time.Time) *time.Time {
	return &t
}

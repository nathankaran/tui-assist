package ta

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const cacheSchemaVersion = 1

type cachePayload struct {
	SchemaVersion int        `json:"schemaVersion"`
	LastUpdated   *time.Time `json:"lastUpdated,omitempty"`
	Semesters     []Semester `json:"semesters"`
}

// CacheStore manages a local JSON cache file of semesters and courses.
type CacheStore struct {
	Path string
}

// DefaultCachePath returns `~/.cache/tui-assist/grades.json` (via os.UserCacheDir).
func DefaultCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tui-assist", "grades.json"), nil
}

// DefaultCacheStore returns a CacheStore backed by DefaultCachePath.
func DefaultCacheStore() (*CacheStore, error) {
	p, err := DefaultCachePath()
	if err != nil {
		return nil, err
	}
	return &CacheStore{Path: p}, nil
}

// LoadCache loads cached semesters and the last update timestamp from the default cache path.
// Returns nil slice, nil timestamp, and nil error if the cache file does not exist yet.
func LoadCache() ([]Semester, *time.Time, error) {
	store, err := DefaultCacheStore()
	if err != nil {
		return nil, nil, err
	}
	return store.Load()
}

// MergeAndSave smart-merges freshly fetched courses into the default local JSON cache.
func MergeAndSave(fetched []Course, now time.Time) ([]Semester, error) {
	store, err := DefaultCacheStore()
	if err != nil {
		return nil, err
	}
	return store.MergeAndSave(fetched, now)
}

// ClearCache deletes the default local JSON cache file if present.
func ClearCache() error {
	store, err := DefaultCacheStore()
	if err != nil {
		return err
	}
	return store.Clear()
}

// Load reads semesters and the last update time from the store's JSON file.
func (s *CacheStore) Load() ([]Semester, *time.Time, error) {
	data, err := os.ReadFile(s.Path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	var payload cachePayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, nil, err
	}

	for i := range payload.Semesters {
		payload.Semesters[i].Courses = filterOutLunchCourses(payload.Semesters[i].Courses)
	}

	sortSemestersAndCourses(payload.Semesters)
	return payload.Semesters, payload.LastUpdated, nil
}

// Clear removes the cache file if it exists.
func (s *CacheStore) Clear() error {
	err := os.Remove(s.Path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// MergeAndSave smart-merges freshly fetched courses into the store without ever
// erasing saved grades, assignments, or category weights when TeachAssist hides
// or closes a course.
func (s *CacheStore) MergeAndSave(fetched []Course, now time.Time) ([]Semester, error) {
	if now.IsZero() {
		now = time.Now()
	}

	existingSemesters, _, err := s.Load()
	if err != nil {
		return nil, err
	}

	existingSemMap := make(map[string]Semester, len(existingSemesters))
	existingCourseByID := make(map[string]Course)
	existingBySemCode := make(map[string][]Course)

	for _, sem := range existingSemesters {
		existingSemMap[sem.ID] = sem
		for _, c := range sem.Courses {
			existingCourseByID[c.ID] = c
			ck := semesterCodeKey(c.SemesterID, c.Code)
			existingBySemCode[ck] = append(existingBySemCode[ck], c)
		}
	}

	// Group incoming courses by inferred semester key.
	grouped := make(map[string][]Course)
	keyInfos := make(map[string]SemesterKeyInfo)
	for _, raw := range fetched {
		if IsLunchCourse(raw.Code, raw.Name) {
			continue
		}
		info := InferSemesterKey(raw.StartDate, raw.EndDate, now)
		keyInfos[info.ID] = info
		raw.SemesterID = info.ID
		raw.ID = BuildCourseID(info.ID, raw.Code, raw.Block, raw.SubjectID)
		grouped[info.ID] = append(grouped[info.ID], raw)
	}

	resultSemMap := make(map[string]Semester, len(existingSemMap)+len(grouped))
	for id, sem := range existingSemMap {
		resultSemMap[id] = sem
	}

	touchedSemIDs := make(map[string]bool, len(grouped))

	for semID, incomingCourses := range grouped {
		touchedSemIDs[semID] = true
		info := keyInfos[semID]
		existingSem, hadSem := existingSemMap[semID]

		// Compute tightest semester start/end bounds across existing + incoming courses.
		var earliestStart, latestEnd *time.Time
		if hadSem && existingSem.StartDate != nil {
			earliestStart = timePtr(*existingSem.StartDate)
		}
		if hadSem && existingSem.EndDate != nil {
			latestEnd = timePtr(*existingSem.EndDate)
		}
		for _, c := range incomingCourses {
			if c.StartDate != nil && (earliestStart == nil || c.StartDate.Before(*earliestStart)) {
				earliestStart = timePtr(*c.StartDate)
			}
			if c.EndDate != nil && (latestEnd == nil || c.EndDate.After(*latestEnd)) {
				latestEnd = timePtr(*c.EndDate)
			}
		}
		if earliestStart == nil {
			earliestStart = info.StartDate
		}
		if latestEnd == nil {
			latestEnd = info.EndDate
		}

		label := info.Label
		if hadSem && existingSem.Label != "" && label == "" {
			label = existingSem.Label
		}

		// Track existing courses in this semester so untouched ones are preserved too.
		semCoursesByID := make(map[string]Course)
		if hadSem {
			for _, c := range existingSem.Courses {
				semCoursesByID[c.ID] = c
			}
		}

		incomingCountByCode := make(map[string]int)
		for _, c := range incomingCourses {
			ck := semesterCodeKey(c.SemesterID, c.Code)
			incomingCountByCode[ck]++
		}

		for _, incoming := range incomingCourses {
			var existingPtr *Course
			if ex, ok := existingCourseByID[incoming.ID]; ok {
				exCopy := ex
				existingPtr = &exCopy
			} else if strings.TrimSpace(incoming.Code) != "" {
				// Unique semesterID::code fallback when Block disappears after closing.
				ck := semesterCodeKey(incoming.SemesterID, incoming.Code)
				candidates := existingBySemCode[ck]
				if len(candidates) == 1 && incomingCountByCode[ck] == 1 {
					exCopy := candidates[0]
					existingPtr = &exCopy
				}
			}

			merged := mergeSingleCourse(existingPtr, incoming, now)
			// Remove old ID key if course matched via semesterID::code fallback.
			if existingPtr != nil && existingPtr.ID != merged.ID {
				delete(semCoursesByID, existingPtr.ID)
			}
			semCoursesByID[merged.ID] = merged
		}

		mergedCourses := make([]Course, 0, len(semCoursesByID))
		for _, c := range semCoursesByID {
			mergedCourses = append(mergedCourses, c)
		}

		candidate := Semester{
			ID:        semID,
			Label:     label,
			StartDate: earliestStart,
			EndDate:   latestEnd,
			Courses:   mergedCourses,
		}
		keepArchived := hadSem && existingSem.IsArchived && !IsInProgress(candidate, now)
		candidate.IsArchived = keepArchived
		resultSemMap[semID] = candidate
	}

	// Auto-archive older semesters no longer in the live feed when at least one
	// semester was synced.
	if len(touchedSemIDs) > 0 {
		for id, sem := range resultSemMap {
			if !touchedSemIDs[id] && !sem.IsArchived {
				sem.IsArchived = true
				resultSemMap[id] = sem
			}
		}
	}

	semesters := make([]Semester, 0, len(resultSemMap))
	for _, sem := range resultSemMap {
		semesters = append(semesters, sem)
	}
	sortSemestersAndCourses(semesters)

	if err := s.savePayload(cachePayload{
		SchemaVersion: cacheSchemaVersion,
		LastUpdated:   timePtr(now),
		Semesters:     semesters,
	}); err != nil {
		return nil, err
	}

	return semesters, nil
}

func mergeSingleCourse(existing *Course, incoming Course, now time.Time) Course {
	incomingIsClosed := incoming.Status != StatusOpen

	if existing == nil {
		merged := incoming
		if incomingIsClosed {
			if merged.HasSavedDetails() {
				merged.Status = StatusClosedCached
			} else {
				merged.Status = StatusHiddenNoData
			}
		} else {
			merged.Status = StatusOpen
		}
		merged.LastSyncedAt = timePtr(now)
		return merged
	}

	// Incoming course has hidden/closed marks: preserve all saved grades, weights,
	// assignments, and original LastSyncedAt!
	if incomingIsClosed {
		merged := *existing
		if incoming.Name != "" {
			merged.Name = incoming.Name
		}
		if incoming.Block != "" {
			merged.Block = incoming.Block
		}
		if incoming.Room != "" {
			merged.Room = incoming.Room
		}
		if incoming.StartDate != nil {
			merged.StartDate = incoming.StartDate
		}
		if incoming.EndDate != nil {
			merged.EndDate = incoming.EndDate
		}
		if incoming.MidtermMark != nil {
			merged.MidtermMark = incoming.MidtermMark
		}
		if incoming.FinalMark != nil {
			merged.FinalMark = incoming.FinalMark
		}

		if existing.HasSavedDetails() || incoming.HasSavedDetails() {
			merged.Status = StatusClosedCached
		} else {
			merged.Status = StatusHiddenNoData
		}
		if incoming.StatusNote != "" {
			merged.StatusNote = incoming.StatusNote
		} else {
			merged.StatusNote = "Marks currently closed on TeachAssist — showing last saved grades"
		}
		if merged.LastSyncedAt == nil {
			merged.LastSyncedAt = timePtr(now)
		}
		return merged
	}

	// Incoming course is open & live: update fields while preserving assignments/weights
	// if the report page temporarily returned empty.
	merged := *existing
	if incoming.ID != "" && incoming.Block != "" {
		merged.ID = incoming.ID
	}
	if incoming.Name != "" {
		merged.Name = incoming.Name
	}
	if incoming.SubjectID != "" {
		merged.SubjectID = incoming.SubjectID
	}
	if incoming.ReportURL != "" {
		merged.ReportURL = incoming.ReportURL
	}
	if incoming.Block != "" {
		merged.Block = incoming.Block
	}
	if incoming.Room != "" {
		merged.Room = incoming.Room
	}
	if incoming.StartDate != nil {
		merged.StartDate = incoming.StartDate
	}
	if incoming.EndDate != nil {
		merged.EndDate = incoming.EndDate
	}

	prevMark := existing.DisplayMark()

	if incoming.CurrentMark != nil {
		merged.CurrentMark = incoming.CurrentMark
	}
	if incoming.MidtermMark != nil {
		merged.MidtermMark = incoming.MidtermMark
	}
	if incoming.FinalMark != nil {
		merged.FinalMark = incoming.FinalMark
	}

	nextMark := merged.DisplayMark()
	if prevMark != nil && nextMark != nil {
		diff := *nextMark - *prevMark
		if math.Abs(diff) >= 0.05 {
			rounded := math.Round(diff*10) / 10
			merged.LastMarkDelta = &rounded
		}
	}

	if len(incoming.Assignments) > 0 {
		merged.Assignments = incoming.Assignments
	}
	if len(incoming.CategoryWeights) > 0 {
		merged.CategoryWeights = incoming.CategoryWeights
	}

	merged.Status = StatusOpen
	merged.StatusNote = ""
	merged.LastSyncedAt = timePtr(now)
	return merged
}

func (s *CacheStore) savePayload(payload cachePayload) error {
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".grades-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, s.Path)
}

func filterOutLunchCourses(courses []Course) []Course {
	if len(courses) == 0 {
		return courses
	}
	filtered := make([]Course, 0, len(courses))
	for _, c := range courses {
		if IsLunchCourse(c.Code, c.Name) {
			continue
		}
		filtered = append(filtered, c)
	}
	return filtered
}

func semesterCodeKey(semesterID, code string) string {
	norm := whitespaceRe.ReplaceAllString(strings.ToUpper(strings.TrimSpace(code)), "")
	return semesterID + "::" + norm
}

func sortSemestersAndCourses(semesters []Semester) {
	for i := range semesters {
		courses := semesters[i].Courses
		sort.SliceStable(courses, func(a, b int) bool {
			ba := courses[a].Block
			if ba == "" {
				ba = "ZZZ"
			}
			bb := courses[b].Block
			if bb == "" {
				bb = "ZZZ"
			}
			if ba != bb {
				return ba < bb
			}
			return courses[a].Code < courses[b].Code
		})
	}
	sort.SliceStable(semesters, func(i, j int) bool {
		return CompareSemestersDesc(semesters[i], semesters[j]) < 0
	})
}

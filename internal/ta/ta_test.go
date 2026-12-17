package ta

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func TestParseCategory(t *testing.T) {
	cases := []struct {
		raw  string
		want CategoryType
		ok   bool
	}{
		{"K", CategoryK, true},
		{"KU", CategoryK, true},
		{"Knowledge / Understanding", CategoryK, true},
		{"T", CategoryT, true},
		{"Thinking / Inquiry", CategoryT, true},
		{"C", CategoryC, true},
		{"Communication", CategoryC, true},
		{"Comm", CategoryC, true},
		{"A", CategoryA, true},
		{"Application", CategoryA, true},
		{"O", CategoryO, true},
		{"Final / Culminating", CategoryO, true},
		// Must strictly reject Comments & Feedback as Communication!
		{"Comments", "", false},
		{"Teacher Comments", "", false},
		{"Comment", "", false},
		{"Feedback", "", false},
		{"Assignment", "", false},
		{"", "", false},
	}

	for _, tc := range cases {
		got, ok := ParseCategory(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseCategory(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseDashboard(t *testing.T) {
	html := `
<html><body>
<table>
  <tr>
    <td>
      <table>
        <tr><th>Course Name</th><th>Date</th><th>Grade</th></tr>
        <tr>
          <td>MHF4U1-02<br>Advanced Functions<br>Block: 1 - Rm. 214</td>
          <td>2026-09-03 ~ 2027-01-29</td>
          <td><a href="viewReportOE.php?subject_id=10101&student_id=55555">current mark = 88.4%</a><br>MIDTERM MARK: 86</td>
        </tr>
        <tr>
          <td>ICS4U1-01 : Computer Science Period 2, Room 108</td>
          <td>2026-09-03 ~ 2027-01-29</td>
          <td><a href="viewReport.php?subject_id=10102">current mark = 94.3</a><br>FINAL MARK: 95.0%</td>
        </tr>
        <tr>
          <td>SPH4U1-03<br>Physics<br>Block 3 Rm 305</td>
          <td>2026-09-03 ~ 2027-01-29</td>
          <td>Please see teacher for current status regarding achievement in the course</td>
        </tr>
        <tr>
          <td>ENG4U1-04</td>
          <td>2026-09-03 ~ 2027-01-29</td>
          <td><a href="viewReport.php?subject_id=10104">85.2%</a></td>
        </tr>
      </table>
    </td>
  </tr>
</table>
</body></html>`

	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	courses := ParseDashboard(html, now)
	if len(courses) != 4 {
		t.Fatalf("expected 4 courses, got %d: %+v", len(courses), courses)
	}

	// Course 0: MHF4U1-02 with <br> lines, viewReportOE.php, current + midterm without %
	c0 := courses[0]
	if c0.Code != "MHF4U1-02" || c0.Name != "Advanced Functions" {
		t.Errorf("c0 code/name = (%q, %q), want (MHF4U1-02, Advanced Functions)", c0.Code, c0.Name)
	}
	if c0.Block != "1" || c0.Room != "214" {
		t.Errorf("c0 block/room = (%q, %q), want (1, 214)", c0.Block, c0.Room)
	}
	if c0.SubjectID != "10101" || c0.ReportURL != "viewReportOE.php?subject_id=10101&student_id=55555" {
		t.Errorf("c0 subject/reportURL = (%q, %q)", c0.SubjectID, c0.ReportURL)
	}
	if c0.CurrentMark == nil || !almostEqual(*c0.CurrentMark, 88.4, 0.01) {
		t.Errorf("c0 currentMark = %v, want 88.4", c0.CurrentMark)
	}
	if c0.MidtermMark == nil || !almostEqual(*c0.MidtermMark, 86.0, 0.01) {
		t.Errorf("c0 midtermMark = %v, want 86.0", c0.MidtermMark)
	}
	if c0.Status != StatusOpen {
		t.Errorf("c0 status = %q, want open", c0.Status)
	}

	// Course 1: single-line with Period 2, Room 108 stripped cleanly
	c1 := courses[1]
	if c1.Code != "ICS4U1-01" || c1.Name != "Computer Science" {
		t.Errorf("c1 code/name = (%q, %q), want (ICS4U1-01, Computer Science)", c1.Code, c1.Name)
	}
	if c1.Block != "2" || c1.Room != "108" {
		t.Errorf("c1 block/room = (%q, %q), want (2, 108)", c1.Block, c1.Room)
	}
	if c1.CurrentMark == nil || !almostEqual(*c1.CurrentMark, 94.3, 0.01) {
		t.Errorf("c1 currentMark = %v, want 94.3", c1.CurrentMark)
	}
	if c1.FinalMark == nil || !almostEqual(*c1.FinalMark, 95.0, 0.01) {
		t.Errorf("c1 finalMark = %v, want 95.0", c1.FinalMark)
	}

	// Course 2: closed course ("Please see teacher...")
	c2 := courses[2]
	if c2.Status != StatusHiddenNoData {
		t.Errorf("c2 status = %q, want hiddenNoData", c2.Status)
	}
	if !strings.Contains(strings.ToLower(c2.StatusNote), "please see teacher") {
		t.Errorf("c2 statusNote = %q", c2.StatusNote)
	}

	// Course 3: bare hyphenated code stays intact
	c3 := courses[3]
	if c3.Code != "ENG4U1-04" || c3.Name != "ENG4U1-04" {
		t.Errorf("c3 code/name = (%q, %q), want (ENG4U1-04, ENG4U1-04)", c3.Code, c3.Name)
	}
}

func TestParseCourseReport(t *testing.T) {
	// Put assignments table BEFORE weight table to ensure weight table is never hijacked.
	html := `
<html><body>
<div>Current Mark: 89.5%</div>
<table>
  <tr>
    <th>Assignment</th>
    <th>Knowledge / Understanding</th>
    <th>Thinking</th>
    <th>Communication</th>
    <th>Application</th>
    <th>Comments</th>
  </tr>
  <tr>
    <td>Unit 1 Test</td>
    <td>
      <table><tr><td>
        <table><tr><td>18 / 20<br>90%<br>weight=10</td></tr></table>
      </td></tr></table>
    </td>
    <td>8.5 / 10<br>85%<br>weight: 5</td>
    <td>9 / 10<br>90%<br>no weight</td>
    <td>no mark</td>
    <td>Comments: should not be Communication</td>
  </tr>
  <tr>
    <td colspan="6">Feedback: Great algebraic clarity!</td>
  </tr>
  <tr>
    <td>Formative Quiz</td>
    <td>9 / 10<br>90%<br>no weight</td>
    <td></td>
    <td></td>
    <td></td>
    <td></td>
  </tr>
</table>

<table>
  <tr>
    <th>Category</th>
    <th>Weighting</th>
    <th>Course Weighting</th>
    <th>Student Achievement</th>
  </tr>
  <tr><td>Knowledge / Understanding</td><td>25%</td><td>35.7%</td><td>90.0%</td></tr>
  <tr><td>Thinking</td><td>15%</td><td>21.4%</td><td>85.0%</td></tr>
  <tr><td>Communication</td><td>10%</td><td>14.3%</td><td>88.0%</td></tr>
  <tr><td>Application</td><td>20%</td><td>28.6%</td><td>87.5%</td></tr>
  <tr><td>Other</td><td>30%</td><td>0%</td><td></td></tr>
</table>
</body></html>`

	weights, assignments, reported := ParseCourseReport(html)

	if reported == nil || !almostEqual(*reported, 89.5, 0.01) {
		t.Fatalf("reported mark = %v, want 89.5", reported)
	}

	if len(weights) != 5 {
		t.Fatalf("expected 5 category weights, got %d: %+v", len(weights), weights)
	}
	if weights[0].Category != CategoryK || !almostEqual(weights[0].CourseWeight, 25, 0.01) ||
		weights[0].CurrentWeight == nil || !almostEqual(*weights[0].CurrentWeight, 35.7, 0.01) ||
		weights[0].StudentAverage == nil || !almostEqual(*weights[0].StudentAverage, 90.0, 0.01) {
		t.Errorf("unexpected K weight: %+v", weights[0])
	}

	if len(assignments) != 2 {
		t.Fatalf("expected 2 assignments, got %d: %+v", len(assignments), assignments)
	}

	a0 := assignments[0]
	if a0.Title != "Unit 1 Test" {
		t.Errorf("a0 title = %q", a0.Title)
	}
	if a0.Feedback != "Great algebraic clarity!" {
		t.Errorf("a0 feedback = %q, want %q", a0.Feedback, "Great algebraic clarity!")
	}
	// Doubly-nested <td> must produce exactly 1 Knowledge score, plus T, C (no weight), A (no mark) = 4 scores.
	if len(a0.Scores) != 4 {
		t.Fatalf("expected 4 scores in a0, got %d: %+v", len(a0.Scores), a0.Scores)
	}
	if a0.Scores[0].Category != CategoryK || a0.Scores[0].Earned != 18 || a0.Scores[0].Possible != 20 || a0.Scores[0].Weight != 10 {
		t.Errorf("unexpected K score: %+v", a0.Scores[0])
	}
	if a0.Scores[1].Category != CategoryT || a0.Scores[1].Earned != 8.5 || a0.Scores[1].Weight != 5 {
		t.Errorf("unexpected T score: %+v", a0.Scores[1])
	}
	if a0.Scores[2].Category != CategoryC || !a0.Scores[2].IsFormative() || a0.Scores[2].Weight != 0 {
		t.Errorf("unexpected C score (no weight): %+v", a0.Scores[2])
	}
	if a0.Scores[3].Category != CategoryA || !a0.Scores[3].IsNoMark || a0.Scores[3].Percentage() != nil {
		t.Errorf("unexpected A score (no mark): %+v", a0.Scores[3])
	}

	a1 := assignments[1]
	if !a1.IsFormativeOnly() {
		t.Errorf("expected Formative Quiz to be IsFormativeOnly")
	}
	if avg := a1.WeightedAverage(); avg == nil || !almostEqual(*avg, 90.0, 0.01) {
		t.Errorf("Formative Quiz WeightedAverage = %v, want 90.0", avg)
	}
}

func TestSemesterInferenceSelectionAndProgress(t *testing.T) {
	nowNov := time.Date(2026, time.November, 15, 10, 0, 0, 0, time.UTC)

	s1Start := time.Date(2026, time.September, 3, 0, 0, 0, 0, time.UTC)
	s1End := time.Date(2027, time.January, 29, 0, 0, 0, 0, time.UTC)
	s2Start := time.Date(2027, time.February, 2, 0, 0, 0, 0, time.UTC)
	s2End := time.Date(2027, time.June, 25, 0, 0, 0, 0, time.UTC)
	fyStart := time.Date(2026, time.September, 3, 0, 0, 0, 0, time.UTC)
	fyEnd := time.Date(2027, time.June, 25, 0, 0, 0, 0, time.UTC)
	sumStart := time.Date(2026, time.June, 29, 0, 0, 0, 0, time.UTC)
	sumEnd := time.Date(2026, time.July, 24, 0, 0, 0, 0, time.UTC)

	if info := InferSemesterKey(&s1Start, &s1End, nowNov); info.ID != "2026-2027-s1" {
		t.Errorf("sem1 ID = %q, want 2026-2027-s1", info.ID)
	}
	if info := InferSemesterKey(&s2Start, &s2End, nowNov); info.ID != "2026-2027-s2" {
		t.Errorf("sem2 ID = %q, want 2026-2027-s2", info.ID)
	}
	if info := InferSemesterKey(&fyStart, &fyEnd, nowNov); info.ID != "2026-2027-full" {
		t.Errorf("full-year ID = %q, want 2026-2027-full", info.ID)
	}
	if info := InferSemesterKey(&sumStart, &sumEnd, nowNov); info.ID != "2026-summer" {
		t.Errorf("summer ID = %q, want 2026-summer", info.ID)
	}

	// Pre-scheduled Sem 2 MUST NEVER beat in-progress Sem 1 in November!
	sem1 := Semester{
		ID:        "2026-2027-s1",
		Label:     "2026–2027 Semester 1",
		StartDate: &s1Start,
		EndDate:   &s1End,
		Courses: []Course{
			{ID: "c1", Code: "MHF4U1", CurrentMark: floatPtr(88.0), Status: StatusOpen},
		},
	}
	sem2Future := Semester{
		ID:        "2026-2027-s2",
		Label:     "2026–2027 Semester 2",
		StartDate: &s2Start,
		EndDate:   &s2End,
		Courses: []Course{
			{ID: "c2", Code: "MCV4U1", Status: StatusHiddenNoData},
			{ID: "c3", Code: "SCH4U1", Status: StatusHiddenNoData},
		},
	}

	selected := SelectCurrentSemester([]Semester{sem2Future, sem1}, nowNov)
	if selected == nil || selected.ID != "2026-2027-s1" {
		t.Fatalf("SelectCurrentSemester = %+v, want 2026-2027-s1", selected)
	}

	// DST-safe progress calculation across Nov DST transition (America/Toronto)
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		loc = time.UTC
	}
	localNov := time.Date(2026, time.November, 15, 23, 30, 0, 0, loc)
	prog := CalculateProgress(sem1, localNov)
	if prog == nil {
		t.Fatal("CalculateProgress returned nil")
	}
	// 2026-09-03 to 2027-01-29 = 148 days; 2026-09-03 to 2026-11-15 = 73 days; remaining = 75 days.
	if prog.TotalDays != 148 || prog.DaysElapsed != 73 || prog.DaysRemaining != 75 {
		t.Errorf("progress days = (elapsed=%d, rem=%d, total=%d), want (73, 75, 148)",
			prog.DaysElapsed, prog.DaysRemaining, prog.TotalDays)
	}
	if prog.Subtitle != "75 days left" {
		t.Errorf("progress subtitle = %q, want '75 days left'", prog.Subtitle)
	}
}

func TestSmartMergeCachePreservesClosedGrades(t *testing.T) {
	tmpDir := t.TempDir()
	store := &CacheStore{Path: filepath.Join(tmpDir, "grades.json")}

	s1Start := time.Date(2026, time.September, 3, 0, 0, 0, 0, time.UTC)
	s1End := time.Date(2027, time.January, 29, 0, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, time.November, 10, 14, 0, 0, 0, time.UTC)

	initialCourses := []Course{
		{
			Code:        "SPH4U1-03",
			Name:        "Physics",
			SubjectID:   "333",
			Block:       "3",
			Room:        "305",
			StartDate:   &s1Start,
			EndDate:     &s1End,
			CurrentMark: floatPtr(86.5),
			Status:      StatusOpen,
			CategoryWeights: []CategoryWeight{
				{Category: CategoryK, CourseWeight: 25, StudentAverage: floatPtr(88.0)},
			},
			Assignments: []Assignment{
				{
					ID:    "a1",
					Title: "Kinematics Test",
					Scores: []CategoryScore{
						{Category: CategoryK, Earned: 18, Possible: 20, Weight: 10},
					},
				},
			},
		},
	}

	sems1, err := store.MergeAndSave(initialCourses, t1)
	if err != nil {
		t.Fatalf("first MergeAndSave failed: %v", err)
	}
	if len(sems1) != 1 || len(sems1[0].Courses) != 1 {
		t.Fatalf("unexpected initial merge: %+v", sems1)
	}

	// Verify 0600 permissions
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatalf("stat cache file: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("cache file perms = %o, want 0600", info.Mode().Perm())
	}

	// Sync 2: teacher closes grades AND Block metadata disappears!
	t2 := t1.Add(48 * time.Hour)
	closedFeed := []Course{
		{
			Code:       "SPH4U1-03",
			Name:       "Physics",
			Block:      "", // disappeared!
			StartDate:  &s1Start,
			EndDate:    &s1End,
			Status:     StatusHiddenNoData,
			StatusNote: "Please see teacher for current status",
		},
	}

	sems2, err := store.MergeAndSave(closedFeed, t2)
	if err != nil {
		t.Fatalf("second MergeAndSave failed: %v", err)
	}
	if len(sems2) != 1 || len(sems2[0].Courses) != 1 {
		t.Fatalf("expected 1 merged course (no duplicate!), got %+v", sems2)
	}

	c := sems2[0].Courses[0]
	if c.Status != StatusClosedCached {
		t.Errorf("status = %q, want closedCached", c.Status)
	}
	if c.CurrentMark == nil || !almostEqual(*c.CurrentMark, 86.5, 0.01) {
		t.Errorf("saved CurrentMark lost: %v", c.CurrentMark)
	}
	if len(c.Assignments) != 1 || len(c.CategoryWeights) != 1 {
		t.Errorf("saved assignments/weights lost: asgn=%d weights=%d", len(c.Assignments), len(c.CategoryWeights))
	}
	if c.LastSyncedAt == nil || !c.LastSyncedAt.Equal(t1) {
		t.Errorf("LastSyncedAt = %v, want preserved %v", c.LastSyncedAt, t1)
	}
	if c.Block != "3" {
		t.Errorf("Block = %q, want preserved '3'", c.Block)
	}

	// Reload from disk and verify round-trip
	loaded, lastUpdated, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if lastUpdated == nil || !lastUpdated.Equal(t2) {
		t.Errorf("lastUpdated = %v, want %v", lastUpdated, t2)
	}
	if len(loaded) != 1 || len(loaded[0].Courses) != 1 || loaded[0].Courses[0].Status != StatusClosedCached {
		t.Errorf("reloaded cache mismatch: %+v", loaded)
	}

	if err := store.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	afterClear, _, err := store.Load()
	if err != nil || len(afterClear) != 0 {
		t.Errorf("after Clear Load = (%+v, %v), want empty nil", afterClear, err)
	}
}

func TestCredentialStorePriorityAndFallback(t *testing.T) {
	tmpDir := t.TempDir()
	fallbackPath := filepath.Join(tmpDir, "credentials.json")

	ring := map[string]string{}
	ringFail := false
	env := map[string]string{}

	store := &CredentialStore{
		FallbackPath: fallbackPath,
		Getenv:       func(k string) string { return env[k] },
		KeyringGet: func(service, user string) (string, error) {
			if ringFail {
				return "", errors.New("no secret service")
			}
			v, ok := ring[service+":"+user]
			if !ok {
				return "", errors.New("not found")
			}
			return v, nil
		},
		KeyringSet: func(service, user, val string) error {
			if ringFail {
				return errors.New("no secret service")
			}
			ring[service+":"+user] = val
			return nil
		},
		KeyringDel: func(service, user string) error {
			delete(ring, service+":"+user)
			return nil
		},
	}

	// 1. Save with keyring broken -> falls back to 0600 file
	ringFail = true
	if err := store.Save(Credentials{Username: "345678901", Password: "secret"}); err != nil {
		t.Fatalf("Save fallback failed: %v", err)
	}
	fi, err := os.Stat(fallbackPath)
	if err != nil {
		t.Fatalf("stat fallback credentials: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("fallback perms = %o, want 0600", fi.Mode().Perm())
	}
	creds, src, err := store.Load()
	if err != nil || src != "file" || creds == nil || creds.Username != "345678901" {
		t.Fatalf("Load file = (%+v, %q, %v)", creds, src, err)
	}

	// 2. Keyring working -> Save puts into keyring & deletes stale fallback file
	ringFail = false
	if err := store.Save(Credentials{Username: "111222333", Password: "pw2"}); err != nil {
		t.Fatalf("Save keyring failed: %v", err)
	}
	if _, err := os.Stat(fallbackPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected stale fallback file removed after keyring save")
	}
	creds, src, err = store.Load()
	if err != nil || src != "keyring" || creds == nil || creds.Username != "111222333" {
		t.Fatalf("Load keyring = (%+v, %q, %v)", creds, src, err)
	}

	// 3. Env vars take highest priority
	env["TA_USERNAME"] = "999888777"
	env["TA_PASSWORD"] = "envpw"
	creds, src, err = store.Load()
	if err != nil || src != "env" || creds == nil || creds.Username != "999888777" {
		t.Fatalf("Load env = (%+v, %q, %v)", creds, src, err)
	}

	// 4. Clear removes keyring & file
	delete(env, "TA_USERNAME")
	delete(env, "TA_PASSWORD")
	if err := store.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	creds, src, err = store.Load()
	if err != nil || creds != nil || src != "" {
		t.Fatalf("after Clear Load = (%+v, %q, %v), want nil", creds, src, err)
	}
}

func TestDemoSemesters(t *testing.T) {
	now := time.Date(2026, time.December, 14, 15, 0, 0, 0, time.UTC)
	sems := DemoSemesters(now)
	if len(sems) < 1 {
		t.Fatal("expected demo semesters")
	}
	cur := SelectCurrentSemester(sems, now)
	if cur == nil {
		t.Fatal("expected selected current demo semester")
	}
	prog := CalculateProgress(*cur, now)
	if prog == nil || prog.Percent < 65 || prog.Percent > 69 {
		t.Errorf("demo semester progress = %+v, want ~67%%", prog)
	}
	hasClosedCached := false
	for _, c := range cur.Courses {
		if strings.HasPrefix(c.Code, "SPH4U1") && c.Status == StatusClosedCached && c.DisplayMark() != nil {
			hasClosedCached = true
		}
	}
	if !hasClosedCached {
		t.Error("expected SPH4U1 in DemoSemesters to be StatusClosedCached with preserved mark")
	}
}

func TestClientLoginAndFetchAllCourses(t *testing.T) {
	var dashHits atomic.Int32
	var gotNCFormInfo atomic.Bool
	var gotReportOE atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify Chrome User-Agent on every request
		if !strings.Contains(r.Header.Get("User-Agent"), "Chrome/") {
			t.Errorf("missing Chrome User-Agent: %q", r.Header.Get("User-Agent"))
		}

		switch r.URL.Path {
		case "/live/index.php":
			if r.Method == http.MethodGet {
				http.SetCookie(w, &http.Cookie{Name: "BNES_pre", Value: "waf123", Path: "/"})
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`
					<html><body>
					<form id="loginform" method="POST" action="index.php">
						<input type="hidden" name="subject_id" value="0">
						<input type="hidden" name="__ncforminfo" value="barracuda-token-xyz">
						<input type="text" name="username">
						<input type="password" name="password">
						<input type="submit" name="submit" value="Login">
					</form>
					</body></html>`))
				return
			}
			if r.Method == http.MethodPost {
				if r.Header.Get("Origin") == "" || !strings.HasSuffix(r.Header.Get("Referer"), "/live/index.php") {
					t.Errorf("missing Origin/Referer on login POST: Origin=%q Referer=%q",
						r.Header.Get("Origin"), r.Header.Get("Referer"))
				}
				if err := r.ParseForm(); err != nil {
					http.Error(w, "bad form", http.StatusBadRequest)
					return
				}
				if r.FormValue("__ncforminfo") == "barracuda-token-xyz" {
					gotNCFormInfo.Store(true)
				}
				if r.FormValue("username") == "blocked" {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
				if r.FormValue("username") != "345678901" || r.FormValue("password") != "validpass" {
					w.Header().Set("Location", "index.php?error_message=Invalid+Login")
					w.WriteHeader(http.StatusFound)
					return
				}
				http.SetCookie(w, &http.Cookie{Name: "session_token", Value: "tok_live_1", Path: "/"})
				http.SetCookie(w, &http.Cookie{Name: "student_id", Value: "55555", Path: "/"})
				w.Header().Set("Location", "students/listReports.php?student_id=55555")
				w.WriteHeader(http.StatusFound)
				return
			}

		case "/live/students/listReports.php":
			dashHits.Add(1)
			if r.URL.Query().Get("student_id") != "55555" {
				t.Errorf("missing student_id query param on listReports.php: %q", r.URL.RawQuery)
			}
			ck, err := r.Cookie("session_token")
			if err != nil || ck.Value != "tok_live_1" {
				http.Redirect(w, r, "/live/index.php", http.StatusFound)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`
				<html><body>
				<table>
					<tr><th>Course</th><th>Date</th><th>Grade</th></tr>
					<tr>
						<td>MHF4U1-02<br>Advanced Functions<br>Block 1 Rm 214</td>
						<td>2026-09-03 ~ 2027-01-29</td>
						<td><a href="viewReportOE.php?subject_id=7777&student_id=55555">current mark = 91.2%</a></td>
					</tr>
					<tr>
						<td>SPH4U1-03<br>Physics<br>Block 3 Rm 305</td>
						<td>2026-09-03 ~ 2027-01-29</td>
						<td>Please see teacher for current status</td>
					</tr>
				</table>
				</body></html>`))
			return

		case "/live/students/viewReportOE.php":
			gotReportOE.Store(true)
			if r.URL.Query().Get("subject_id") != "7777" || r.URL.Query().Get("student_id") != "55555" {
				t.Errorf("unexpected viewReportOE query: %q", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`
				<html><body>
				<table>
					<tr><th>Category</th><th>Weighting</th><th>Course Weighting</th><th>Student Achievement</th></tr>
					<tr><td>Knowledge</td><td>30%</td><td>42.9%</td><td>92.0%</td></tr>
					<tr><td>Thinking</td><td>20%</td><td>28.6%</td><td>90.0%</td></tr>
				</table>
				<table>
					<tr><th>Assignment</th><th>K</th><th>T</th><th>C</th><th>A</th></tr>
					<tr>
						<td>Unit 1 Test</td>
						<td>23 / 25<br>92%<br>weight=10</td>
						<td>9 / 10<br>90%<br>weight=5</td>
						<td></td>
						<td></td>
					</tr>
				</table>
				</body></html>`))
			return
		}

		http.NotFound(w, r)
	}))
	defer srv.Close()

	ctx := context.Background()

	// 1. Happy path login + fetch
	client := NewClient(WithBaseURL(srv.URL+"/live"), WithHTTPClient(srv.Client()))
	if err := client.Login(ctx, "345678901", "validpass"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if !gotNCFormInfo.Load() {
		t.Error("expected __ncforminfo hidden field to be submitted on login POST")
	}
	if !client.HasSession() {
		t.Error("expected client.HasSession() == true after login")
	}

	courses, err := client.FetchAllCourses(ctx)
	if err != nil {
		t.Fatalf("FetchAllCourses failed: %v", err)
	}
	// Dashboard HTML cached from login redirect should be reused (only 1 hit!).
	if dashHits.Load() != 1 {
		t.Errorf("dashboard hits = %d, want 1 (cached post-login dashboard reused)", dashHits.Load())
	}
	if !gotReportOE.Load() {
		t.Error("expected FetchAllCourses to follow viewReportOE.php link")
	}
	if len(courses) != 2 {
		t.Fatalf("expected 2 courses, got %d", len(courses))
	}
	if len(courses[0].Assignments) != 1 || len(courses[0].CategoryWeights) != 2 {
		t.Errorf("expected enriched course 0, got assignments=%d weights=%d",
			len(courses[0].Assignments), len(courses[0].CategoryWeights))
	}
	if courses[1].Status != StatusHiddenNoData {
		t.Errorf("expected course 1 hiddenNoData, got %q", courses[1].Status)
	}

	// 2. Invalid credentials
	badClient := NewClient(WithBaseURL(srv.URL+"/live"), WithHTTPClient(srv.Client()))
	err = badClient.Login(ctx, "345678901", "wrongpass")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("invalid login error = %v, want ErrInvalidCredentials", err)
	}

	// 3. HTTP 403 Forbidden
	wafClient := NewClient(WithBaseURL(srv.URL+"/live"), WithHTTPClient(srv.Client()))
	err = wafClient.Login(ctx, "blocked", "any")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("403 login error = %v, want ErrForbidden", err)
	}
}

func TestClientAutoReloginOnExpiredSession(t *testing.T) {
	var loginPosts atomic.Int32
	var dashCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live/index.php":
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<form id="loginform" method="POST" action="index.php"><input type="text" name="username"><input type="password" name="password"></form>`))
				return
			}
			n := loginPosts.Add(1)
			tok := "tok_1"
			if n >= 2 {
				tok = "tok_2"
			}
			http.SetCookie(w, &http.Cookie{Name: "session_token", Value: tok, Path: "/"})
			w.Header().Set("Location", "students/listReports.php?student_id=42")
			w.WriteHeader(http.StatusFound)
			return

		case "/live/students/listReports.php":
			call := dashCalls.Add(1)
			ck, _ := r.Cookie("session_token")
			// Simulate session expiry on the 2nd dashboard fetch (first post-cache fetch)
			if call == 2 && (ck == nil || ck.Value == "tok_1") {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<form id="loginform"><input type="text" name="username"><input type="password" name="password"></form>`))
				return
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<table><tr><td>MHF4U1-01<br>Adv Functions</td><td>2026-09-03 ~ 2027-01-29</td><td>current mark = 90.0%</td></tr></table>`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	now := time.Date(2026, time.November, 1, 12, 0, 0, 0, time.UTC)
	client := NewClient(
		WithBaseURL(srv.URL+"/live"),
		WithHTTPClient(srv.Client()),
		WithNow(func() time.Time { return now }),
	)
	ctx := context.Background()

	if err := client.Login(ctx, "345678901", "pw"); err != nil {
		t.Fatalf("initial Login failed: %v", err)
	}
	if _, err := client.FetchAllCourses(ctx); err != nil {
		t.Fatalf("first FetchAllCourses failed: %v", err)
	}

	// Advance clock past 30s dashboard cache TTL so FetchAllCourses hits server & gets login bounce.
	now = now.Add(2 * time.Minute)
	courses, err := client.FetchAllCourses(ctx)
	if err != nil {
		t.Fatalf("second FetchAllCourses (after expiry) failed: %v", err)
	}
	if loginPosts.Load() != 2 {
		t.Errorf("loginPosts = %d, want 2 (initial + auto-relogin)", loginPosts.Load())
	}
	if len(courses) != 1 || courses[0].Code != "MHF4U1-01" {
		t.Errorf("unexpected courses after auto-relogin: %+v", courses)
	}
}

func TestCourseCategoryAveragesAndSemesterAverage(t *testing.T) {
	c := Course{
		Code:        "MHF4U1-02",
		CurrentMark: floatPtr(88.0),
		CategoryWeights: []CategoryWeight{
			{Category: CategoryK, CourseWeight: 25, StudentAverage: floatPtr(70.0)},
			{Category: CategoryC, CourseWeight: 15, StudentAverage: floatPtr(91.5)},
		},
		Assignments: []Assignment{
			{
				ID:    "a1",
				Title: "Test 1",
				Scores: []CategoryScore{
					{Category: CategoryK, Earned: 18, Possible: 20, Weight: 10}, // 90%
					{Category: CategoryK, Earned: 5, Possible: 10, Weight: 0},   // formative, excluded
				},
			},
			{
				ID:    "a2",
				Title: "Test 2",
				Scores: []CategoryScore{
					{Category: CategoryK, Earned: 16, Possible: 20, Weight: 10}, // 80%
				},
			},
		},
	}

	avgs := c.CategoryAverages()
	if !almostEqual(avgs[CategoryK], 85.0, 0.01) {
		t.Errorf("CategoryK average = %v, want 85.0", avgs[CategoryK])
	}
	if !almostEqual(avgs[CategoryC], 91.5, 0.01) {
		t.Errorf("CategoryC fallback average = %v, want 91.5", avgs[CategoryC])
	}

	sem := Semester{
		ID: "s1",
		Courses: []Course{
			c,
			{Code: "ICS4U1-01", CurrentMark: floatPtr(94.0)},
			{Code: "SPH4U1-03"}, // no mark
		},
	}
	avg := sem.AverageMark()
	if avg == nil || !almostEqual(*avg, 91.0, 0.01) {
		t.Errorf("Semester.AverageMark = %v, want 91.0", avg)
	}
}

func TestParseDashboardNoFalsePositiveRoomOrBlock(t *testing.T) {
	html := `
<html><body>
<table>
  <tr><th>Course</th><th>Date</th><th>Grade</th></tr>
  <tr>
    <td>BTA3O1-01 : Information Management</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td>current mark = 89.0%</td>
  </tr>
  <tr>
    <td>LWGBD1-01 : German</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td>current mark = 92.0%</td>
  </tr>
  <tr>
    <td>ADA3M1-01 : Dramatic Performance &amp; Periodic Workshop</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td>current mark = 87.0%</td>
  </tr>
</table>
</body></html>`

	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	courses := ParseDashboard(html, now)
	if len(courses) != 3 {
		t.Fatalf("expected 3 courses, got %d", len(courses))
	}
	for _, c := range courses {
		if c.Room != "" {
			t.Errorf("course %q (%q) falsely extracted Room=%q", c.Code, c.Name, c.Room)
		}
		if c.Block != "" {
			t.Errorf("course %q (%q) falsely extracted Block=%q", c.Code, c.Name, c.Block)
		}
	}
}

func TestClientBarracudaLiveWinsCookieJarAndFailedLoginClearsSession(t *testing.T) {
	var seenBNES atomic.Value
	var seenSession atomic.Value
	var sawStudentIDOnRedirectHop atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live/index.php":
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "text/html")
				_, _ = w.Write([]byte(`<form id="loginform" method="POST" action="index.php"><input type="text" name="username"><input type="password" name="password"></form>`))
				return
			}
			_ = r.ParseForm()
			if r.FormValue("username") == "fail_after_cookie" {
				// Server sets a student_id cookie AND bounces with error_message=
				w.Header().Add("Set-Cookie", "student_id=99999; Path=/")
				w.Header().Add("Set-Cookie", "session_token=deleted; Path=/")
				w.Header().Set("Location", "index.php?error_message=Invalid")
				w.WriteHeader(http.StatusFound)
				return
			}
			// Interleaved live cookie THEN expired/deleted cookie for same name,
			// Barracuda BNES_* Base64 cookie with + / =, and Max-Age=3600 overriding past Expires.
			w.Header().Add("Set-Cookie", "session_token=tok_live_abc; Path=/; Max-Age=3600; expires=Thu, 01-Jan-1970 00:00:00 GMT")
			w.Header().Add("Set-Cookie", "session_token=deleted; expires=Thu, 01-Jan-1970 00:00:00 GMT; Path=/")
			w.Header().Add("Set-Cookie", "BNES_session_token=YWJj+ZGVm/123==; Path=/")
			w.Header().Add("Set-Cookie", "BNES_session_token=deleted; expires=Thu, 01-Jan-1970 00:00:00 GMT; Path=/")
			w.Header().Add("Set-Cookie", "student_id=55555; Path=/")
			// Multi-hop redirect: index.php -> students/bounce.php -> students/listReports.php (without student_id!)
			w.Header().Set("Location", "students/bounce.php")
			w.WriteHeader(http.StatusFound)
			return

		case "/live/students/bounce.php":
			w.Header().Set("Location", "listReports.php")
			w.WriteHeader(http.StatusFound)
			return

		case "/live/students/listReports.php":
			if ck, err := r.Cookie("session_token"); err == nil {
				seenSession.Store(ck.Value)
			}
			if ck, err := r.Cookie("BNES_session_token"); err == nil {
				seenBNES.Store(ck.Value)
			}
			if r.URL.Query().Get("student_id") == "55555" {
				sawStudentIDOnRedirectHop.Store(true)
			}
			w.Header().Set("Content-Type", "text/html")
			// Include a different student_id=11111 in unrelated HTML text; must NOT overwrite 55555!
			_, _ = w.Write([]byte(`
				<html><body>
				<a href="other.php?student_id=11111">help</a>
				<table>
					<tr><td>MHF4U1-02<br>Adv Functions</td><td>2026-09-03 ~ 2027-01-29</td><td><a href="viewReport.php?subject_id=77">current mark = 90.0%</a></td></tr>
				</table>
				</body></html>`))
			return

		case "/live/students/viewReport.php":
			if r.URL.Query().Get("student_id") != "55555" {
				t.Errorf("student_id on viewReport = %q, want 55555 (must not be overwritten by HTML body)", r.URL.Query().Get("student_id"))
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><body></body></html>`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	ctx := context.Background()

	// 1. Live-wins cookie jar & multi-hop student_id injection
	client := NewClient(WithBaseURL(srv.URL+"/live"), WithHTTPClient(srv.Client()))
	if err := client.Login(ctx, "345678901", "ok"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if v, _ := seenSession.Load().(string); v != "tok_live_abc" {
		t.Errorf("session_token sent = %q, want tok_live_abc", v)
	}
	if v, _ := seenBNES.Load().(string); v != "YWJj+ZGVm/123==" {
		t.Errorf("BNES_session_token sent = %q, want YWJj+ZGVm/123==", v)
	}
	if !sawStudentIDOnRedirectHop.Load() {
		t.Error("expected student_id=55555 injected on multi-hop redirect to listReports.php")
	}
	if _, err := client.FetchAllCourses(ctx); err != nil {
		t.Fatalf("FetchAllCourses failed: %v", err)
	}

	// 2. Failed login must wipe stale session state completely
	err := client.Login(ctx, "fail_after_cookie", "bad")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if client.HasSession() {
		t.Error("expected HasSession() == false after failed Login")
	}
}

func TestSmartMergeCacheUpgradesCourseIDWhenBlockAppears(t *testing.T) {
	tmpDir := t.TempDir()
	store := &CacheStore{Path: filepath.Join(tmpDir, "grades.json")}

	s1Start := time.Date(2026, time.September, 3, 0, 0, 0, 0, time.UTC)
	s1End := time.Date(2027, time.January, 29, 0, 0, 0, 0, time.UTC)
	t1 := time.Date(2026, time.October, 1, 12, 0, 0, 0, time.UTC)

	// First sync: cached without Block -> ID is "2026-2027-s1::MHF4U1-02"
	_, err := store.MergeAndSave([]Course{
		{
			Code:        "MHF4U1-02",
			Name:        "Advanced Functions",
			StartDate:   &s1Start,
			EndDate:     &s1End,
			CurrentMark: floatPtr(85.0),
			Status:      StatusOpen,
		},
	}, t1)
	if err != nil {
		t.Fatalf("first merge failed: %v", err)
	}

	// Second sync: Block "2" appears -> should upgrade ID cleanly without duplicating course!
	sems, err := store.MergeAndSave([]Course{
		{
			Code:        "MHF4U1-02",
			Name:        "Advanced Functions",
			Block:       "2",
			StartDate:   &s1Start,
			EndDate:     &s1End,
			CurrentMark: floatPtr(88.0),
			Status:      StatusOpen,
		},
	}, t1.Add(time.Hour))
	if err != nil {
		t.Fatalf("second merge failed: %v", err)
	}
	if len(sems) != 1 || len(sems[0].Courses) != 1 {
		t.Fatalf("expected 1 upgraded course, got %+v", sems)
	}
	c := sems[0].Courses[0]
	if c.ID != "2026-2027-s1::MHF4U1-02::2" || c.Block != "2" {
		t.Errorf("upgraded course = (ID=%q, Block=%q), want (2026-2027-s1::MHF4U1-02::2, 2)", c.ID, c.Block)
	}
	if c.LastMarkDelta == nil || !almostEqual(*c.LastMarkDelta, 3.0, 0.01) {
		t.Errorf("expected LastMarkDelta +3.0 preserved across ID upgrade, got %v", c.LastMarkDelta)
	}
}

func TestIsLunchCourse(t *testing.T) {
	cases := []struct {
		code string
		name string
		want bool
	}{
		{"LUNCH", "LUNCH", true},
		{"  lunch  ", "", true},
		{"LUNCH1", "LUNCH1", true},
		{"LUNCH-01", "LUNCH-01", true},
		{"LUNCH1-03", "Lunch Period", true},
		{"LUNCHA", "Spare", true},
		{"LUNCH_02", "", true},
		{"PER3", "Lunch", true},
		{"PER3", "  lunch  ", true},
		{"PER3", "Lunch Period", true},
		{"PER3", "Lunch - Period 3", true},
		{"PER3", "Lunch: Block 3", true},
		{"PER3", "Lunch/Break", true},
		// Unrelated courses must NOT match
		{"MHF4U1-02", "Advanced Functions", false},
		{"HFN2O1-01", "Food and Nutrition", false},
		{"ENG4U1-01", "Lunchtime Literature", false},
		{"ADA3M1-01", "Pre-Lunch Drama", false},
		{"", "", false},
	}

	for _, tc := range cases {
		if got := IsLunchCourse(tc.code, tc.name); got != tc.want {
			t.Errorf("IsLunchCourse(%q, %q) = %v, want %v", tc.code, tc.name, got, tc.want)
		}
	}
}

func TestParseDashboardExcludesLunchCourses(t *testing.T) {
	html := `
<html><body>
<table>
  <tr><th>Course Name</th><th>Date</th><th>Grade</th></tr>
  <tr>
    <td>MHF4U1-02<br>Advanced Functions<br>Block: 1 - Rm. 214</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td><a href="viewReport.php?subject_id=10101">current mark = 88.4%</a></td>
  </tr>
  <tr>
    <td>LUNCH<br>Block: 3 - Rm. CAFE</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td>Please see teacher for current status regarding achievement in the course</td>
  </tr>
  <tr>
    <td>LUNCH1-02<br>Lunch Period<br>Block: 3</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td>Please see teacher for current status regarding achievement in the course</td>
  </tr>
  <tr>
    <td>PER3-01 : Lunch - Period 3</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td>Not available</td>
  </tr>
  <tr>
    <td>ICS4U1-01 : Computer Science<br>Block: 4 - Rm. 108</td>
    <td>2026-09-03 ~ 2027-01-29</td>
    <td><a href="viewReport.php?subject_id=10102">current mark = 94.3%</a></td>
  </tr>
</table>
</body></html>`

	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)
	courses := ParseDashboard(html, now)
	if len(courses) != 2 {
		t.Fatalf("expected 2 non-lunch courses, got %d: %+v", len(courses), courses)
	}
	if courses[0].Code != "MHF4U1-02" || courses[1].Code != "ICS4U1-01" {
		t.Errorf("unexpected remaining courses: %+v", courses)
	}
}

func TestCachePrunesExistingAndIncomingLunchCourses(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "grades.json")
	store := &CacheStore{Path: cachePath}

	// Seed a legacy cache file on disk containing cached LUNCH entries.
	legacyJSON := `{
  "schemaVersion": 1,
  "lastUpdated": "2026-11-10T14:00:00Z",
  "semesters": [
    {
      "id": "2026-2027-s1",
      "label": "2026–2027 Semester 1",
      "startDate": "2026-09-03T00:00:00Z",
      "endDate": "2027-01-29T00:00:00Z",
      "courses": [
        {
          "id": "2026-2027-s1::MHF4U1-02::1",
          "semesterId": "2026-2027-s1",
          "code": "MHF4U1-02",
          "name": "Advanced Functions",
          "block": "1",
          "currentMark": 89.5,
          "status": "open"
        },
        {
          "id": "2026-2027-s1::LUNCH::3",
          "semesterId": "2026-2027-s1",
          "code": "LUNCH",
          "name": "LUNCH",
          "block": "3",
          "status": "hiddenNoData"
        },
        {
          "id": "2026-2027-s1::LUNCH1-02::3",
          "semesterId": "2026-2027-s1",
          "code": "LUNCH1-02",
          "name": "Lunch Period",
          "block": "3",
          "status": "closedCached"
        }
      ]
    }
  ]
}
`
	if err := os.WriteFile(cachePath, []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("seed legacy cache failed: %v", err)
	}

	// 1. Load() immediately filters out already-cached lunch courses.
	loaded, _, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded) != 1 || len(loaded[0].Courses) != 1 || loaded[0].Courses[0].Code != "MHF4U1-02" {
		t.Fatalf("expected Load() to filter out lunch courses, got %+v", loaded)
	}

	// 2. MergeAndSave() prunes legacy lunch courses from disk AND skips any incoming lunch courses.
	s1Start := time.Date(2026, time.September, 3, 0, 0, 0, 0, time.UTC)
	s1End := time.Date(2027, time.January, 29, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.November, 15, 12, 0, 0, 0, time.UTC)

	merged, err := store.MergeAndSave([]Course{
		{
			Code:        "MHF4U1-02",
			Name:        "Advanced Functions",
			Block:       "1",
			StartDate:   &s1Start,
			EndDate:     &s1End,
			CurrentMark: floatPtr(90.0),
			Status:      StatusOpen,
		},
		{
			Code:      "LUNCHA",
			Name:      "Lunch - Period 3",
			Block:     "3",
			StartDate: &s1Start,
			EndDate:   &s1End,
			Status:    StatusHiddenNoData,
		},
	}, now)
	if err != nil {
		t.Fatalf("MergeAndSave failed: %v", err)
	}
	if len(merged) != 1 || len(merged[0].Courses) != 1 || merged[0].Courses[0].Code != "MHF4U1-02" {
		t.Fatalf("expected only MHF4U1-02 after MergeAndSave, got %+v", merged)
	}

	// Verify the persisted JSON file on disk contains no LUNCH entries at all.
	rawBytes, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("read persisted cache failed: %v", err)
	}
	if strings.Contains(strings.ToUpper(string(rawBytes)), "LUNCH") {
		t.Errorf("expected persisted cache JSON to have all LUNCH courses pruned, got:\n%s", string(rawBytes))
	}
}




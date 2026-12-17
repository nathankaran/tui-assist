package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/nathankaran/tui-assist/internal/ta"
)

type fakeBackend struct {
	loginErr   error
	fetchErr   error
	courses    []ta.Course
	hasSession bool
	cleared    bool
}

func (f *fakeBackend) Login(_ context.Context, _, _ string) error {
	if f.loginErr != nil {
		return f.loginErr
	}
	f.hasSession = true
	return nil
}

func (f *fakeBackend) FetchAllCourses(_ context.Context) ([]ta.Course, error) {
	if f.fetchErr != nil {
		return nil, f.fetchErr
	}
	return f.courses, nil
}

func (f *fakeBackend) HasSession() bool { return f.hasSession }
func (f *fakeBackend) ClearSession() {
	f.hasSession = false
	f.cleared = true
}

func fixedNow() time.Time {
	return time.Date(2026, time.December, 14, 18, 0, 0, 0, time.UTC)
}

func testOptions(demo bool) Options {
	fb := &fakeBackend{}
	return Options{
		DemoMode: demo,
		Version:  "test",
		Now:      fixedNow,
		Client:   fb,
		LoadCache: func() ([]ta.Semester, *time.Time, error) {
			return nil, nil, nil
		},
		MergeAndSave: func(courses []ta.Course, now time.Time) ([]ta.Semester, error) {
			return []ta.Semester{{ID: "sem-1", Label: "2026–2027 Semester 1", Courses: courses}}, nil
		},
		ClearCache: func() error { return nil },
		LoadCredentials: func() (*ta.Credentials, string, error) {
			return nil, "", nil
		},
		SaveCredentials:  func(ta.Credentials) error { return nil },
		ClearCredentials: func() error { return nil },
	}
}

func keyRunes(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func sendKey(m Model, msg tea.KeyMsg) (Model, tea.Cmd) {
	updated, cmd := m.Update(msg)
	return updated.(Model), cmd
}

func TestDemoFlowCoursesToDetailToLogout(t *testing.T) {
	clearCredsCalled := false
	clearCacheCalled := false

	opts := testOptions(true)
	opts.ClearCredentials = func() error {
		clearCredsCalled = true
		return nil
	}
	opts.ClearCache = func() error {
		clearCacheCalled = true
		return nil
	}

	m := NewModel(opts)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)

	if m.CurrentView() != ViewCourses {
		t.Fatalf("expected ViewCourses in demo mode, got %v", m.CurrentView())
	}

	coursesView := m.View()
	// Check header: semester label, demo badge, total average, semester progress bar
	for _, want := range []string{
		"tui-assist",
		"2026–2027 Semester 1",
		"[demo]",
		"Total Average:",
		"87.9%",
		"67%",
		"48 days left",
		"█",
		"MHF4U1-02",
		"Advanced Functions",
		"88.4%",
		"ICS4U1-01",
		"94.3%",
		"SPH4U1-03",
		"[closed · saved",
		"ENG4U1-04",
	} {
		if !strings.Contains(coursesView, want) {
			t.Errorf("Courses view missing %q\nrendered:\n%s", want, coursesView)
		}
	}

	// Move down to ICS4U1-01 (index 1) and back up to MHF4U1-02 (index 0), then down to SPH4U1-03 (index 2).
	m, _ = sendKey(m, keyRunes("j"))
	if m.courseCursor != 1 {
		t.Fatalf("expected cursor 1 after j, got %d", m.courseCursor)
	}
	m, _ = sendKey(m, keyRunes("k"))
	if m.courseCursor != 0 {
		t.Fatalf("expected cursor 0 after k, got %d", m.courseCursor)
	}

	// Open MHF4U1-02 with Enter.
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.CurrentView() != ViewDetail {
		t.Fatalf("expected ViewDetail after Enter, got %v", m.CurrentView())
	}

	detailView := m.View()
	for _, want := range []string{
		"MHF4U1-02",
		"Advanced Functions",
		"88.4%",
		"Midterm:",
		"86.0%",
		"K",
		"91.0%",
		"(25%)",
		"T",
		"84.5%",
		"C",
		"89.0%",
		"A",
		"87.8%",
		"O",
		"(30%)",
		"Unit 1: Polynomial Functions Test",
		"18/20",
		"w=10",
		"Feedback: Strong algebraic reasoning",
		"[formative]",
		"1–3 of 3",
	} {
		if !strings.Contains(detailView, want) {
			t.Errorf("Detail view missing %q\nrendered:\n%s", want, detailView)
		}
	}

	// Return to Courses with Esc.
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.CurrentView() != ViewCourses {
		t.Fatalf("expected ViewCourses after Esc, got %v", m.CurrentView())
	}

	// Open closed-cached course SPH4U1-03 (index 2) and verify closed banner.
	m, _ = sendKey(m, keyRunes("j"))
	m, _ = sendKey(m, keyRunes("j"))
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.CurrentView() != ViewDetail {
		t.Fatalf("expected ViewDetail for closed course, got %v", m.CurrentView())
	}
	closedDetail := m.View()
	if !strings.Contains(closedDetail, "Marks closed on TeachAssist") {
		t.Errorf("expected closed banner in SPH4U1 detail view:\n%s", closedDetail)
	}

	// Return with 'h' and press 'L' to logout from Demo Mode -> Login View without clearing live creds/cache.
	m, _ = sendKey(m, keyRunes("h"))
	if m.CurrentView() != ViewCourses {
		t.Fatalf("expected ViewCourses after h, got %v", m.CurrentView())
	}
	m, _ = sendKey(m, keyRunes("L"))
	if m.CurrentView() != ViewLogin {
		t.Fatalf("expected ViewLogin after L, got %v", m.CurrentView())
	}
	if clearCredsCalled || clearCacheCalled {
		t.Errorf("demo mode logout must not clear real credentials or cache (creds=%v, cache=%v)", clearCredsCalled, clearCacheCalled)
	}

	loginView := m.View()
	for _, want := range []string{"tui-assist", "Student Number", "Password", "ctrl+d demo"} {
		if !strings.Contains(loginView, want) {
			t.Errorf("Login view missing %q\nrendered:\n%s", want, loginView)
		}
	}
}

func TestLiveStartupWithCacheAndBackgroundSync(t *testing.T) {
	demoSems := ta.DemoSemesters(fixedNow())
	cachedAt := fixedNow().Add(-5 * time.Minute)
	clearCredsCalled := false
	clearCacheCalled := false

	fb := &fakeBackend{
		courses: demoSems[0].Courses,
	}

	opts := testOptions(false)
	opts.Client = fb
	opts.LoadCache = func() ([]ta.Semester, *time.Time, error) {
		return demoSems, &cachedAt, nil
	}
	opts.LoadCredentials = func() (*ta.Credentials, string, error) {
		return &ta.Credentials{Username: "341234567", Password: "secret"}, "keyring", nil
	}
	opts.MergeAndSave = func(courses []ta.Course, now time.Time) ([]ta.Semester, error) {
		return demoSems, nil
	}
	opts.ClearCredentials = func() error {
		clearCredsCalled = true
		return nil
	}
	opts.ClearCache = func() error {
		clearCacheCalled = true
		return nil
	}

	m := NewModel(opts)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = updated.(Model)

	// Cached grades should render immediately on Courses view with Syncing indicator.
	if m.CurrentView() != ViewCourses {
		t.Fatalf("expected ViewCourses with saved creds, got %v", m.CurrentView())
	}
	if !m.syncing {
		t.Fatalf("expected syncing=true on startup")
	}
	v := m.View()
	if !strings.Contains(v, "Syncing...") || !strings.Contains(v, "MHF4U1-02") {
		t.Errorf("expected immediate cached render + Syncing indicator, got:\n%s", v)
	}

	// Simulate non-fatal offline error: cached courses must stay visible alongside error banner.
	updated, _ = m.Update(syncResultMsg{err: errors.New("dial tcp: network unreachable")})
	m = updated.(Model)
	if m.syncing {
		t.Fatalf("expected syncing=false after syncResultMsg")
	}
	vErr := m.View()
	if !strings.Contains(vErr, "Sync failed:") || !strings.Contains(vErr, "MHF4U1-02") {
		t.Errorf("expected error banner while preserving cached courses:\n%s", vErr)
	}

	// Live logout with L must clear credentials, cache, and client session.
	m, _ = sendKey(m, keyRunes("L"))
	if m.CurrentView() != ViewLogin {
		t.Fatalf("expected ViewLogin after live L logout, got %v", m.CurrentView())
	}
	if !clearCredsCalled || !clearCacheCalled || !fb.cleared {
		t.Errorf("live logout must clear creds (%v), cache (%v), and session (%v)", clearCredsCalled, clearCacheCalled, fb.cleared)
	}
}

func TestDetailScrollingManyAssignments(t *testing.T) {
	opts := testOptions(true)
	m := NewModel(opts)

	// Inject 12 assignments into the first course to test scrolling & 1–N of 12 indicator.
	asgns := make([]ta.Assignment, 12)
	for i := 0; i < 12; i++ {
		asgns[i] = ta.Assignment{
			ID:         fmt.Sprintf("a_%d", i+1),
			Title:      fmt.Sprintf("Assessment %02d", i+1),
			OrderIndex: i,
			Scores: []ta.CategoryScore{
				{Category: ta.CategoryK, Earned: 18, Possible: 20, Weight: 10},
			},
		}
	}
	m.semesters[0].Courses[0].Assignments = asgns

	updated, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 24})
	m = updated.(Model)

	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.CurrentView() != ViewDetail {
		t.Fatalf("expected ViewDetail")
	}

	vTop := m.View()
	if !strings.Contains(vTop, "of 12") || !strings.Contains(vTop, "Assessment 01") {
		t.Errorf("expected scroll indicator 'of 12' and Assessment 01 at top:\n%s", vTop)
	}

	// Scroll down with j, then jump to bottom with G, then back to top with g.
	m, _ = sendKey(m, keyRunes("j"))
	if m.detailScroll != 1 {
		t.Fatalf("expected detailScroll=1 after j, got %d", m.detailScroll)
	}
	m, _ = sendKey(m, keyRunes("G"))
	vBottom := m.View()
	if !strings.Contains(vBottom, "Assessment 12") {
		t.Errorf("expected Assessment 12 visible after G:\n%s", vBottom)
	}
	m, _ = sendKey(m, keyRunes("g"))
	if m.detailScroll != 0 {
		t.Fatalf("expected detailScroll=0 after g, got %d", m.detailScroll)
	}
}

func TestNarrowTerminalWidthsDoNotPanic(t *testing.T) {
	sizes := []tea.WindowSizeMsg{
		{Width: 20, Height: 8},
		{Width: 32, Height: 12},
		{Width: 40, Height: 16},
		{Width: 120, Height: 40},
	}

	for _, sz := range sizes {
		// Login view
		mLogin := NewModel(testOptions(false))
		u, _ := mLogin.Update(sz)
		mLogin = u.(Model)
		if out := mLogin.View(); out == "" {
			t.Errorf("empty Login view at %dx%d", sz.Width, sz.Height)
		}

		// Demo Courses + Detail view
		mDemo := NewModel(testOptions(true))
		u, _ = mDemo.Update(sz)
		mDemo = u.(Model)
		if out := mDemo.View(); out == "" {
			t.Errorf("empty Courses view at %dx%d", sz.Width, sz.Height)
		}

		mDemo, _ = sendKey(mDemo, tea.KeyMsg{Type: tea.KeyEnter})
		if out := mDemo.View(); out == "" {
			t.Errorf("empty Detail view at %dx%d", sz.Width, sz.Height)
		}
	}
}

func TestLoginCtrlDEntersDemoAndValidation(t *testing.T) {
	m := NewModel(testOptions(false))
	u, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = u.(Model)

	if m.CurrentView() != ViewLogin {
		t.Fatalf("expected ViewLogin with no creds, got %v", m.CurrentView())
	}

	// Pressing Enter with empty username shows inline validation error.
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.CurrentView() != ViewLogin || !strings.Contains(m.View(), "Please enter your student number") {
		t.Errorf("expected inline validation error on empty submit:\n%s", m.View())
	}

	// Ctrl+D enters demo mode cleanly.
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyCtrlD})
	if m.CurrentView() != ViewCourses || !m.demoMode {
		t.Fatalf("expected ViewCourses + demoMode after Ctrl+D, got view=%v demo=%v", m.CurrentView(), m.demoMode)
	}
}

func TestStaleSyncIgnoredAfterLogoutAndDetailLogout(t *testing.T) {
	demoSems := ta.DemoSemesters(fixedNow())
	cachedAt := fixedNow().Add(-5 * time.Minute)
	clearCredsCalled := false
	clearCacheCalled := false

	fb := &fakeBackend{courses: demoSems[0].Courses}
	opts := testOptions(false)
	opts.Client = fb
	opts.LoadCache = func() ([]ta.Semester, *time.Time, error) {
		return demoSems, &cachedAt, nil
	}
	opts.LoadCredentials = func() (*ta.Credentials, string, error) {
		return &ta.Credentials{Username: "341234567", Password: "secret"}, "keyring", nil
	}
	opts.ClearCredentials = func() error {
		clearCredsCalled = true
		return nil
	}
	opts.ClearCache = func() error {
		clearCacheCalled = true
		return nil
	}

	m := NewModel(opts)
	u, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = u.(Model)

	staleGen := m.syncGen
	if m.syncCtx == nil {
		t.Fatalf("expected cancellable startup syncCtx")
	}
	startupCtx := m.syncCtx

	// Enter Detail view, then press L to logout directly from Detail view.
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.CurrentView() != ViewDetail {
		t.Fatalf("expected ViewDetail, got %v", m.CurrentView())
	}
	m, _ = sendKey(m, keyRunes("L"))
	if m.CurrentView() != ViewLogin {
		t.Fatalf("expected ViewLogin after L in Detail view, got %v", m.CurrentView())
	}
	if !clearCredsCalled || !clearCacheCalled || !fb.cleared {
		t.Errorf("logout from Detail view must clear creds (%v), cache (%v), and session (%v)", clearCredsCalled, clearCacheCalled, fb.cleared)
	}
	if startupCtx.Err() == nil {
		t.Errorf("expected startup syncCtx to be cancelled on logout")
	}

	// Late arrival of stale syncResultMsg from before logout must be ignored.
	u, _ = m.Update(syncResultMsg{
		gen:       staleGen,
		semesters: demoSems,
		syncedAt:  fixedNow(),
	})
	m = u.(Model)
	if m.CurrentView() != ViewLogin || len(m.semesters) != 0 || m.lastSyncedAt != nil {
		t.Errorf("stale syncResultMsg corrupted logged-out state: view=%v sems=%d synced=%v", m.CurrentView(), len(m.semesters), m.lastSyncedAt)
	}
}

func TestSemesterSwitchingAndDetailPaging(t *testing.T) {
	opts := testOptions(true)
	m := NewModel(opts)
	u, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = u.(Model)

	if len(m.semesters) < 2 {
		t.Fatalf("expected multiple demo semesters, got %d", len(m.semesters))
	}
	initialLabel := m.currentSemester().Label

	// Switch to older term with '[' and back with ']'.
	m, _ = sendKey(m, keyRunes("["))
	if m.currentSemester().Label == initialLabel {
		t.Fatalf("expected '[' to switch to a different semester, still on %q", initialLabel)
	}
	m, _ = sendKey(m, keyRunes("]"))
	if m.currentSemester().Label != initialLabel {
		t.Fatalf("expected ']' to return to %q, got %q", initialLabel, m.currentSemester().Label)
	}

	// Inject 12 assignments and verify PgDown/PgUp scrolling.
	asgns := make([]ta.Assignment, 12)
	for i := 0; i < 12; i++ {
		asgns[i] = ta.Assignment{
			ID:         fmt.Sprintf("p_%d", i+1),
			Title:      fmt.Sprintf("Lab %02d", i+1),
			OrderIndex: i,
			Scores:     []ta.CategoryScore{{Category: ta.CategoryA, Earned: 9, Possible: 10, Weight: 5}},
		}
	}
	m.semesters[m.selectedSemIndex].Courses[0].Assignments = asgns

	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyPgDown})
	if m.detailScroll <= 0 {
		t.Fatalf("expected PgDown to advance detailScroll, got %d", m.detailScroll)
	}
	m, _ = sendKey(m, tea.KeyMsg{Type: tea.KeyPgUp})
	if m.detailScroll != 0 {
		t.Fatalf("expected PgUp to return detailScroll to 0, got %d", m.detailScroll)
	}
}

package ui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/nathankaran/tui-assist/internal/ta"
)

// ViewState tracks which of the three TUI screens is active.
type ViewState int

const (
	ViewLogin ViewState = iota
	ViewCourses
	ViewDetail
)

// Backend defines the TeachAssist HTTP client operations used by the TUI.
// *ta.Client satisfies this interface directly.
type Backend interface {
	Login(ctx context.Context, username, password string) error
	FetchAllCourses(ctx context.Context) ([]ta.Course, error)
	HasSession() bool
	ClearSession()
}

// Options configures the Bubble Tea Model and allows dependency injection in tests.
type Options struct {
	DemoMode         bool
	Version          string
	Now              func() time.Time
	Client           Backend
	LoadCache        func() ([]ta.Semester, *time.Time, error)
	MergeAndSave     func([]ta.Course, time.Time) ([]ta.Semester, error)
	ClearCache       func() error
	LoadCredentials  func() (*ta.Credentials, string, error)
	SaveCredentials  func(ta.Credentials) error
	ClearCredentials func() error
}

// DefaultOptions wires the TUI to the live TeachAssist client, local JSON cache,
// and system keyring / fallback credential store.
func DefaultOptions() Options {
	return Options{
		Version:          "0.1.0",
		Now:              time.Now,
		Client:           ta.NewClient(),
		LoadCache:        ta.LoadCache,
		MergeAndSave:     ta.MergeAndSave,
		ClearCache:       ta.ClearCache,
		LoadCredentials:  ta.LoadCredentials,
		SaveCredentials:  ta.SaveCredentials,
		ClearCredentials: ta.ClearCredentials,
	}
}

// Async Bubble Tea messages.
type (
	loginSyncResultMsg struct {
		gen       int
		semesters []ta.Semester
		syncedAt  time.Time
		creds     ta.Credentials
		err       error
	}

	syncResultMsg struct {
		gen       int
		semesters []ta.Semester
		syncedAt  time.Time
		err       error
		invalid   bool
	}
)

// Model is the root Bubble Tea model managing Login, Courses, and Class Detail views.
type Model struct {
	opts   Options
	styles styles

	width  int
	height int

	view     ViewState
	demoMode bool

	// Login state
	usernameInput textinput.Model
	passwordInput textinput.Model
	loginFocus    int // 0 = username, 1 = password
	loggingIn     bool
	loginErr      string

	// Credentials & sync state
	creds        *ta.Credentials
	credSource   string
	syncing      bool
	syncErr      string
	lastSyncedAt *time.Time
	spinner      spinner.Model
	syncGen      int
	syncCtx      context.Context
	syncCancel   context.CancelFunc

	// Data & navigation state
	semesters         []ta.Semester
	selectedSemIndex  int
	courseCursor      int
	courseListScroll  int
	selectedCourseID  string
	detailScroll      int
	startupSyncNeeded bool
}

// NewModel initializes the root Bubble Tea model according to startup rules:
//   - Demo mode: loads ta.DemoSemesters immediately without touching credentials or cache.
//   - Live mode: loads cached grades & saved credentials; if credentials exist, opens Courses
//     immediately (rendering cached grades right away if present) and triggers async sync.
//     If no credentials exist, opens the clean Login view.
func NewModel(opts Options) Model {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Client == nil {
		opts.Client = ta.NewClient()
	}
	if opts.LoadCache == nil {
		opts.LoadCache = ta.LoadCache
	}
	if opts.MergeAndSave == nil {
		opts.MergeAndSave = ta.MergeAndSave
	}
	if opts.ClearCache == nil {
		opts.ClearCache = ta.ClearCache
	}
	if opts.LoadCredentials == nil {
		opts.LoadCredentials = ta.LoadCredentials
	}
	if opts.SaveCredentials == nil {
		opts.SaveCredentials = ta.SaveCredentials
	}
	if opts.ClearCredentials == nil {
		opts.ClearCredentials = ta.ClearCredentials
	}

	st := defaultStyles()

	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Foreground(colorPrimary)

	uInput, pInput := newLoginInputs()

	m := Model{
		opts:          opts,
		styles:        st,
		width:         80,
		height:        24,
		demoMode:      opts.DemoMode,
		usernameInput: uInput,
		passwordInput: pInput,
		loginFocus:    0,
		spinner:       sp,
	}

	if opts.DemoMode {
		m.enterDemoMode()
		return m
	}

	// Normal startup:
	// 1. Load cached grades immediately if available.
	if cached, lastUpdated, err := opts.LoadCache(); err == nil && len(cached) > 0 {
		m.setSemesters(cached)
		if lastUpdated != nil {
			t := *lastUpdated
			m.lastSyncedAt = &t
		}
	}

	// 2. Check credentials (env -> keyring -> 0600 fallback file).
	if creds, source, err := opts.LoadCredentials(); err == nil && creds != nil {
		m.creds = creds
		m.credSource = source
		m.view = ViewCourses
		m.syncing = true
		m.startupSyncNeeded = true
		m.syncCtx, m.syncCancel = context.WithCancel(context.Background())
		return m
	}

	// 3. No credentials found: show Login view.
	m.view = ViewLogin
	m.usernameInput.Focus()
	return m
}

func (m *Model) now() time.Time {
	if m.opts.Now != nil {
		return m.opts.Now()
	}
	return time.Now()
}

// ViewState returns the current active view (helpful for tests).
func (m Model) CurrentView() ViewState {
	return m.view
}

// Init kicks off initial commands (background sync, spinner tick, or textinput blink).
func (m Model) Init() tea.Cmd {
	if m.demoMode {
		return nil
	}
	if m.startupSyncNeeded && m.creds != nil {
		return tea.Batch(
			m.spinner.Tick,
			m.syncCmd(m.syncCtx, m.syncGen, *m.creds),
		)
	}
	if m.view == ViewLogin {
		return textinput.Blink
	}
	return nil
}

// Update handles Bubble Tea messages and delegates view-specific input.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeLoginInputs()
		return m, nil

	case spinner.TickMsg:
		if m.syncing || m.loggingIn {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil

	case loginSyncResultMsg:
		if msg.gen != m.syncGen {
			return m, nil
		}
		m.loggingIn = false
		if msg.err != nil {
			m.loginErr = friendlyError(msg.err)
			return m, nil
		}
		creds := msg.creds
		m.creds = &creds
		m.credSource = "keyring"
		m.loginErr = ""
		m.syncErr = ""
		m.syncing = false
		m.passwordInput.SetValue("")
		t := msg.syncedAt
		m.lastSyncedAt = &t
		m.setSemesters(msg.semesters)
		m.courseCursor = 0
		m.courseListScroll = 0
		m.view = ViewCourses
		return m, nil

	case syncResultMsg:
		if msg.gen != m.syncGen {
			return m, nil
		}
		m.syncing = false
		if msg.err != nil {
			if msg.invalid && len(m.semesters) == 0 {
				// No cached courses to keep visible; take user to login with inline error.
				m.view = ViewLogin
				m.loginErr = friendlyError(msg.err)
				if m.creds != nil {
					m.usernameInput.SetValue(m.creds.Username)
				}
				m.passwordInput.SetValue("")
				m.loginFocus = 1
				m.usernameInput.Blur()
				m.passwordInput.Focus()
				return m, textinput.Blink
			}
			m.syncErr = friendlyError(msg.err)
			return m, nil
		}
		m.syncErr = ""
		t := msg.syncedAt
		m.lastSyncedAt = &t
		m.setSemesters(msg.semesters)
		return m, nil
	}

	switch m.view {
	case ViewLogin:
		return m.updateLogin(msg)
	case ViewCourses:
		return m.updateCourses(msg)
	case ViewDetail:
		return m.updateDetail(msg)
	default:
		return m, nil
	}
}

// View renders the active screen.
func (m Model) View() string {
	switch m.view {
	case ViewLogin:
		return m.viewLogin()
	case ViewCourses:
		return m.viewCourses()
	case ViewDetail:
		return m.viewDetail()
	default:
		return ""
	}
}

// cancelInFlightSync cancels any active background sync/login and advances the
// generation counter so stale results are ignored.
func (m *Model) cancelInFlightSync() {
	if m.syncCancel != nil {
		m.syncCancel()
		m.syncCancel = nil
	}
	m.syncCtx = nil
	m.syncGen++
}

// enterDemoMode loads the built-in demo dataset without touching real credentials or cache.
func (m *Model) enterDemoMode() {
	m.cancelInFlightSync()
	now := m.now()
	m.demoMode = true
	m.syncing = false
	m.loggingIn = false
	m.syncErr = ""
	m.loginErr = ""
	m.setSemesters(ta.DemoSemesters(now))
	synced := now.Add(-14 * time.Minute)
	m.lastSyncedAt = &synced
	m.courseCursor = 0
	m.courseListScroll = 0
	m.detailScroll = 0
	m.view = ViewCourses
}

// setSemesters stores semesters and keeps the selected semester and course stable.
func (m *Model) setSemesters(sems []ta.Semester) {
	prevSemID := ""
	if sem := m.currentSemester(); sem != nil {
		prevSemID = sem.ID
	}

	m.semesters = sems
	if len(sems) == 0 {
		m.selectedSemIndex = 0
		m.courseCursor = 0
		m.courseListScroll = 0
		return
	}

	// Preserve previously viewed semester if still present.
	if prevSemID != "" {
		for i, s := range sems {
			if s.ID == prevSemID {
				m.selectedSemIndex = i
				m.clampCourseCursor()
				return
			}
		}
	}

	// Otherwise select the best current semester via ta.SelectCurrentSemester.
	chosen := ta.SelectCurrentSemester(sems, m.now())
	m.selectedSemIndex = 0
	if chosen != nil {
		for i, s := range sems {
			if s.ID == chosen.ID {
				m.selectedSemIndex = i
				break
			}
		}
	}
	m.clampCourseCursor()
}

func (m *Model) currentSemester() *ta.Semester {
	if len(m.semesters) == 0 || m.selectedSemIndex < 0 || m.selectedSemIndex >= len(m.semesters) {
		return nil
	}
	return &m.semesters[m.selectedSemIndex]
}

func (m *Model) currentCourse() *ta.Course {
	sem := m.currentSemester()
	if sem == nil || len(sem.Courses) == 0 {
		return nil
	}
	if m.selectedCourseID != "" {
		for i := range sem.Courses {
			if sem.Courses[i].ID == m.selectedCourseID {
				return &sem.Courses[i]
			}
		}
	}
	if m.courseCursor >= 0 && m.courseCursor < len(sem.Courses) {
		return &sem.Courses[m.courseCursor]
	}
	return &sem.Courses[0]
}

func (m *Model) clampCourseCursor() {
	sem := m.currentSemester()
	if sem == nil || len(sem.Courses) == 0 {
		m.courseCursor = 0
		m.courseListScroll = 0
		return
	}
	if m.courseCursor < 0 {
		m.courseCursor = 0
	}
	if m.courseCursor >= len(sem.Courses) {
		m.courseCursor = len(sem.Courses) - 1
	}
}

// loginAndSyncCmd signs in, persists credentials, fetches live courses, and smart-merges cache.
func (m Model) loginAndSyncCmd(parent context.Context, gen int, username, password string) tea.Cmd {
	client := m.opts.Client
	saveCreds := m.opts.SaveCredentials
	mergeAndSave := m.opts.MergeAndSave
	nowFn := m.opts.Now
	if parent == nil {
		parent = context.Background()
	}

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 45*time.Second)
		defer cancel()

		if err := client.Login(ctx, username, password); err != nil {
			return loginSyncResultMsg{gen: gen, err: err}
		}
		if ctx.Err() != nil {
			return loginSyncResultMsg{gen: gen, err: ctx.Err()}
		}

		creds := ta.Credentials{Username: username, Password: password}
		_ = saveCreds(creds)

		courses, err := client.FetchAllCourses(ctx)
		if err != nil {
			return loginSyncResultMsg{gen: gen, err: err}
		}
		if ctx.Err() != nil {
			return loginSyncResultMsg{gen: gen, err: ctx.Err()}
		}

		now := nowFn()
		sems, err := mergeAndSave(courses, now)
		if err != nil {
			return loginSyncResultMsg{gen: gen, err: err}
		}

		return loginSyncResultMsg{
			gen:       gen,
			semesters: sems,
			syncedAt:  now,
			creds:     creds,
		}
	}
}

// syncCmd authenticates if needed, fetches live courses, and smart-merges into cache.
func (m Model) syncCmd(parent context.Context, gen int, creds ta.Credentials) tea.Cmd {
	client := m.opts.Client
	mergeAndSave := m.opts.MergeAndSave
	nowFn := m.opts.Now
	if parent == nil {
		parent = context.Background()
	}

	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 45*time.Second)
		defer cancel()

		if !client.HasSession() {
			if err := client.Login(ctx, creds.Username, creds.Password); err != nil {
				return syncResultMsg{
					gen:     gen,
					err:     err,
					invalid: errors.Is(err, ta.ErrInvalidCredentials),
				}
			}
		}

		courses, err := client.FetchAllCourses(ctx)
		if err != nil {
			if errors.Is(err, ta.ErrSessionExpired) {
				// Retry once with a fresh login.
				if loginErr := client.Login(ctx, creds.Username, creds.Password); loginErr != nil {
					return syncResultMsg{
						gen:     gen,
						err:     loginErr,
						invalid: errors.Is(loginErr, ta.ErrInvalidCredentials),
					}
				}
				courses, err = client.FetchAllCourses(ctx)
			}
			if err != nil {
				return syncResultMsg{
					gen:     gen,
					err:     err,
					invalid: errors.Is(err, ta.ErrInvalidCredentials),
				}
			}
		}

		if ctx.Err() != nil {
			return syncResultMsg{gen: gen, err: ctx.Err()}
		}

		now := nowFn()
		sems, err := mergeAndSave(courses, now)
		if err != nil {
			return syncResultMsg{gen: gen, err: err}
		}

		return syncResultMsg{
			gen:       gen,
			semesters: sems,
			syncedAt:  now,
		}
	}
}

// triggerRefresh kicks off a live sync (or reloads demo state in demo mode).
func (m *Model) triggerRefresh() tea.Cmd {
	if m.demoMode {
		m.enterDemoMode()
		return nil
	}
	if m.syncing || m.creds == nil {
		return nil
	}
	m.cancelInFlightSync()
	m.syncCtx, m.syncCancel = context.WithCancel(context.Background())
	m.syncing = true
	m.syncErr = ""
	return tea.Batch(
		m.spinner.Tick,
		m.syncCmd(m.syncCtx, m.syncGen, *m.creds),
	)
}

// performLogout clears credentials/cache/session (unless in Demo Mode, which leaves
// saved live credentials untouched) and transitions cleanly to the Login view.
func (m *Model) performLogout() tea.Cmd {
	m.cancelInFlightSync()
	wasDemo := m.demoMode
	m.demoMode = false
	m.syncing = false
	m.loggingIn = false
	m.syncErr = ""
	m.loginErr = ""
	m.semesters = nil
	m.selectedSemIndex = 0
	m.courseCursor = 0
	m.courseListScroll = 0
	m.selectedCourseID = ""
	m.detailScroll = 0
	m.lastSyncedAt = nil

	if !wasDemo {
		m.creds = nil
		m.credSource = ""
		m.opts.Client.ClearSession()
		_ = m.opts.ClearCredentials()
		_ = m.opts.ClearCache()
	} else {
		// Reload saved username hint? Keep clean empty inputs when leaving demo.
		m.creds = nil
		m.credSource = ""
	}

	m.usernameInput.SetValue("")
	m.passwordInput.SetValue("")
	m.loginFocus = 0
	m.passwordInput.Blur()
	m.usernameInput.Focus()
	m.view = ViewLogin
	return textinput.Blink
}

func friendlyError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ta.ErrInvalidCredentials):
		return "Invalid student number or password."
	case errors.Is(err, ta.ErrForbidden):
		return "TeachAssist blocked this request (HTTP 403). Try again shortly."
	case errors.Is(err, ta.ErrSessionExpired):
		return "Session expired. Press L to sign in again."
	default:
		msg := strings.TrimSpace(err.Error())
		if len(msg) > 120 {
			msg = msg[:117] + "..."
		}
		return msg
	}
}

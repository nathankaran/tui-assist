package ui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func newLoginInputs() (textinput.Model, textinput.Model) {
	u := textinput.New()
	u.Placeholder = "e.g. 341234567"
	u.Prompt = "› "
	u.CharLimit = 32
	u.Width = 28
	u.PromptStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	u.TextStyle = lipgloss.NewStyle().Foreground(colorText)
	u.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorSubtle)

	p := textinput.New()
	p.Placeholder = "Password"
	p.Prompt = "› "
	p.EchoMode = textinput.EchoPassword
	p.EchoCharacter = '•'
	p.CharLimit = 128
	p.Width = 28
	p.PromptStyle = lipgloss.NewStyle().Foreground(colorMuted)
	p.TextStyle = lipgloss.NewStyle().Foreground(colorText)
	p.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorSubtle)

	return u, p
}

func (m *Model) resizeLoginInputs() {
	cardW := m.loginCardWidth()
	inputW := cardW - 10
	if inputW < 12 {
		inputW = 12
	}
	if inputW > 36 {
		inputW = 36
	}
	m.usernameInput.Width = inputW
	m.passwordInput.Width = inputW
}

func (m Model) loginCardWidth() int {
	avail := contentWidth(m.width)
	w := 48
	if avail < w {
		w = avail
	}
	if w < 16 {
		w = 16
	}
	return w
}

func (m *Model) setLoginFocus(idx int) tea.Cmd {
	if idx < 0 {
		idx = 1
	}
	if idx > 1 {
		idx = 0
	}
	m.loginFocus = idx
	if m.loginFocus == 0 {
		m.usernameInput.PromptStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
		m.passwordInput.PromptStyle = lipgloss.NewStyle().Foreground(colorMuted)
		m.passwordInput.Blur()
		return m.usernameInput.Focus()
	}
	m.usernameInput.PromptStyle = lipgloss.NewStyle().Foreground(colorMuted)
	m.passwordInput.PromptStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	m.usernameInput.Blur()
	return m.passwordInput.Focus()
}

func (m Model) updateLogin(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok {
		switch keyMsg.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit

		case "ctrl+d":
			if !m.loggingIn {
				m.enterDemoMode()
				return m, nil
			}
			return m, nil

		case "tab", "down":
			if m.loggingIn {
				return m, nil
			}
			return m, m.setLoginFocus((m.loginFocus + 1) % 2)

		case "shift+tab", "up":
			if m.loggingIn {
				return m, nil
			}
			return m, m.setLoginFocus((m.loginFocus + 1) % 2)

		case "enter":
			if m.loggingIn {
				return m, nil
			}
			user := strings.TrimSpace(m.usernameInput.Value())
			pass := m.passwordInput.Value()

			// If on username field and password is empty, jump cleanly to password field.
			if m.loginFocus == 0 && user != "" && pass == "" {
				return m, m.setLoginFocus(1)
			}
			if user == "" {
				m.loginErr = "Please enter your student number."
				return m, m.setLoginFocus(0)
			}
			if pass == "" {
				m.loginErr = "Please enter your password."
				return m, m.setLoginFocus(1)
			}

			m.loginErr = ""
			m.cancelInFlightSync()
			m.syncCtx, m.syncCancel = context.WithCancel(context.Background())
			m.loggingIn = true
			return m, tea.Batch(
				m.spinner.Tick,
				m.loginAndSyncCmd(m.syncCtx, m.syncGen, user, pass),
			)
		}
	}

	if m.loggingIn {
		return m, nil
	}

	var cmd tea.Cmd
	if m.loginFocus == 0 {
		m.usernameInput, cmd = m.usernameInput.Update(msg)
	} else {
		m.passwordInput, cmd = m.passwordInput.Update(msg)
	}
	return m, cmd
}

func (m Model) viewLogin() string {
	cardW := m.loginCardWidth()
	innerW := cardW - 6
	if innerW < 14 {
		innerW = 14
	}

	title := m.styles.appTitle.Render("tui-assist") + "  " + m.styles.muted.Render("YRDSB TeachAssist")

	userLabelStyle := m.styles.muted
	passLabelStyle := m.styles.muted
	if m.loginFocus == 0 {
		userLabelStyle = m.styles.accent.Bold(true)
	} else {
		passLabelStyle = m.styles.accent.Bold(true)
	}

	var lines []string
	lines = append(lines, title)
	lines = append(lines, "")
	lines = append(lines, userLabelStyle.Render("Student Number"))
	lines = append(lines, m.usernameInput.View())
	lines = append(lines, "")
	lines = append(lines, passLabelStyle.Render("Password"))
	lines = append(lines, m.passwordInput.View())

	if m.loggingIn {
		lines = append(lines, "")
		lines = append(lines, m.spinner.View()+" "+m.styles.accent.Render("Signing in & fetching grades..."))
	} else if m.loginErr != "" {
		lines = append(lines, "")
		wrapped := wrapText(m.loginErr, innerW)
		for _, wl := range wrapped {
			lines = append(lines, m.styles.err.Render(wl))
		}
	}

	lines = append(lines, "")
	privacyLines := wrapText("Credentials are stored in your system keyring (0600 file fallback).", innerW)
	for _, pl := range privacyLines {
		lines = append(lines, m.styles.muted.Render(pl))
	}

	cardStyle := m.styles.loginCard.Width(cardW - 2)
	if m.width < 34 {
		cardStyle = cardStyle.Padding(0, 1)
	}
	card := cardStyle.Render(strings.Join(lines, "\n"))

	hints := m.styles.footer.Render(
		truncateString("tab switch field • enter sign in • ctrl+d demo • esc quit", contentWidth(m.width)),
	)

	content := lipgloss.JoinVertical(lipgloss.Center, card, "", hints)

	w := m.width
	h := m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, content)
}

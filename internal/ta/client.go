package ta

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultBaseURL is the live YRDSB TeachAssist portal base URL.
	DefaultBaseURL = "https://ta.yrdsb.ca/live"

	defaultUserAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	defaultAccept         = "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8"
	defaultAcceptLanguage = "en-CA,en;q=0.9"
	dashboardCacheTTL     = 30 * time.Second
	maxRedirects          = 5
)

var (
	// ErrInvalidCredentials indicates TeachAssist rejected the student number or password.
	ErrInvalidCredentials = errors.New("invalid student number or password")
	// ErrSessionExpired indicates the session bounced to the login screen and could not be renewed.
	ErrSessionExpired = errors.New("TeachAssist session expired; please sign in again")
	// ErrForbidden indicates TeachAssist or its WAF returned HTTP 403 Forbidden.
	ErrForbidden = errors.New("TeachAssist blocked this request (HTTP 403 Forbidden)")

	studentIDParamRe = regexp.MustCompile(`student_id=(\d+)`)
	schoolIDParamRe  = regexp.MustCompile(`school_id=(\d+)`)
)

// liveWinsCookieJar wraps *cookiejar.Jar to handle TeachAssist / Barracuda WAF
// responses that emit both a live cookie and an expired or "deleted" cookie for
// the same cookie name in a single HTTP response. Within one response, a live
// cookie always takes precedence over an expired/deleted entry for that name,
// Max-Age takes precedence over Expires per RFC 6265 §5.3, and "deleted" values
// actively remove the cookie from the jar.
type liveWinsCookieJar struct {
	inner *cookiejar.Jar
	nowFn func() time.Time
}

func newLiveWinsCookieJar(nowFn func() time.Time) *liveWinsCookieJar {
	inner, _ := cookiejar.New(nil)
	if nowFn == nil {
		nowFn = time.Now
	}
	return &liveWinsCookieJar{inner: inner, nowFn: nowFn}
}

func (j *liveWinsCookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if len(cookies) == 0 {
		return
	}
	now := j.nowFn().UTC()

	isRemoval := func(ck *http.Cookie) bool {
		if ck.Value == "" || strings.EqualFold(strings.TrimSpace(ck.Value), "deleted") {
			return true
		}
		// Per RFC 6265 §5.3, Max-Age takes precedence over Expires when present.
		// net/http sets MaxAge < 0 for Max-Age <= 0, MaxAge > 0 for positive
		// Max-Age, and MaxAge == 0 when Max-Age is absent.
		if ck.MaxAge < 0 {
			return true
		}
		if ck.MaxAge > 0 {
			return false
		}
		return !ck.Expires.IsZero() && !ck.Expires.After(now)
	}

	liveNames := make(map[string]bool)
	var live []*http.Cookie
	for _, ck := range cookies {
		if ck == nil || ck.Name == "" {
			continue
		}
		if !isRemoval(ck) {
			liveNames[ck.Name] = true
			cp := *ck
			// If Max-Age > 0 overrides a stale past Expires, clear Expires so
			// cookiejar.Jar doesn't misinterpret it.
			if cp.MaxAge > 0 && !cp.Expires.IsZero() && !cp.Expires.After(now) {
				cp.Expires = time.Time{}
			}
			live = append(live, &cp)
		}
	}

	var removals []*http.Cookie
	for _, ck := range cookies {
		if ck == nil || ck.Name == "" {
			continue
		}
		if isRemoval(ck) && !liveNames[ck.Name] {
			cp := *ck
			cp.Value = ""
			cp.MaxAge = -1
			cp.Expires = time.Unix(0, 0).UTC()
			removals = append(removals, &cp)
		}
	}

	if len(removals) > 0 {
		j.inner.SetCookies(u, removals)
	}
	if len(live) > 0 {
		j.inner.SetCookies(u, live)
	}
}

func (j *liveWinsCookieJar) Cookies(u *url.URL) []*http.Cookie {
	return j.inner.Cookies(u)
}

// ClientOption configures a TeachAssist Client.
type ClientOption func(*Client)

// WithBaseURL overrides the TeachAssist base URL (useful for httptest servers).
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

// WithHTTPClient provides a custom underlying http.Client transport/timeout.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.baseHTTP = hc
		}
	}
}

// WithNow overrides the clock used for cache TTL, cookie expiry, and semester date fallback.
func WithNow(fn func() time.Time) ClientOption {
	return func(c *Client) {
		if fn != nil {
			c.nowFn = fn
		}
	}
}

// Client is a concurrency-safe stateful HTTP client for ta.yrdsb.ca that
// handles Barracuda WAF hidden fields, session cookies, post-login redirects,
// and auto-relogin.
type Client struct {
	mu       sync.Mutex
	baseURL  string
	baseHTTP *http.Client
	http     *http.Client
	jar      *liveWinsCookieJar
	nowFn    func() time.Time

	studentID     string
	schoolID      string
	lastUsername  string
	lastPassword  string
	postLoginURL  *url.URL
	cachedDash    string
	cachedDashURL *url.URL
	cachedDashAt  time.Time
}

// NewClient constructs a TeachAssist HTTP client.
func NewClient(opts ...ClientOption) *Client {
	c := &Client{
		baseURL: DefaultBaseURL,
		nowFn:   time.Now,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.resetHTTPClientLocked()
	return c
}

func (c *Client) resetHTTPClientLocked() {
	c.jar = newLiveWinsCookieJar(c.nowFn)

	var transport http.RoundTripper
	timeout := 20 * time.Second
	if c.baseHTTP != nil {
		transport = c.baseHTTP.Transport
		if c.baseHTTP.Timeout > 0 {
			timeout = c.baseHTTP.Timeout
		}
	}

	c.http = &http.Client{
		Transport: transport,
		Timeout:   timeout,
		Jar:       c.jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// HasSession reports whether the client currently holds an active TeachAssist session.
func (c *Client) HasSession() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hasSessionLocked()
}

func (c *Client) hasSessionLocked() bool {
	if c.studentID != "" || c.postLoginURL != nil {
		return true
	}
	if u, err := url.Parse(c.baseURL + "/"); err == nil && c.jar != nil {
		for _, ck := range c.jar.Cookies(u) {
			if ck.Name == "session_token" && ck.Value != "" && !strings.EqualFold(ck.Value, "deleted") {
				return true
			}
		}
	}
	return false
}

// ClearSession wipes cookies, credentials, and cached dashboard HTML.
func (c *Client) ClearSession() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clearSessionLocked()
}

func (c *Client) clearSessionLocked() {
	c.resetHTTPClientLocked()
	c.studentID = ""
	c.schoolID = ""
	c.lastUsername = ""
	c.lastPassword = ""
	c.postLoginURL = nil
	c.cachedDash = ""
	c.cachedDashURL = nil
	c.cachedDashAt = time.Time{}
}

// Login authenticates against ta.yrdsb.ca, captures session cookies and
// student_id, follows any post-login redirect to record the real dashboard URL,
// and caches the initial dashboard HTML for 30s.
func (c *Client) Login(ctx context.Context, username, password string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loginLocked(ctx, username, password)
}

func (c *Client) loginLocked(ctx context.Context, username, password string) error {
	c.clearSessionLocked()
	trimmedUser := strings.TrimSpace(username)
	c.lastUsername = trimmedUser
	c.lastPassword = password

	loginURL, err := url.Parse(c.baseURL + "/index.php")
	if err != nil {
		c.clearSessionLocked()
		return fmt.Errorf("invalid base URL: %w", err)
	}

	// Pre-login GET to capture cookies and hidden form fields (__ncforminfo, subject_id, etc.).
	loginPageBody, loginPageURL, err := c.sendGetLocked(ctx, loginURL, nil)
	if err != nil {
		c.clearSessionLocked()
		return err
	}

	actionURL, hiddenFields := ExtractLoginForm(loginPageBody, loginPageURL)
	if actionURL == nil {
		actionURL = loginPageURL
	}

	form := url.Values{}
	form.Set("subject_id", "0")
	for k, v := range hiddenFields {
		form.Set(k, v)
	}
	form.Set("username", trimmedUser)
	form.Set("password", password)
	form.Set("submit", "Login")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, actionURL.String(), strings.NewReader(form.Encode()))
	if err != nil {
		c.clearSessionLocked()
		return fmt.Errorf("build login request: %w", err)
	}
	c.applyDefaultHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", urlOrigin(actionURL))
	req.Header.Set("Referer", loginPageURL.String())

	resp, err := c.http.Do(req)
	if err != nil {
		c.clearSessionLocked()
		return fmt.Errorf("login request failed: %w", err)
	}
	bodyBytes, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr != nil {
		c.clearSessionLocked()
		return fmt.Errorf("read login response: %w", readErr)
	}
	body := string(bodyBytes)

	location := strings.TrimSpace(resp.Header.Get("Location"))
	var resolvedLocation *url.URL
	if location != "" {
		if strings.Contains(strings.ToLower(location), "error_message=") {
			c.clearSessionLocked()
			return ErrInvalidCredentials
		}
		c.extractSessionIDsFromLocationLocked(location)
		if parsedLoc, parseErr := url.Parse(location); parseErr == nil {
			resolvedLocation = actionURL.ResolveReference(parsedLoc)
		}
	}

	c.syncSessionIDsFromCookiesLocked(actionURL)
	if err := checkHTTPStatus(resp.StatusCode); err != nil {
		c.clearSessionLocked()
		return err
	}

	if resp.StatusCode == http.StatusOK {
		if IsLoginPage(body) {
			msg := ParseLoginError(body)
			c.clearSessionLocked()
			if msg != "" {
				return fmt.Errorf("%w: %s", ErrInvalidCredentials, msg)
			}
			return ErrInvalidCredentials
		}
		c.extractSessionIDsFromHTMLLocked(body)
		c.cacheDashboardLocked(body, actionURL, !isLoginEndpointURL(actionURL))
		return nil
	}

	if isRedirectStatus(resp.StatusCode) && resolvedLocation != nil {
		if isLoginEndpointURL(resolvedLocation) {
			c.clearSessionLocked()
			return ErrInvalidCredentials
		}

		targetURL := cloneURL(resolvedLocation)
		c.ensureListReportsStudentIDLocked(targetURL)

		followBody, finalURL, err := c.sendGetLocked(ctx, targetURL, actionURL)
		if err != nil {
			c.clearSessionLocked()
			return err
		}
		c.syncSessionIDsFromCookiesLocked(finalURL)
		c.extractSessionIDsFromURLLocked(finalURL)
		c.extractSessionIDsFromHTMLLocked(followBody)

		if IsLoginPage(followBody) {
			msg := ParseLoginError(followBody)
			c.clearSessionLocked()
			if msg != "" {
				return fmt.Errorf("%w: %s", ErrInvalidCredentials, msg)
			}
			return ErrInvalidCredentials
		}

		c.cacheDashboardLocked(followBody, finalURL, !isLoginEndpointURL(finalURL))
		return nil
	}

	if !c.hasSessionLocked() {
		c.clearSessionLocked()
		return ErrInvalidCredentials
	}
	return nil
}

// FetchAllCourses fetches the dashboard and enriches every open course with its
// category weights and assignments from its individual report page.
func (c *Client) FetchAllCourses(ctx context.Context) ([]Course, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	dashboardHTML, dashboardURL, err := c.fetchDashboardHTMLLocked(ctx)
	if err != nil {
		return nil, err
	}
	c.extractSessionIDsFromURLLocked(dashboardURL)
	c.extractSessionIDsFromHTMLLocked(dashboardHTML)

	courses := ParseDashboard(dashboardHTML, c.nowFn())
	enriched := make([]Course, 0, len(courses))

	for _, course := range courses {
		if course.ReportURL == "" && course.SubjectID == "" {
			enriched = append(enriched, course)
			continue
		}

		reportURL, resolveErr := c.resolveCourseReportURLLocked(course, dashboardURL)
		if resolveErr != nil {
			enriched = append(enriched, course)
			continue
		}

		reportHTML, fetchErr := c.getAuthenticatedHTMLLocked(ctx, reportURL, dashboardURL, true)
		if fetchErr != nil {
			if errors.Is(fetchErr, ErrInvalidCredentials) ||
				errors.Is(fetchErr, ErrSessionExpired) ||
				errors.Is(fetchErr, ErrForbidden) {
				return nil, fetchErr
			}
			// Keep dashboard summary even if an individual course report fails transiently.
			enriched = append(enriched, course)
			continue
		}

		weights, assignments, reportedMark := ParseCourseReport(reportHTML)
		if course.CurrentMark == nil && reportedMark != nil {
			course.CurrentMark = reportedMark
		}
		course.CategoryWeights = weights
		course.Assignments = assignments
		enriched = append(enriched, course)
	}

	return enriched, nil
}

func (c *Client) fetchDashboardHTMLLocked(ctx context.Context) (string, *url.URL, error) {
	if htmlBody, dashURL, ok := c.consumeFreshCachedDashboardLocked(); ok {
		return htmlBody, dashURL, nil
	}

	targetURL, err := c.resolveDashboardURLLocked()
	if err != nil {
		return "", nil, err
	}

	body, finalURL, err := c.sendGetLocked(ctx, targetURL, nil)
	if err != nil {
		return "", nil, err
	}

	if IsLoginPage(body) {
		if c.lastUsername != "" && c.lastPassword != "" {
			if err := c.loginLocked(ctx, c.lastUsername, c.lastPassword); err != nil {
				return "", nil, err
			}
			if htmlBody, dashURL, ok := c.consumeFreshCachedDashboardLocked(); ok {
				return htmlBody, dashURL, nil
			}
			retryURL, err := c.resolveDashboardURLLocked()
			if err != nil {
				return "", nil, err
			}
			retryBody, retryFinalURL, err := c.sendGetLocked(ctx, retryURL, nil)
			if err != nil {
				return "", nil, err
			}
			if IsLoginPage(retryBody) {
				return "", nil, ErrSessionExpired
			}
			if !isLoginEndpointURL(retryFinalURL) {
				c.postLoginURL = cloneURL(retryFinalURL)
			}
			return retryBody, retryFinalURL, nil
		}
		return "", nil, ErrSessionExpired
	}

	if !isLoginEndpointURL(finalURL) {
		c.postLoginURL = cloneURL(finalURL)
	}
	return body, finalURL, nil
}

func (c *Client) getAuthenticatedHTMLLocked(ctx context.Context, targetURL, referer *url.URL, allowReauth bool) (string, error) {
	body, _, err := c.sendGetLocked(ctx, targetURL, referer)
	if err != nil {
		return "", err
	}
	if IsLoginPage(body) {
		if allowReauth && c.lastUsername != "" && c.lastPassword != "" {
			if err := c.loginLocked(ctx, c.lastUsername, c.lastPassword); err != nil {
				return "", err
			}
			refreshedURL := c.refreshSessionTokenParamLocked(targetURL)
			return c.getAuthenticatedHTMLLocked(ctx, refreshedURL, referer, false)
		}
		return "", ErrSessionExpired
	}
	return body, nil
}

func (c *Client) sendGetLocked(ctx context.Context, startURL, referer *url.URL) (string, *url.URL, error) {
	currentURL := cloneURL(startURL)
	currentReferer := cloneURL(referer)

	for hop := 0; hop <= maxRedirects; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, currentURL.String(), nil)
		if err != nil {
			return "", nil, fmt.Errorf("build GET request: %w", err)
		}
		c.applyDefaultHeaders(req)
		if currentReferer != nil {
			req.Header.Set("Referer", currentReferer.String())
		}

		resp, err := c.http.Do(req)
		if err != nil {
			return "", nil, fmt.Errorf("GET %s failed: %w", currentURL.Path, err)
		}
		bodyBytes, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return "", nil, fmt.Errorf("read response %s: %w", currentURL.Path, readErr)
		}

		c.syncSessionIDsFromCookiesLocked(currentURL)

		loc := strings.TrimSpace(resp.Header.Get("Location"))
		if isRedirectStatus(resp.StatusCode) && hop < maxRedirects && loc != "" {
			c.extractSessionIDsFromLocationLocked(loc)
			parsedLoc, parseErr := url.Parse(loc)
			if parseErr == nil {
				nextURL := currentURL.ResolveReference(parsedLoc)
				c.ensureListReportsStudentIDLocked(nextURL)
				currentReferer = currentURL
				currentURL = nextURL
				continue
			}
		}

		if err := checkHTTPStatus(resp.StatusCode); err != nil {
			return "", nil, err
		}
		return string(bodyBytes), currentURL, nil
	}

	return "", nil, errors.New("too many redirects from TeachAssist")
}

func (c *Client) resolveDashboardURLLocked() (*url.URL, error) {
	var base *url.URL
	if c.postLoginURL != nil && !isLoginEndpointURL(c.postLoginURL) {
		base = cloneURL(c.postLoginURL)
	} else {
		var err error
		base, err = url.Parse(c.baseURL + "/students/listReports.php")
		if err != nil {
			return nil, err
		}
	}
	c.ensureListReportsStudentIDLocked(base)
	return base, nil
}

func (c *Client) resolveCourseReportURLLocked(course Course, dashboardURL *url.URL) (*url.URL, error) {
	if course.ReportURL != "" {
		ref, err := url.Parse(strings.TrimSpace(course.ReportURL))
		if err != nil {
			return nil, err
		}
		base := dashboardURL
		if base == nil {
			base = c.postLoginURL
		}
		if base == nil {
			base, _ = url.Parse(c.baseURL + "/students/listReports.php")
		}
		resolved := base.ResolveReference(ref)
		if c.studentID != "" {
			q := resolved.Query()
			if q.Get("student_id") == "" {
				q.Set("student_id", c.studentID)
				resolved.RawQuery = q.Encode()
			}
		}
		return resolved, nil
	}

	fallback, err := url.Parse(c.baseURL + "/students/viewReport.php")
	if err != nil {
		return nil, err
	}
	q := fallback.Query()
	q.Set("subject_id", course.SubjectID)
	if c.studentID != "" {
		q.Set("student_id", c.studentID)
	}
	if c.schoolID != "" {
		q.Set("school_id", c.schoolID)
	}
	fallback.RawQuery = q.Encode()
	return fallback, nil
}

func (c *Client) ensureListReportsStudentIDLocked(u *url.URL) {
	if u == nil || c.studentID == "" {
		return
	}
	if strings.HasSuffix(strings.ToLower(u.Path), "/listreports.php") {
		q := u.Query()
		if q.Get("student_id") == "" {
			q.Set("student_id", c.studentID)
			u.RawQuery = q.Encode()
		}
	}
}

func (c *Client) refreshSessionTokenParamLocked(u *url.URL) *url.URL {
	if u == nil || c.jar == nil {
		return u
	}
	q := u.Query()
	if !q.Has("session_token") {
		return u
	}
	for _, ck := range c.jar.Cookies(u) {
		if ck.Name == "session_token" && ck.Value != "" {
			cp := cloneURL(u)
			q.Set("session_token", ck.Value)
			cp.RawQuery = q.Encode()
			return cp
		}
	}
	return u
}

func (c *Client) cacheDashboardLocked(htmlBody string, dashURL *url.URL, updatePostLogin bool) {
	if updatePostLogin && dashURL != nil {
		c.postLoginURL = cloneURL(dashURL)
	}
	c.cachedDash = htmlBody
	c.cachedDashURL = cloneURL(dashURL)
	c.cachedDashAt = c.nowFn()
}

func (c *Client) consumeFreshCachedDashboardLocked() (string, *url.URL, bool) {
	htmlBody := c.cachedDash
	dashURL := c.cachedDashURL
	cachedAt := c.cachedDashAt
	c.cachedDash = ""
	c.cachedDashURL = nil
	c.cachedDashAt = time.Time{}

	if htmlBody == "" || dashURL == nil || cachedAt.IsZero() {
		return "", nil, false
	}
	age := c.nowFn().Sub(cachedAt)
	if age > dashboardCacheTTL || math.Abs(age.Seconds()) > dashboardCacheTTL.Seconds() {
		return "", nil, false
	}
	return htmlBody, dashURL, true
}

func (c *Client) applyDefaultHeaders(req *http.Request) {
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", defaultAccept)
	req.Header.Set("Accept-Language", defaultAcceptLanguage)
}

func (c *Client) syncSessionIDsFromCookiesLocked(u *url.URL) {
	if u == nil || c.jar == nil {
		return
	}
	for _, ck := range c.jar.Cookies(u) {
		if ck.Value == "" || strings.EqualFold(ck.Value, "deleted") {
			continue
		}
		switch ck.Name {
		case "student_id":
			c.studentID = ck.Value
		case "session_school_id", "school_id":
			c.schoolID = ck.Value
		}
	}
}

func (c *Client) extractSessionIDsFromURLLocked(u *url.URL) {
	if u == nil {
		return
	}
	q := u.Query()
	if sid := strings.TrimSpace(q.Get("student_id")); sid != "" {
		c.studentID = sid
	}
	if scid := strings.TrimSpace(q.Get("school_id")); scid != "" {
		c.schoolID = scid
	}
}

func (c *Client) extractSessionIDsFromLocationLocked(location string) {
	if m := studentIDParamRe.FindStringSubmatch(location); m != nil {
		c.studentID = m[1]
	}
	if m := schoolIDParamRe.FindStringSubmatch(location); m != nil {
		c.schoolID = m[1]
	}
}

// extractSessionIDsFromHTMLLocked only fills missing IDs so unrelated links in
// full HTML pages never overwrite an explicit student_id/school_id from cookies or URLs.
func (c *Client) extractSessionIDsFromHTMLLocked(htmlBody string) {
	if c.studentID == "" {
		if m := studentIDParamRe.FindStringSubmatch(htmlBody); m != nil {
			c.studentID = m[1]
		}
	}
	if c.schoolID == "" {
		if m := schoolIDParamRe.FindStringSubmatch(htmlBody); m != nil {
			c.schoolID = m[1]
		}
	}
}

func isRedirectStatus(code int) bool {
	return code == http.StatusMovedPermanently ||
		code == http.StatusFound ||
		code == http.StatusSeeOther ||
		code == http.StatusTemporaryRedirect ||
		code == http.StatusPermanentRedirect
}

func isLoginEndpointURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Query().Has("error_message") {
		return true
	}
	path := strings.ToLower(u.Path)
	return path == "/" ||
		path == "/index.php" ||
		path == "/live" ||
		path == "/live/" ||
		path == "/live/index.php" ||
		path == "/yrdsb" ||
		path == "/yrdsb/" ||
		path == "/yrdsb/index.php"
}

func checkHTTPStatus(code int) error {
	if code == http.StatusForbidden {
		return ErrForbidden
	}
	if code >= 400 {
		return fmt.Errorf("TeachAssist returned HTTP %d", code)
	}
	return nil
}

func urlOrigin(u *url.URL) string {
	if u == nil {
		return "https://ta.yrdsb.ca"
	}
	return u.Scheme + "://" + u.Host
}

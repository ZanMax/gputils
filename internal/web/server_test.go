package web

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/maxzanoga/gputils/internal/gpu/fake"
)

func newWebServer(t *testing.T) (*httptest.Server, *fake.Manager) {
	t.Helper()
	mgr := fake.New(2)
	s, err := New(mgr, "admin", "hunter2", "session-secret")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.Routes(mux)
	return httptest.NewServer(mux), mgr
}

type session struct {
	client *http.Client
	csrf   string
}

var csrfMetaRe = regexp.MustCompile(`<meta name="csrf-token" content="([^"]*)"`)

func login(t *testing.T, ts *httptest.Server) *session {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := c.PostForm(ts.URL+"/login", url.Values{"username": {"admin"}, "password": {"hunter2"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login failed: status=%d", resp.StatusCode)
	}
	if cookies := resp.Cookies(); len(cookies) > 0 {
		if got := cookies[0].SameSite; got != http.SameSiteStrictMode {
			t.Errorf("session cookie SameSite=%v, want Strict", got)
		}
		if !cookies[0].HttpOnly {
			t.Error("session cookie is not HttpOnly")
		}
	}

	page, err := c.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer page.Body.Close()
	body, err := io.ReadAll(page.Body)
	if err != nil {
		t.Fatal(err)
	}
	match := csrfMetaRe.FindSubmatch(body)
	if match == nil {
		t.Fatal("dashboard did not expose a csrf token")
	}
	return &session{client: c, csrf: string(match[1])}
}

func (s *session) post(t *testing.T, ts *httptest.Server, path string, form url.Values) *http.Response {
	t.Helper()
	return s.postWithToken(t, ts, path, form, s.csrf)
}

func (s *session) postWithToken(t *testing.T, ts *httptest.Server, path string, form url.Values, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if token != "" {
		req.Header.Set("X-CSRF-Token", token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func fanSpeeds(m *fake.Manager) []int {
	var out []int
	for i := 0; i < m.Count(); i++ {
		out = append(out, m.FanSpeed(i, 0), m.FanSpeed(i, 1))
	}
	return out
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFanRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		form url.Values
	}{
		{"missing speed", url.Values{"gpu": {"all"}, "mode": {"manual"}}},
		{"empty speed", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {""}}},
		{"garbage speed", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"fast"}}},
		{"negative speed", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"-10"}}},
		{"speed over 100", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"140"}}},
		{"missing mode", url.Values{"gpu": {"all"}, "speed": {"50"}}},
		{"unknown mode", url.Values{"gpu": {"all"}, "mode": {"turbo"}, "speed": {"50"}}},
		{"non-numeric gpu", url.Values{"gpu": {"notanumber"}, "mode": {"manual"}, "speed": {"50"}}},
		{"gpu out of range", url.Values{"gpu": {"9"}, "mode": {"manual"}, "speed": {"50"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts, mgr := newWebServer(t)
			defer ts.Close()
			sess := login(t, ts)
			before := fanSpeeds(mgr)

			resp := sess.post(t, ts, "/fan", tc.form)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status=%d, want 400", resp.StatusCode)
			}
			if after := fanSpeeds(mgr); !equalInts(before, after) {
				t.Errorf("fans changed on rejected request: %v → %v", before, after)
			}
		})
	}
}

func TestFanManualAppliesToAllGPUs(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)

	resp := sess.post(t, ts, "/fan", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"65"}})
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	for i := 0; i < mgr.Count(); i++ {
		for fi := 0; fi < 2; fi++ {
			if got := mgr.FanSpeed(i, fi); got != 65 {
				t.Errorf("gpu %d fan %d speed=%d want 65", i, fi, got)
			}
		}
	}
}

func TestFanZeroSpeedIsAllowedWhenExplicit(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)

	resp := sess.post(t, ts, "/fan", url.Values{"gpu": {"0"}, "mode": {"manual"}, "speed": {"0"}})
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if got := mgr.FanSpeed(0, 0); got != 0 {
		t.Errorf("speed=%d want 0", got)
	}
}

func TestFanAutoIgnoresSpeed(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)

	resp := sess.post(t, ts, "/fan", url.Values{"gpu": {"all"}, "mode": {"auto"}})
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	for i := 0; i < mgr.Count(); i++ {
		if !mgr.IsFanAuto(i, 0) || !mgr.IsFanAuto(i, 1) {
			t.Errorf("gpu %d fans not in auto mode", i)
		}
	}
}

func TestFanRollsBackToAutoOnPartialFailure(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)
	mgr.FailFanAt(1)

	resp := sess.post(t, ts, "/fan", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"77"}})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status=%d, want 502", resp.StatusCode)
	}
	for fi := 0; fi < 2; fi++ {
		if !mgr.IsFanAuto(0, fi) {
			t.Errorf("gpu 0 fan %d left under manual control after rollback", fi)
		}
	}
}

func TestFanRollsBackToPreviousSpeedOnPartialFailure(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)

	resp := sess.post(t, ts, "/fan", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"55"}})
	if resp.StatusCode != 200 {
		t.Fatalf("setup status=%d", resp.StatusCode)
	}
	before := fanSpeeds(mgr)
	mgr.FailFanAt(1)

	resp = sess.post(t, ts, "/fan", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"77"}})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status=%d, want 502", resp.StatusCode)
	}
	if after := fanSpeeds(mgr); !equalInts(before, after) {
		t.Errorf("fans not rolled back: %v → %v", before, after)
	}
}

func TestPowerRejectsBadInput(t *testing.T) {
	cases := []struct {
		name string
		form url.Values
	}{
		{"missing watts", url.Values{"gpu": {"all"}}},
		{"garbage watts", url.Values{"gpu": {"all"}, "watts": {"lots"}}},
		{"zero watts", url.Values{"gpu": {"all"}, "watts": {"0"}}},
		{"non-numeric gpu", url.Values{"gpu": {"notanumber"}, "watts": {"250"}}},
		{"gpu out of range", url.Values{"gpu": {"9"}, "watts": {"250"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts, mgr := newWebServer(t)
			defer ts.Close()
			sess := login(t, ts)
			before := mgr.PowerLimit(0)

			resp := sess.post(t, ts, "/power", tc.form)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status=%d, want 400", resp.StatusCode)
			}
			if after := mgr.PowerLimit(0); after != before {
				t.Errorf("power changed on rejected request: %d → %d", before, after)
			}
		})
	}
}

func TestPowerRollsBackOnPartialFailure(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)
	before := mgr.PowerLimit(0)
	mgr.FailPowerAt(1)

	resp := sess.post(t, ts, "/power", url.Values{"gpu": {"all"}, "watts": {"260"}})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status=%d, want 502", resp.StatusCode)
	}
	if after := mgr.PowerLimit(0); after != before {
		t.Errorf("gpu 0 not rolled back: %d → %d", before, after)
	}
}

func TestStateChangingRoutesRequireSession(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	before := fanSpeeds(mgr)

	anon := &session{client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
	resp := anon.post(t, ts, "/fan", url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"0"}})
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("status=%d, want redirect to login", resp.StatusCode)
	}
	if after := fanSpeeds(mgr); !equalInts(before, after) {
		t.Errorf("fans changed without a session: %v → %v", before, after)
	}
}

func TestStateChangingRoutesRequireCSRFToken(t *testing.T) {
	cases := []struct {
		name  string
		token string
	}{
		{"missing token", ""},
		{"wrong token", "0000000000000000000000000000000000000000000000000000000000000000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts, mgr := newWebServer(t)
			defer ts.Close()
			sess := login(t, ts)
			before := fanSpeeds(mgr)

			resp := sess.postWithToken(t, ts, "/fan",
				url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"0"}}, tc.token)
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("status=%d, want 403", resp.StatusCode)
			}
			if after := fanSpeeds(mgr); !equalInts(before, after) {
				t.Errorf("fans changed without a csrf token: %v → %v", before, after)
			}
		})
	}
}

func TestCSRFTokensAreNotSharedBetweenSessions(t *testing.T) {
	ts, mgr := newWebServer(t)
	defer ts.Close()
	first := login(t, ts)
	second := login(t, ts)
	if first.csrf == second.csrf {
		t.Fatal("two sessions were issued the same csrf token")
	}
	before := fanSpeeds(mgr)

	resp := second.postWithToken(t, ts, "/fan",
		url.Values{"gpu": {"all"}, "mode": {"manual"}, "speed": {"0"}}, first.csrf)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status=%d, want 403 for another session's token", resp.StatusCode)
	}
	if after := fanSpeeds(mgr); !equalInts(before, after) {
		t.Errorf("fans changed with a foreign csrf token: %v → %v", before, after)
	}
}

func TestSessionCookieWithBadSignatureIsRejected(t *testing.T) {
	ts, _ := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)

	u, _ := url.Parse(ts.URL)
	cookies := sess.client.Jar.Cookies(u)
	if len(cookies) == 0 {
		t.Fatal("no session cookie issued")
	}
	token, _, _ := strings.Cut(cookies[0].Value, ".")

	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.AddCookie(&http.Cookie{Name: "gputils_session", Value: token + ".deadbeef"})
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Errorf("status=%d, want redirect to login for a forged cookie", resp.StatusCode)
	}
}

func TestSessionMapIsBounded(t *testing.T) {
	mgr := fake.New(1)
	s, err := New(mgr, "admin", "hunter2", "session-secret")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxSessions+50; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		if err := s.issueSession(rec, req); err != nil {
			t.Fatal(err)
		}
	}
	s.mu.Lock()
	n := len(s.sessions)
	s.mu.Unlock()
	if n > maxSessions {
		t.Errorf("session map grew to %d, want at most %d", n, maxSessions)
	}
}

func TestNewGeneratesSessionSecretWhenEmpty(t *testing.T) {
	s, err := New(fake.New(1), "admin", "hunter2", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.secret) == 0 {
		t.Fatal("session secret was not generated")
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	ts, _ := newWebServer(t)
	defer ts.Close()
	resp, err := http.PostForm(ts.URL+"/login", url.Values{"username": {"admin"}, "password": {"wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == "gputils_session" && c.Value != "" {
			t.Fatal("session issued for bad credentials")
		}
	}
}

func TestDashboardServedToAuthenticatedUser(t *testing.T) {
	ts, _ := newWebServer(t)
	defer ts.Close()
	sess := login(t, ts)

	resp, err := sess.client.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "gputils") {
		t.Error("dashboard missing content")
	}
}

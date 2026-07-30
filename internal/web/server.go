package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maxzanoga/gputils/internal/api"
	"github.com/maxzanoga/gputils/internal/gpu"
)

//go:embed templates/*.html
var tplFS embed.FS

const (
	sessionCookie = "gputils_session"
	csrfHeader    = "X-CSRF-Token"
	maxSessions   = 512
	sessionMaxAge = 60 * 60 * 24 * 365 * 10
)

type sessionEntry struct {
	csrf     string
	issuedAt time.Time
}

type Server struct {
	mgr      gpu.Manager
	api      *api.Server
	username string
	password string
	secret   []byte
	tpl      *template.Template

	mu       sync.Mutex
	sessions map[string]sessionEntry
}

func New(mgr gpu.Manager, username, password, secret string) (*Server, error) {
	tpl, err := template.ParseFS(tplFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	if secret == "" {
		generated, err := randomToken()
		if err != nil {
			return nil, err
		}
		secret = generated
	}
	return &Server{
		mgr:      mgr,
		username: username,
		password: password,
		secret:   []byte(secret),
		tpl:      tpl,
		sessions: make(map[string]sessionEntry),
	}, nil
}

func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/login", s.handleLogin)
	mux.HandleFunc("/logout", s.handleLogout)
	mux.Handle("/", s.session(http.HandlerFunc(s.handleDashboard)))
	mux.Handle("/power", s.guard(http.HandlerFunc(s.handlePower)))
	mux.Handle("/fan", s.guard(http.HandlerFunc(s.handleFan)))
	mux.Handle("/api/_proxy/gpus", s.session(http.HandlerFunc(s.handleProxyGPUs)))
	if s.api != nil {
		mux.Handle("/api/_proxy/settings", s.guard(http.HandlerFunc(s.handleProxySettings)))
		mux.Handle("/api/_proxy/settings/fan", s.guard(http.HandlerFunc(s.handleProxySettingsFan)))
		mux.Handle("/api/_proxy/settings/power", s.guard(http.HandlerFunc(s.handleProxySettingsPower)))
		mux.Handle("/api/_proxy/history", s.session(http.HandlerFunc(s.handleProxyHistory)))
		mux.Handle("/api/_proxy/server", s.session(http.HandlerFunc(s.handleProxyServer)))
	}
}

func (s *Server) handleProxyServer(w http.ResponseWriter, r *http.Request) {
	s.api.HandleServer(w, r)
}

func (s *Server) handleProxyHistory(w http.ResponseWriter, r *http.Request) {
	s.api.HandleHistory(w, r)
}

func (s *Server) SetAPI(a *api.Server) { s.api = a }

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func secretsEqual(a, b string) bool {
	ah := sha256.Sum256([]byte(a))
	bh := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ah[:], bh[:]) == 1
}

func (s *Server) sign(token string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) issueSession(w http.ResponseWriter, r *http.Request) error {
	token, err := randomToken()
	if err != nil {
		return err
	}
	csrf, err := randomToken()
	if err != nil {
		return err
	}
	cookie := token + "." + s.sign(token)

	s.mu.Lock()
	s.evictOldestLocked()
	s.sessions[cookie] = sessionEntry{csrf: csrf, issuedAt: time.Now()}
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    cookie,
		Path:     "/",
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   sessionMaxAge,
	})
	return nil
}

func (s *Server) evictOldestLocked() {
	for len(s.sessions) >= maxSessions {
		var oldestKey string
		var oldest time.Time
		for k, e := range s.sessions {
			if oldestKey == "" || e.issuedAt.Before(oldest) {
				oldestKey, oldest = k, e.issuedAt
			}
		}
		delete(s.sessions, oldestKey)
	}
}

func (s *Server) lookupSession(r *http.Request) (sessionEntry, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return sessionEntry{}, false
	}
	token, sig, found := strings.Cut(c.Value, ".")
	if !found {
		return sessionEntry{}, false
	}
	if !hmac.Equal([]byte(sig), []byte(s.sign(token))) {
		return sessionEntry{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.sessions[c.Value]
	return entry, ok
}

func (s *Server) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.lookupSession(r); !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entry, ok := s.lookupSession(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !secretsEqual(r.Header.Get(csrfHeader), entry.csrf) {
				http.Error(w, "csrf token missing or invalid", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		userOK := secretsEqual(r.FormValue("username"), s.username)
		passOK := secretsEqual(r.FormValue("password"), s.password)
		if userOK && passOK {
			if err := s.issueSession(w, r); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.tpl.ExecuteTemplate(w, "login.html", map[string]string{"Error": "invalid credentials"})
		return
	}
	s.tpl.ExecuteTemplate(w, "login.html", map[string]string{})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	entry, ok := s.lookupSession(r)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.tpl.ExecuteTemplate(w, "dashboard.html", map[string]string{"CSRFToken": entry.csrf})
}

type viewData struct {
	GPUs    []gpu.Snapshot
	Message string
	Error   string
}

var errBadRequest = errors.New("bad request")

func (s *Server) targets(gpuVal string) ([]int, error) {
	count := s.mgr.Count()
	if gpuVal == "all" {
		out := make([]int, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, i)
		}
		return out, nil
	}
	idx, err := strconv.Atoi(gpuVal)
	if err != nil {
		return nil, fmt.Errorf("%w: gpu must be an index or \"all\"", errBadRequest)
	}
	if idx < 0 || idx >= count {
		return nil, fmt.Errorf("%w: gpu %d out of range", errBadRequest, idx)
	}
	return []int{idx}, nil
}

func statusFor(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, errBadRequest):
		return http.StatusBadRequest
	default:
		return http.StatusBadGateway
	}
}

func (s *Server) render(w http.ResponseWriter, name string, vd viewData, status int) {
	vd.GPUs, _ = s.mgr.SnapshotAll()
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	s.tpl.ExecuteTemplate(w, name, vd)
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	vd := viewData{}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		err := s.applyPowerForm(r)
		status = statusFor(err)
		if err != nil {
			vd.Error = err.Error()
		} else {
			vd.Message = "applied"
		}
	}
	s.render(w, "power.html", vd, status)
}

func (s *Server) applyPowerForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("%w: %v", errBadRequest, err)
	}
	watts64, err := strconv.ParseUint(r.FormValue("watts"), 10, 32)
	if err != nil {
		return fmt.Errorf("%w: watts must be a positive integer", errBadRequest)
	}
	if watts64 == 0 {
		return fmt.Errorf("%w: watts must be greater than zero", errBadRequest)
	}
	idxs, err := s.targets(r.FormValue("gpu"))
	if err != nil {
		return err
	}
	limits := make(map[int]uint32, len(idxs))
	for _, i := range idxs {
		limits[i] = uint32(watts64)
	}
	return gpu.ApplyPowerLimits(s.mgr, limits)
}

func (s *Server) handleFan(w http.ResponseWriter, r *http.Request) {
	vd := viewData{}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		err := s.applyFanForm(r)
		status = statusFor(err)
		if err != nil {
			vd.Error = err.Error()
		} else {
			vd.Message = "applied"
		}
	}
	s.render(w, "fan.html", vd, status)
}

func (s *Server) applyFanForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("%w: %v", errBadRequest, err)
	}
	mode := r.FormValue("mode")
	if mode != "auto" && mode != "manual" {
		return fmt.Errorf("%w: mode must be \"auto\" or \"manual\"", errBadRequest)
	}
	speed := 0
	if mode == "manual" {
		raw := r.FormValue("speed")
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("%w: speed must be an integer 0..100", errBadRequest)
		}
		if parsed < 0 || parsed > 100 {
			return fmt.Errorf("%w: speed %d out of range 0..100", errBadRequest, parsed)
		}
		speed = parsed
	}
	idxs, err := s.targets(r.FormValue("gpu"))
	if err != nil {
		return err
	}
	if mode == "auto" {
		return gpu.ApplyFanAuto(s.mgr, idxs)
	}
	return gpu.ApplyFanSpeeds(s.mgr, idxs, speed)
}

func (s *Server) handleProxySettings(w http.ResponseWriter, r *http.Request) {
	s.api.HandleSettingsGet(w, r)
}
func (s *Server) handleProxySettingsFan(w http.ResponseWriter, r *http.Request) {
	s.api.HandleSettingsFan(w, r)
}
func (s *Server) handleProxySettingsPower(w http.ResponseWriter, r *http.Request) {
	s.api.HandleSettingsPower(w, r)
}

func (s *Server) handleProxyGPUs(w http.ResponseWriter, r *http.Request) {
	snaps, err := s.mgr.SnapshotAll()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(snaps)
}

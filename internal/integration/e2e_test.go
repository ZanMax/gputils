package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maxzanoga/gputils/internal/api"
	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/controller"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu"
	"github.com/maxzanoga/gputils/internal/gpu/fake"
	"github.com/maxzanoga/gputils/internal/web"
)

func newTestServer(t *testing.T) (*httptest.Server, *fake.Manager) {
	t.Helper()
	mgr := fake.New(2)
	mux := http.NewServeMux()
	api.New(mgr, "secret-key").Routes(mux)
	w, err := web.New(mgr, "admin", "admin", "session-secret")
	if err != nil {
		t.Fatal(err)
	}
	w.Routes(mux)
	return httptest.NewServer(mux), mgr
}

func TestE2E_API_Power(t *testing.T) {
	srv, mgr := newTestServer(t)
	defer srv.Close()

	body := bytes.NewBufferString(`{"limit_watts":250}`)
	req, _ := http.NewRequest("POST", srv.URL+"/api/gpus/0/power", body)
	req.Header.Set("X-API-Key", "secret-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	var p gpu.PowerInfo
	json.NewDecoder(resp.Body).Decode(&p)
	if p.LimitW != 250 {
		t.Fatalf("limit=%d", p.LimitW)
	}
	if mgr.Devices[0].Power.LimitW != 250 {
		t.Fatalf("not applied: %d", mgr.Devices[0].Power.LimitW)
	}
}

func TestE2E_API_Fan(t *testing.T) {
	srv, mgr := newTestServer(t)
	defer srv.Close()

	body := bytes.NewBufferString(`{"speed_percent":75,"fan_index":-1}`)
	req, _ := http.NewRequest("POST", srv.URL+"/api/gpus/0/fan", body)
	req.Header.Set("X-API-Key", "secret-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	for _, f := range mgr.Devices[0].Fans {
		if f.SpeedPct != 75 {
			t.Fatalf("fan %d not 75: %d", f.Index, f.SpeedPct)
		}
	}
}

func TestE2E_API_Auth(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/gpus")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
}

func TestE2E_Web_LoginAndDashboard(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	form := url.Values{"username": {"admin"}, "password": {"admin"}}
	resp, err := c.PostForm(srv.URL+"/login", form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("login status=%d", resp.StatusCode)
	}

	resp, err = c.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("dashboard status=%d", resp.StatusCode)
	}
	buf := new(bytes.Buffer)
	buf.ReadFrom(resp.Body)
	if !strings.Contains(buf.String(), "gputils") {
		t.Fatalf("dashboard missing content")
	}
}

func newSettingsStack(t *testing.T) (*httptest.Server, *fake.Manager, *controller.Controller, *config.Config) {
	t.Helper()
	mgr := fake.New(2)
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{
		Server: config.Server{APIKey: "secret-key", SessionSecret: "s", WebAuth: config.WebAuth{Username: "admin", Password: "admin"}},
		Power:  config.Power{Mode: "off"},
		Fan: config.Fan{
			Enabled:               false,
			UpdateIntervalSeconds: 1,
			CriticalTempCelsius:   90,
			Curve: []fancurve.Range{
				{MinTemp: 0, MaxTemp: 50, FanSpeed: 30, Hysteresis: 3},
				{MinTemp: 50, MaxTemp: 100, FanSpeed: 80, Hysteresis: 3},
			},
		},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	ctrl := controller.New(mgr, cfg)
	mux := http.NewServeMux()
	api.New(mgr, "secret-key").WithSettings(ctrl, cfg, path).Routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, mgr, ctrl, cfg
}

func postAPI(t *testing.T, srv *httptest.Server, path, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
	req.Header.Set("X-API-Key", "secret-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestE2E_FanControlEnableDisableWithoutRestart(t *testing.T) {
	srv, mgr, ctrl, cfg := newSettingsStack(t)
	mgr.SetTemp(0, 60)
	mgr.SetTemp(1, 60)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		ctrl.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()

	if mgr.FanSpeed(0, 0) == 80 {
		t.Fatal("fans driven while control is disabled")
	}

	body := `{"gpu":null,"enabled":true,"temperature_ranges":[
		{"min_temperature":0,"max_temperature":50,"fan_speed":30,"hysteresis":3},
		{"min_temperature":50,"max_temperature":100,"fan_speed":80,"hysteresis":3}]}`
	if resp := postAPI(t, srv, "/api/settings/fan", body); resp.StatusCode != 200 {
		t.Fatalf("enable status=%d", resp.StatusCode)
	}
	if !cfg.Fan.Enabled {
		t.Fatal("config not marked enabled")
	}
	waitFor(t, "fans to follow the curve", func() bool {
		return mgr.FanSpeed(0, 0) == 80 && mgr.FanSpeed(1, 0) == 80
	})

	if resp := postAPI(t, srv, "/api/settings/fan", `{"gpu":null,"enabled":false}`); resp.StatusCode != 200 {
		t.Fatalf("disable status=%d", resp.StatusCode)
	}
	waitFor(t, "fans to return to hardware auto", func() bool {
		return mgr.IsFanAuto(0, 0) && mgr.IsFanAuto(1, 0)
	})
}

func TestE2E_PerGPUPowerKeepsOtherGPUs(t *testing.T) {
	srv, _, _, cfg := newSettingsStack(t)

	if resp := postAPI(t, srv, "/api/settings/power", `{"gpu":null,"limit_watts":250}`); resp.StatusCode != 200 {
		t.Fatalf("bulk status=%d", resp.StatusCode)
	}
	if resp := postAPI(t, srv, "/api/settings/power", `{"gpu":1,"limit_watts":300}`); resp.StatusCode != 200 {
		t.Fatalf("per-gpu status=%d", resp.StatusCode)
	}
	if cfg.Power.ManualLimits[0] != 250 || cfg.Power.ManualLimits[1] != 300 {
		t.Fatalf("manual limits=%v want {0:250 1:300}", cfg.Power.ManualLimits)
	}
}

func TestE2E_Web_RejectsBadLogin(t *testing.T) {
	srv, _ := newTestServer(t)
	defer srv.Close()
	resp, err := http.PostForm(srv.URL+"/login", url.Values{"username": {"x"}, "password": {"y"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}

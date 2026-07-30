package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/controller"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu"
	"github.com/maxzanoga/gputils/internal/gpu/fake"
	"github.com/maxzanoga/gputils/internal/storage"
)

func newTestServer(t *testing.T) (*httptest.Server, *fake.Manager) {
	t.Helper()
	m := fake.New(2)
	s := New(m, "secret")
	mux := http.NewServeMux()
	s.Routes(mux)
	return httptest.NewServer(mux), m
}

func do(t *testing.T, ts *httptest.Server, method, path, key, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestHealthNoAuth(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/health", "", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d", r.StatusCode)
	}
}

func TestAuthRequired(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/gpus", "", "")
	if r.StatusCode != 401 {
		t.Fatalf("status=%d", r.StatusCode)
	}
}

func TestListGPUs(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/gpus", "secret", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d", r.StatusCode)
	}
	var snaps []gpu.Snapshot
	if err := json.NewDecoder(r.Body).Decode(&snaps); err != nil {
		t.Fatal(err)
	}
	if len(snaps) != 2 {
		t.Errorf("got %d", len(snaps))
	}
}

func TestGetGPU(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/gpus/1", "secret", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d", r.StatusCode)
	}
	r = do(t, ts, "GET", "/api/gpus/9", "secret", "")
	if r.StatusCode != 404 {
		t.Fatalf("status=%d", r.StatusCode)
	}
}

func TestStatsEndpoint(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/gpus/0/stats", "secret", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d", r.StatusCode)
	}
	var st gpu.Stats
	if err := json.NewDecoder(r.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	if st.MemTotalMB == 0 {
		t.Errorf("expected mem total")
	}
}

func TestSetGPUPower(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	body, _ := json.Marshal(map[string]uint32{"limit_watts": 200})
	r := do(t, ts, "POST", "/api/gpus/0/power", "secret", string(body))
	if r.StatusCode != 200 {
		t.Fatalf("status=%d", r.StatusCode)
	}
	if m.Devices[0].Power.LimitW != 200 {
		t.Errorf("limit not applied")
	}
}

func TestSetGPUPowerClamp(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	body, _ := json.Marshal(map[string]uint32{"limit_watts": 9000})
	do(t, ts, "POST", "/api/gpus/0/power", "secret", string(body))
	if m.Devices[0].Power.LimitW != m.Devices[0].Power.MaxLimitW {
		t.Errorf("expected clamp to max")
	}
}

func TestSetGPUFanSpeed(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	pct := 80
	body, _ := json.Marshal(fanReq{SpeedPercent: &pct, FanIndex: 0})
	r := do(t, ts, "POST", "/api/gpus/0/fan", "secret", string(body))
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if m.Devices[0].Fans[0].SpeedPct != 80 {
		t.Errorf("fan not set")
	}
}

func TestSetGPUFanAllFans(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	pct := 55
	body, _ := json.Marshal(fanReq{SpeedPercent: &pct, FanIndex: -1})
	do(t, ts, "POST", "/api/gpus/0/fan", "secret", string(body))
	for _, f := range m.Devices[0].Fans {
		if f.SpeedPct != 55 {
			t.Errorf("fan %d=%d", f.Index, f.SpeedPct)
		}
	}
}

func TestSetGPUFanAuto(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	body, _ := json.Marshal(fanReq{Auto: true, FanIndex: 0})
	do(t, ts, "POST", "/api/gpus/0/fan", "secret", string(body))
	if !m.Devices[0].FanAuto[0] {
		t.Errorf("auto not set")
	}
}

func TestPowerBulkAll(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	body, _ := json.Marshal(powerBulkReq{Mode: "all", LimitWatts: 280})
	do(t, ts, "POST", "/api/power", "secret", string(body))
	for _, d := range m.Devices {
		if d.Power.LimitW != 280 {
			t.Errorf("got %d", d.Power.LimitW)
		}
	}
}

func TestPowerBulkManual(t *testing.T) {
	ts, m := newTestServer(t)
	defer ts.Close()
	body, _ := json.Marshal(powerBulkReq{Mode: "manual", ManualLimits: map[int]uint32{0: 150, 1: 350}})
	do(t, ts, "POST", "/api/power", "secret", string(body))
	if m.Devices[0].Power.LimitW != 150 || m.Devices[1].Power.LimitW != 350 {
		t.Errorf("got %d %d", m.Devices[0].Power.LimitW, m.Devices[1].Power.LimitW)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "DELETE", "/api/gpus", "secret", "")
	if r.StatusCode != 405 {
		t.Errorf("got %d", r.StatusCode)
	}
}

func TestBadJSON(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	req, _ := http.NewRequest("POST", ts.URL+"/api/power", bytes.NewReader([]byte("not json")))
	req.Header.Set("X-API-Key", "secret")
	r, _ := http.DefaultClient.Do(req)
	if r.StatusCode != 400 {
		t.Errorf("got %d", r.StatusCode)
	}
}

func newSettingsServer(t *testing.T) (*httptest.Server, *fake.Manager, *config.Config, string) {
	t.Helper()
	m := fake.New(2)
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	cfg := &config.Config{
		Server: config.Server{Listen: ":0", APIKey: "secret", WebAuth: config.WebAuth{Username: "u", Password: "p"}, SessionSecret: "s"},
		Power:  config.Power{Mode: "off"},
		Fan: config.Fan{
			Enabled:               true,
			UpdateIntervalSeconds: 5,
			CriticalTempCelsius:   100,
			Curve: []fancurve.Range{
				{MinTemp: 0, MaxTemp: 50, FanSpeed: 30, Hysteresis: 3},
				{MinTemp: 50, MaxTemp: 100, FanSpeed: 80, Hysteresis: 3},
			},
		},
	}
	if err := config.Save(p, cfg); err != nil {
		t.Fatal(err)
	}
	ctrl := controller.New(m, cfg)
	s := New(m, "secret").WithSettings(ctrl, cfg, p)
	mux := http.NewServeMux()
	s.Routes(mux)
	return httptest.NewServer(mux), m, cfg, p
}

func TestSettingsGet(t *testing.T) {
	ts, _, _, _ := newSettingsServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/settings", "secret", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d", r.StatusCode)
	}
	var resp settingsResponse
	if err := json.NewDecoder(r.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Fan.Curve) != 2 {
		t.Errorf("curve len=%d", len(resp.Fan.Curve))
	}
}

func TestSettingsFanAll(t *testing.T) {
	ts, _, cfg, path := newSettingsServer(t)
	defer ts.Close()
	body := `{
		"gpu": null,
		"time_to_update": 7,
		"temperature_ranges": [
			{"min_temperature":0,"max_temperature":60,"fan_speed":40,"hysteresis":3},
			{"min_temperature":60,"max_temperature":100,"fan_speed":90,"hysteresis":3}
		]
	}`
	r := do(t, ts, "POST", "/api/settings/fan", "secret", body)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if cfg.Fan.UpdateIntervalSeconds != 7 {
		t.Errorf("interval=%d", cfg.Fan.UpdateIntervalSeconds)
	}
	if len(cfg.Fan.Curve) != 2 || cfg.Fan.Curve[0].FanSpeed != 40 {
		t.Errorf("curve not updated: %+v", cfg.Fan.Curve)
	}
	if cfg.Fan.CurvesPerGPU != nil {
		t.Errorf("per-gpu should be cleared")
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "fan_speed: 40") {
		t.Errorf("config not persisted: %s", data)
	}
}

func TestSettingsFanSingleGPU(t *testing.T) {
	ts, _, cfg, _ := newSettingsServer(t)
	defer ts.Close()
	body := `{
		"gpu": 1,
		"temperature_ranges": [
			{"min_temperature":0,"max_temperature":100,"fan_speed":55,"hysteresis":0}
		]
	}`
	r := do(t, ts, "POST", "/api/settings/fan", "secret", body)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if len(cfg.Fan.CurvesPerGPU[1]) != 1 || cfg.Fan.CurvesPerGPU[1][0].FanSpeed != 55 {
		t.Errorf("per-gpu not set: %+v", cfg.Fan.CurvesPerGPU)
	}
	if len(cfg.Fan.Curve) != 2 {
		t.Errorf("global curve modified: %+v", cfg.Fan.Curve)
	}
}

func TestSettingsFanInvalidCurve(t *testing.T) {
	ts, _, cfg, _ := newSettingsServer(t)
	defer ts.Close()
	body := `{"gpu":null,"temperature_ranges":[{"min_temperature":50,"max_temperature":40,"fan_speed":30,"hysteresis":3}]}`
	r := do(t, ts, "POST", "/api/settings/fan", "secret", body)
	if r.StatusCode != 400 {
		t.Fatalf("expected 400, got %d", r.StatusCode)
	}
	if cfg.Fan.Curve[0].FanSpeed != 30 {
		t.Errorf("curve mutated on invalid input: %+v", cfg.Fan.Curve)
	}
}

func TestSettingsFanDisable(t *testing.T) {
	ts, _, cfg, path := newSettingsServer(t)
	defer ts.Close()
	r := do(t, ts, "POST", "/api/settings/fan", "secret", `{"gpu":null,"enabled":false}`)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if cfg.Fan.Enabled {
		t.Errorf("fan control still enabled in memory")
	}
	if len(cfg.Fan.Curve) != 2 {
		t.Errorf("curve should be preserved when disabling: %+v", cfg.Fan.Curve)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "enabled: false") {
		t.Errorf("disabled state not persisted: %s", data)
	}
}

func TestSettingsFanReEnable(t *testing.T) {
	ts, _, cfg, _ := newSettingsServer(t)
	defer ts.Close()
	cfg.Fan.Enabled = false
	body := `{
		"gpu": null,
		"enabled": true,
		"temperature_ranges": [
			{"min_temperature":0,"max_temperature":100,"fan_speed":45,"hysteresis":3}
		]
	}`
	r := do(t, ts, "POST", "/api/settings/fan", "secret", body)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if !cfg.Fan.Enabled {
		t.Errorf("fan control not re-enabled")
	}
}

func TestSettingsFanEnableRequiresCurve(t *testing.T) {
	ts, _, _, _ := newSettingsServer(t)
	defer ts.Close()
	r := do(t, ts, "POST", "/api/settings/fan", "secret", `{"gpu":null,"enabled":true}`)
	if r.StatusCode != 400 {
		t.Fatalf("expected 400 for empty curve, got %d", r.StatusCode)
	}
}

func TestSettingsPowerAll(t *testing.T) {
	ts, mgr, cfg, _ := newSettingsServer(t)
	defer ts.Close()
	body := `{"gpu":null,"limit_watts":260}`
	r := do(t, ts, "POST", "/api/settings/power", "secret", body)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if cfg.Power.Mode != "all" || cfg.Power.LimitWatts != 260 {
		t.Errorf("power cfg: %+v", cfg.Power)
	}
	for i, d := range mgr.Devices {
		if d.Power.LimitW != 260 {
			t.Errorf("gpu %d limit=%d", i, d.Power.LimitW)
		}
	}
}

func TestSettingsPowerSingleGPU(t *testing.T) {
	ts, mgr, cfg, _ := newSettingsServer(t)
	defer ts.Close()
	body := `{"gpu":0,"limit_watts":220}`
	r := do(t, ts, "POST", "/api/settings/power", "secret", body)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if cfg.Power.Mode != "manual" || cfg.Power.ManualLimits[0] != 220 {
		t.Errorf("power cfg: %+v", cfg.Power)
	}
	if mgr.Devices[0].Power.LimitW != 220 {
		t.Errorf("gpu0 not applied: %d", mgr.Devices[0].Power.LimitW)
	}
	if mgr.Devices[1].Power.LimitW == 220 {
		t.Errorf("gpu1 should not be touched")
	}
}

func TestSettingsPowerSingleGPUKeepsOtherLimits(t *testing.T) {
	ts, mgr, cfg, path := newSettingsServer(t)
	defer ts.Close()

	r := do(t, ts, "POST", "/api/settings/power", "secret", `{"gpu":null,"limit_watts":250}`)
	if r.StatusCode != 200 {
		t.Fatalf("setup status=%d body=%s", r.StatusCode, readBody(r))
	}

	r = do(t, ts, "POST", "/api/settings/power", "secret", `{"gpu":1,"limit_watts":300}`)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if cfg.Power.Mode != "manual" {
		t.Fatalf("mode=%q want manual", cfg.Power.Mode)
	}
	want := map[int]uint32{0: 250, 1: 300}
	if len(cfg.Power.ManualLimits) != len(want) {
		t.Fatalf("manual_limits=%v want %v", cfg.Power.ManualLimits, want)
	}
	for i, watts := range want {
		if cfg.Power.ManualLimits[i] != watts {
			t.Errorf("gpu %d limit=%d want %d", i, cfg.Power.ManualLimits[i], watts)
		}
	}
	if got := mgr.PowerLimit(0); got != 250 {
		t.Errorf("gpu 0 hardware limit=%d want 250", got)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "0: 250") {
		t.Errorf("other GPU limit not persisted: %s", data)
	}
}

func TestSettingsPowerSingleGPUSeedsFromHardware(t *testing.T) {
	ts, mgr, cfg, _ := newSettingsServer(t)
	defer ts.Close()

	r := do(t, ts, "POST", "/api/settings/power", "secret", `{"gpu":0,"limit_watts":220}`)
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	if cfg.Power.ManualLimits[0] != 220 {
		t.Errorf("gpu 0 limit=%d want 220", cfg.Power.ManualLimits[0])
	}
	if got, want := cfg.Power.ManualLimits[1], mgr.PowerLimit(1); got != want {
		t.Errorf("gpu 1 seeded limit=%d want current hardware limit %d", got, want)
	}
}

func TestSettingsPowerRollsBackHardwareWhenSaveFails(t *testing.T) {
	m := fake.New(2)
	dir := t.TempDir()
	cfg := &config.Config{
		Server: config.Server{APIKey: "secret", WebAuth: config.WebAuth{Username: "u", Password: "p"}},
		Power:  config.Power{Mode: "off"},
		Fan:    config.Fan{Enabled: false},
	}
	ctrl := controller.New(m, cfg)
	s := New(m, "secret").WithSettings(ctrl, cfg, dir)
	mux := http.NewServeMux()
	s.Routes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()

	before := m.PowerLimit(0)
	r := do(t, ts, "POST", "/api/settings/power", "secret", `{"gpu":null,"limit_watts":260}`)
	if r.StatusCode != 500 {
		t.Fatalf("status=%d want 500 (save must fail), body=%s", r.StatusCode, readBody(r))
	}
	for i := 0; i < m.Count(); i++ {
		if got := m.PowerLimit(i); got != before {
			t.Errorf("gpu %d limit=%d, want %d restored after failed save", i, got, before)
		}
	}
	if cfg.Power.Mode != "off" {
		t.Errorf("config not rolled back: %+v", cfg.Power)
	}
}

func TestSettingsPowerRollsBackOnPartialHardwareFailure(t *testing.T) {
	ts, mgr, cfg, _ := newSettingsServer(t)
	defer ts.Close()
	before := mgr.PowerLimit(0)
	mgr.FailPowerAt(1)

	r := do(t, ts, "POST", "/api/settings/power", "secret", `{"gpu":null,"limit_watts":260}`)
	if r.StatusCode != 400 {
		t.Fatalf("status=%d want 400, body=%s", r.StatusCode, readBody(r))
	}
	if got := mgr.PowerLimit(0); got != before {
		t.Errorf("gpu 0 limit=%d want %d restored", got, before)
	}
	if cfg.Power.Mode != "off" {
		t.Errorf("config not rolled back: %+v", cfg.Power)
	}
}

func TestPowerBulkRollsBackOnPartialFailure(t *testing.T) {
	ts, mgr := newTestServer(t)
	defer ts.Close()
	before := mgr.PowerLimit(0)
	mgr.FailPowerAt(1)

	r := do(t, ts, "POST", "/api/power", "secret", `{"mode":"all","limit_watts":260}`)
	if r.StatusCode != 400 {
		t.Fatalf("status=%d want 400", r.StatusCode)
	}
	if got := mgr.PowerLimit(0); got != before {
		t.Errorf("gpu 0 limit=%d want %d restored", got, before)
	}
}

func TestSetGPUFanRejectsOutOfRangeSpeed(t *testing.T) {
	ts, mgr := newTestServer(t)
	defer ts.Close()
	before := mgr.FanSpeed(0, 0)

	r := do(t, ts, "POST", "/api/gpus/0/fan", "secret", `{"speed_percent":150,"fan_index":-1}`)
	if r.StatusCode != 400 {
		t.Fatalf("status=%d want 400", r.StatusCode)
	}
	if got := mgr.FanSpeed(0, 0); got != before {
		t.Errorf("fan speed=%d want %d unchanged", got, before)
	}
}

func newHistoryServer(t *testing.T, retentionDays int) *httptest.Server {
	t.Helper()
	m := fake.New(1)
	store, err := storage.Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	snaps, _ := m.SnapshotAll()
	if err := store.Insert(context.Background(), time.Now().Unix(), snaps); err != nil {
		t.Fatal(err)
	}
	s := New(m, "secret").WithStorage(store, retentionDays)
	mux := http.NewServeMux()
	s.Routes(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts
}

func TestHistoryClampsStep(t *testing.T) {
	ts := newHistoryServer(t, 7)
	span := int64(7 * 24 * 60 * 60)

	r := do(t, ts, "GET", fmt.Sprintf("/api/history?metric=temp_c&since=%d&step=1", span), "secret", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	var res storage.QueryResult
	if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	if want := storage.AutoStep(span); res.Step < want {
		t.Errorf("step=%d, want at least %d", res.Step, want)
	}
}

func TestHistoryClampsSinceToRetention(t *testing.T) {
	ts := newHistoryServer(t, 1)
	oneDay := int64(24 * 60 * 60)

	r := do(t, ts, "GET", "/api/history?metric=temp_c&since=31536000", "secret", "")
	if r.StatusCode != 200 {
		t.Fatalf("status=%d body=%s", r.StatusCode, readBody(r))
	}
	var res storage.QueryResult
	if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	if span := res.To - res.From; span > oneDay {
		t.Errorf("range=%ds, want clamped to retention %ds", span, oneDay)
	}
}

func TestHistoryRejectsBadParams(t *testing.T) {
	ts := newHistoryServer(t, 7)
	for _, path := range []string{
		"/api/history?metric=bogus",
		"/api/history?since=0",
		"/api/history?since=-5",
		"/api/history?step=0",
		"/api/history?gpu=x",
	} {
		r := do(t, ts, "GET", path, "secret", "")
		if r.StatusCode != 400 {
			t.Errorf("%s: status=%d want 400", path, r.StatusCode)
		}
	}
}

func TestHistoryUnavailableWithoutStorage(t *testing.T) {
	ts, _ := newTestServer(t)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/history", "secret", "")
	if r.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status=%d want 503", r.StatusCode)
	}
}

func TestSettingsUnavailableWithoutWithSettings(t *testing.T) {
	m := fake.New(1)
	s := New(m, "secret")
	mux := http.NewServeMux()
	s.Routes(mux)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	r := do(t, ts, "GET", "/api/settings", "secret", "")
	if r.StatusCode != 503 {
		t.Fatalf("status=%d", r.StatusCode)
	}
}

func readBody(r *http.Response) string {
	var b bytes.Buffer
	b.ReadFrom(r.Body)
	return b.String()
}

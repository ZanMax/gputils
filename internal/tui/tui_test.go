package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu/fake"
)

func key(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func send(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	mi, _ := m.Update(msg)
	return mi.(Model)
}

func TestListSelection(t *testing.T) {
	m := New(fake.New(3))
	if m.screen != screenList {
		t.Fatalf("default screen not list: %d", m.screen)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.selected != 2 {
		t.Fatalf("selected=%d", m.selected)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyUp})
	if m.selected != 1 {
		t.Fatalf("selected=%d", m.selected)
	}
}

func TestEnterOpensDetail(t *testing.T) {
	m := New(fake.New(2))
	m = send(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != screenDetail {
		t.Fatalf("not in detail screen: %d", m.screen)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != screenList {
		t.Fatalf("did not return to list: %d", m.screen)
	}
}

func TestDetailPowerAdjust(t *testing.T) {
	mgr := fake.New(1)
	m := New(mgr)
	m = send(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if mgr.Devices[0].Power.LimitW != 305 {
		t.Fatalf("power not bumped: %d", mgr.Devices[0].Power.LimitW)
	}
	m = send(t, m, key("+"))
	if mgr.Devices[0].Power.LimitW != 330 {
		t.Fatalf("big power step: %d", mgr.Devices[0].Power.LimitW)
	}
}

func TestDetailFanAdjustAndAuto(t *testing.T) {
	mgr := fake.New(1)
	m := New(mgr)
	m = send(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.detailFocus != detailFan {
		t.Fatalf("focus=%d", m.detailFocus)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if mgr.Devices[0].Fans[0].SpeedPct != 45 {
		t.Fatalf("fan not bumped: %d", mgr.Devices[0].Fans[0].SpeedPct)
	}
	m = send(t, m, key("f"))
	if !mgr.Devices[0].FanAuto[0] {
		t.Fatalf("fan should be auto")
	}
}

func TestSettingsOpenAndPowerApply(t *testing.T) {
	mgr := fake.New(2)
	cfg := &config.Config{
		Server: config.Server{APIKey: "k", WebAuth: config.WebAuth{Username: "u", Password: "p"}},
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
	m := NewWithConfig(mgr, cfg, "")
	m = send(t, m, key("s"))
	if m.screen != screenSettings {
		t.Fatalf("not in settings: %d", m.screen)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.settingsFields[m.settingsCursor].kind != "power" {
		t.Fatalf("cursor not on power: %+v", m.settingsFields[m.settingsCursor])
	}
	for i := 0; i < 4; i++ {
		m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	}
	wantPower := m.settingsPower
	m = send(t, m, key("a"))
	for i := 0; i < mgr.Count(); i++ {
		if mgr.Devices[i].Power.LimitW != uint32(wantPower) {
			t.Errorf("gpu %d limit=%d want %d", i, mgr.Devices[i].Power.LimitW, wantPower)
		}
	}
	if cfg.Power.Mode != "all" || cfg.Power.LimitWatts != uint32(wantPower) {
		t.Errorf("cfg power not updated: %+v", cfg.Power)
	}
}

func TestSettingsPerGPUPowerKeepsExistingManualLimits(t *testing.T) {
	mgr := fake.New(3)
	cfg := &config.Config{
		Server: config.Server{APIKey: "k", WebAuth: config.WebAuth{Username: "u", Password: "p"}},
		Power: config.Power{
			Mode:         "off",
			ManualLimits: map[int]uint32{0: 200, 1: 210},
		},
		Fan: config.Fan{
			Enabled:               true,
			UpdateIntervalSeconds: 5,
			CriticalTempCelsius:   100,
			Curve: []fancurve.Range{
				{MinTemp: 0, MaxTemp: 100, FanSpeed: 40, Hysteresis: 3},
			},
		},
	}
	m := NewWithConfig(mgr, cfg, "")
	m = send(t, m, key("s"))
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.settingsScope != 0 {
		t.Fatalf("scope=%d want 0", m.settingsScope)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.settingsScope != 1 {
		t.Fatalf("scope=%d want 1", m.settingsScope)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.settingsFields[m.settingsCursor].kind != "power" {
		t.Fatalf("cursor not on power: %+v", m.settingsFields[m.settingsCursor])
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	want := uint32(m.settingsPower)
	m = send(t, m, key("a"))

	if m.err != "" {
		t.Fatalf("apply error: %s", m.err)
	}
	if cfg.Power.Mode != "manual" {
		t.Fatalf("mode=%q want manual", cfg.Power.Mode)
	}
	if cfg.Power.ManualLimits[0] != 200 {
		t.Errorf("gpu 0 limit=%d want 200 preserved", cfg.Power.ManualLimits[0])
	}
	if cfg.Power.ManualLimits[1] != want {
		t.Errorf("gpu 1 limit=%d want %d", cfg.Power.ManualLimits[1], want)
	}
	if _, ok := cfg.Power.ManualLimits[2]; !ok {
		t.Error("gpu 2 not seeded from hardware")
	}
}

func TestSettingsFanEnabledToggle(t *testing.T) {
	mgr := fake.New(1)
	cfg := &config.Config{
		Server: config.Server{APIKey: "k", WebAuth: config.WebAuth{Username: "u", Password: "p"}},
		Power:  config.Power{Mode: "off"},
		Fan: config.Fan{
			Enabled:               true,
			UpdateIntervalSeconds: 5,
			CriticalTempCelsius:   100,
			Curve: []fancurve.Range{
				{MinTemp: 0, MaxTemp: 100, FanSpeed: 40, Hysteresis: 3},
			},
		},
	}
	m := NewWithConfig(mgr, cfg, "")
	m = send(t, m, key("s"))
	if !m.settingsEnabled {
		t.Fatal("settings should start enabled")
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.settingsFields[m.settingsCursor].kind != "enabled" {
		t.Fatalf("cursor not on enabled: %+v", m.settingsFields[m.settingsCursor])
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.settingsEnabled {
		t.Fatal("toggle did not disable fan control")
	}
	m = send(t, m, key("a"))
	if cfg.Fan.Enabled {
		t.Error("config still has fan control enabled")
	}
	if len(cfg.Fan.Curve) != 1 {
		t.Errorf("curve should be preserved: %+v", cfg.Fan.Curve)
	}
}

func TestSettingsCurveAddDeleteAndAdjust(t *testing.T) {
	mgr := fake.New(1)
	m := NewWithConfig(mgr, &config.Config{
		Power: config.Power{Mode: "off"},
		Fan:   config.Fan{Enabled: true},
	}, "")
	m = send(t, m, key("s"))
	initialFields := len(m.settingsFields)
	m = send(t, m, key("n"))
	if len(m.settingsFields) != initialFields+4 {
		t.Fatalf("add range did not add 4 fields: %d → %d", initialFields, len(m.settingsFields))
	}
	addedRanges := len(m.settingsCurve)
	for i := 0; i < 5; i++ {
		m = send(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if m.settingsFields[m.settingsCursor].kind != "curve" {
		t.Fatalf("cursor not on curve: %+v", m.settingsFields[m.settingsCursor])
	}
	beforeMin := m.settingsCurve[0].MinTemp
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.settingsCurve[0].MinTemp != beforeMin+1 {
		t.Errorf("min not bumped: %d", m.settingsCurve[0].MinTemp)
	}
	m = send(t, m, key("d"))
	if len(m.settingsCurve) != addedRanges-1 {
		t.Errorf("delete failed: %d", len(m.settingsCurve))
	}
}

func TestSettingsScopeCycles(t *testing.T) {
	m := NewWithConfig(fake.New(3), &config.Config{Power: config.Power{Mode: "off"}, Fan: config.Fan{Enabled: false}}, "")
	m = send(t, m, key("s"))
	if m.settingsScope != -1 {
		t.Fatalf("default scope should be all: %d", m.settingsScope)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.settingsScope != 0 {
		t.Fatalf("scope=%d", m.settingsScope)
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if m.settingsScope != 1 {
		t.Fatalf("scope=%d", m.settingsScope)
	}
}

func TestViewRendersTitle(t *testing.T) {
	m := New(fake.New(2))
	out := m.View()
	if !strings.Contains(out, "gputils") {
		t.Fatalf("view missing title: %s", out)
	}
	if strings.Contains(out, "TUI") {
		t.Fatalf("title should not contain 'TUI': %s", out)
	}
	if !strings.Contains(out, "FakeGPU") {
		t.Fatalf("view missing gpu list: %s", out)
	}
}

func TestQuit(t *testing.T) {
	m := New(fake.New(1))
	_, cmd := m.Update(key("q"))
	if cmd == nil {
		t.Fatalf("quit returned nil cmd")
	}
}

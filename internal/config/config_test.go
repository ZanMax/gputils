package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

const validYAML = `
server:
  listen: ":9090"
  api_key: "abc"
  web_auth:
    username: "u"
    password: "p"
  session_secret: "s"
power:
  mode: all
  limit_watts: 250
fan:
  enabled: true
  update_interval_seconds: 3
  critical_temp_celsius: 100
  curve:
    - { min_temp: 0, max_temp: 50, fan_speed: 30, hysteresis: 3 }
    - { min_temp: 50, max_temp: 100, fan_speed: 80, hysteresis: 3 }
`

func writeTmp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadValid(t *testing.T) {
	c, err := Load(writeTmp(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Listen != ":9090" || c.Power.LimitWatts != 250 {
		t.Errorf("unexpected: %+v", c)
	}
}

func TestLoadDefaults(t *testing.T) {
	y := `
server:
  api_key: "k"
  web_auth: { username: u, password: p }
power: { mode: off }
fan: { enabled: false }
`
	c, err := Load(writeTmp(t, y))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Listen != "0.0.0.0:8080" {
		t.Errorf("default listen not applied")
	}
	if c.Fan.UpdateIntervalSeconds != 5 {
		t.Errorf("default interval not applied")
	}
	if c.Fan.CriticalTempCelsius != 105 {
		t.Errorf("default critical not applied")
	}
}

func TestLoadGeneratesSessionSecret(t *testing.T) {
	y := `
server:
  api_key: "k"
  web_auth: { username: u, password: p }
power: { mode: off }
fan: { enabled: false }
`
	path := writeTmp(t, y)
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Server.SessionSecret) < 32 {
		t.Fatalf("session secret not generated: %q", c.Server.SessionSecret)
	}

	other, err := Load(writeTmp(t, y))
	if err != nil {
		t.Fatal(err)
	}
	if other.Server.SessionSecret == c.Server.SessionSecret {
		t.Error("generated session secrets are not unique")
	}

	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Server.SessionSecret != c.Server.SessionSecret {
		t.Error("generated session secret was not persisted")
	}
}

func TestLoadKeepsConfiguredSessionSecret(t *testing.T) {
	c, err := Load(writeTmp(t, validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.SessionSecret != "s" {
		t.Errorf("session secret=%q want s", c.Server.SessionSecret)
	}
}

func TestLoadMissingFileIsNotExist(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "absent.yaml"))
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %v does not wrap fs.ErrNotExist", err)
	}
}

func TestLoadMissingAPIKey(t *testing.T) {
	y := `server: {web_auth: {username: u, password: p}}`
	if _, err := Load(writeTmp(t, y)); err == nil {
		t.Fatal("expected api_key error")
	}
}

func TestLoadInvalidPowerMode(t *testing.T) {
	y := `
server: { api_key: k, web_auth: { username: u, password: p } }
power: { mode: weird }
`
	if _, err := Load(writeTmp(t, y)); err == nil {
		t.Fatal("expected mode error")
	}
}

func TestLoadManualMissingLimits(t *testing.T) {
	y := `
server: { api_key: k, web_auth: { username: u, password: p } }
power: { mode: manual }
`
	if _, err := Load(writeTmp(t, y)); err == nil {
		t.Fatal("expected manual error")
	}
}

func TestSaveRoundtrip(t *testing.T) {
	p := writeTmp(t, validYAML)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	c.Power.LimitWatts = 275
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Power.LimitWatts != 275 {
		t.Errorf("limit not persisted: %d", c2.Power.LimitWatts)
	}
	if len(c2.Fan.Curve) != 2 {
		t.Errorf("curve lost: %d", len(c2.Fan.Curve))
	}
	if c2.Server.APIKey != "abc" {
		t.Errorf("api_key lost: %q", c2.Server.APIKey)
	}
}

func TestValidatePerGPUCurves(t *testing.T) {
	y := `
server: { api_key: k, web_auth: { username: u, password: p }, session_secret: s }
power: { mode: off }
fan:
  enabled: true
  curve:
    - { min_temp: 0, max_temp: 50, fan_speed: 30, hysteresis: 3 }
    - { min_temp: 50, max_temp: 100, fan_speed: 80, hysteresis: 3 }
  curves_per_gpu:
    0:
      - { min_temp: 0, max_temp: 60, fan_speed: 40, hysteresis: 3 }
      - { min_temp: 60, max_temp: 100, fan_speed: 90, hysteresis: 3 }
`
	c, err := Load(writeTmp(t, y))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Fan.CurvesPerGPU[0]) != 2 {
		t.Errorf("per-gpu curve not loaded")
	}
}

func TestValidatePerGPUCurvesGap(t *testing.T) {
	y := `
server: { api_key: k, web_auth: { username: u, password: p } }
power: { mode: off }
fan:
  enabled: true
  curve:
    - { min_temp: 0, max_temp: 50, fan_speed: 30, hysteresis: 3 }
    - { min_temp: 50, max_temp: 100, fan_speed: 80, hysteresis: 3 }
  curves_per_gpu:
    0:
      - { min_temp: 0, max_temp: 40, fan_speed: 40, hysteresis: 3 }
      - { min_temp: 50, max_temp: 100, fan_speed: 90, hysteresis: 3 }
`
	if _, err := Load(writeTmp(t, y)); err == nil {
		t.Fatal("expected per-gpu gap error")
	}
}

func TestLoadFanCurveInvalid(t *testing.T) {
	y := `
server: { api_key: k, web_auth: { username: u, password: p } }
power: { mode: off }
fan:
  enabled: true
  curve:
    - { min_temp: 0, max_temp: 40, fan_speed: 30 }
    - { min_temp: 50, max_temp: 60, fan_speed: 80 }
`
	if _, err := Load(writeTmp(t, y)); err == nil {
		t.Fatal("expected curve gap error")
	}
}

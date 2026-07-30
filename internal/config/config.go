package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/maxzanoga/gputils/internal/fancurve"
	"gopkg.in/yaml.v3"
)

type WebAuth struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type Server struct {
	Listen        string  `yaml:"listen"`
	APIKey        string  `yaml:"api_key"`
	WebAuth       WebAuth `yaml:"web_auth"`
	SessionSecret string  `yaml:"session_secret"`
}

type Power struct {
	Mode         string         `yaml:"mode" json:"mode"`
	LimitWatts   uint32         `yaml:"limit_watts" json:"limit_watts"`
	ManualLimits map[int]uint32 `yaml:"manual_limits" json:"manual_limits,omitempty"`
}

type Fan struct {
	Enabled               bool                     `yaml:"enabled" json:"enabled"`
	UpdateIntervalSeconds int                      `yaml:"update_interval_seconds" json:"update_interval_seconds"`
	CriticalTempCelsius   int                      `yaml:"critical_temp_celsius" json:"critical_temp_celsius"`
	Curve                 []fancurve.Range         `yaml:"curve" json:"curve"`
	CurvesPerGPU          map[int][]fancurve.Range `yaml:"curves_per_gpu,omitempty" json:"curves_per_gpu,omitempty"`
}

type Storage struct {
	Enabled         bool   `yaml:"enabled" json:"enabled"`
	Path            string `yaml:"path" json:"path"`
	IntervalSeconds int    `yaml:"interval_seconds" json:"interval_seconds"`
	RetentionDays   int    `yaml:"retention_days" json:"retention_days"`
}

type Config struct {
	Server  Server  `yaml:"server"`
	Power   Power   `yaml:"power"`
	Fan     Fan     `yaml:"fan"`
	Storage Storage `yaml:"storage"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if err := c.applyDefaults(); err != nil {
		return nil, err
	}
	return &c, nil
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("config: generate session secret: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func (c *Config) applyDefaults() error {
	if c.Server.Listen == "" {
		c.Server.Listen = "0.0.0.0:8080"
	}
	if c.Server.SessionSecret == "" {
		secret, err := randomSecret()
		if err != nil {
			return err
		}
		c.Server.SessionSecret = secret
	}
	if c.Fan.UpdateIntervalSeconds <= 0 {
		c.Fan.UpdateIntervalSeconds = 5
	}
	if c.Fan.CriticalTempCelsius <= 0 {
		c.Fan.CriticalTempCelsius = 105
	}
	if c.Storage.Enabled {
		if c.Storage.Path == "" {
			c.Storage.Path = "gputils.db"
		}
		if c.Storage.IntervalSeconds <= 0 {
			c.Storage.IntervalSeconds = 10
		}
		if c.Storage.RetentionDays <= 0 {
			c.Storage.RetentionDays = 7
		}
	}
	return nil
}

func (c *Config) Validate() error {
	if c.Server.APIKey == "" {
		return fmt.Errorf("config: server.api_key is required")
	}
	if c.Server.WebAuth.Username == "" || c.Server.WebAuth.Password == "" {
		return fmt.Errorf("config: server.web_auth.username and password are required")
	}
	switch c.Power.Mode {
	case "", "off":
	case "all":
		if c.Power.LimitWatts == 0 {
			return fmt.Errorf("config: power.limit_watts required when mode=all")
		}
	case "manual":
		if len(c.Power.ManualLimits) == 0 {
			return fmt.Errorf("config: power.manual_limits required when mode=manual")
		}
	default:
		return fmt.Errorf("config: power.mode %q invalid (all|manual|off)", c.Power.Mode)
	}
	if c.Fan.Enabled {
		if err := fancurve.Validate(c.Fan.Curve); err != nil {
			return fmt.Errorf("config: fan.curve: %w", err)
		}
	}
	for idx, curve := range c.Fan.CurvesPerGPU {
		if err := fancurve.Validate(curve); err != nil {
			return fmt.Errorf("config: fan.curves_per_gpu[%d]: %w", idx, err)
		}
	}
	return nil
}

func Save(path string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("config: marshal: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("config: write tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("config: rename: %w", err)
	}
	return nil
}

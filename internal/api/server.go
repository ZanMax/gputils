package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/controller"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu"
	"github.com/maxzanoga/gputils/internal/host"
	"github.com/maxzanoga/gputils/internal/storage"
)

type Server struct {
	mgr    gpu.Manager
	apiKey string

	ctrl       *controller.Controller
	cfg        *config.Config
	configPath string
	cfgMu      sync.Mutex

	store         *storage.Store
	retentionDays int

	host *host.Sampler
}

func New(mgr gpu.Manager, apiKey string) *Server {
	return &Server{mgr: mgr, apiKey: apiKey}
}

func (s *Server) WithSettings(ctrl *controller.Controller, cfg *config.Config, configPath string) *Server {
	s.ctrl = ctrl
	s.cfg = cfg
	s.configPath = configPath
	return s
}

func (s *Server) WithStorage(store *storage.Store, retentionDays int) *Server {
	s.store = store
	s.retentionDays = retentionDays
	return s
}

func (s *Server) WithHost(h *host.Sampler) *Server {
	s.host = h
	return s
}

func (s *Server) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.Handle("/api/gpus", s.auth(http.HandlerFunc(s.handleGPUs)))
	mux.Handle("/api/gpus/", s.auth(http.HandlerFunc(s.handleGPUByPath)))
	mux.Handle("/api/power", s.auth(http.HandlerFunc(s.handlePower)))
	mux.Handle("/api/settings", s.auth(http.HandlerFunc(s.handleSettings)))
	mux.Handle("/api/settings/fan", s.auth(http.HandlerFunc(s.handleSettingsFan)))
	mux.Handle("/api/settings/power", s.auth(http.HandlerFunc(s.handleSettingsPower)))
	mux.Handle("/api/history", s.auth(http.HandlerFunc(s.handleHistory)))
	mux.Handle("/api/server", s.auth(http.HandlerFunc(s.handleServer)))
}

func (s *Server) HandleHistory(w http.ResponseWriter, r *http.Request) { s.handleHistory(w, r) }
func (s *Server) HandleServer(w http.ResponseWriter, r *http.Request)  { s.handleServer(w, r) }

func (s *Server) handleServer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	if s.host == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server info unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, s.host.Info())
}

const defaultRetentionDays = 7

func (s *Server) maxSinceSeconds() int64 {
	days := s.retentionDays
	if days <= 0 {
		days = defaultRetentionDays
	}
	return int64(days) * 24 * 60 * 60
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "history not enabled"})
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	q := r.URL.Query()
	metric := q.Get("metric")
	if metric == "" {
		metric = "temp_c"
	}
	if !storage.ValidMetric(metric) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid metric"})
		return
	}
	opts := storage.QueryOptions{Metric: metric}
	if v := q.Get("gpu"); v != "" && v != "all" {
		idx, err := strconv.Atoi(v)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad gpu"})
			return
		}
		opts.GPU = &idx
	}
	if v := q.Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad since"})
			return
		}
		if max := s.maxSinceSeconds(); n > max {
			n = max
		}
		opts.To = time.Now().Unix()
		opts.From = opts.To - n
	}
	if v := q.Get("step"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad step"})
			return
		}
		opts.Step = n
	}
	res, err := s.store.Query(r.Context(), opts)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func secretsEqual(a, b string) bool {
	ah := sha256.Sum256([]byte(a))
	bh := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ah[:], bh[:]) == 1
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !secretsEqual(r.Header.Get("X-API-Key"), s.apiKey) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid api key"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "gpus": s.mgr.Count()})
}

func (s *Server) handleGPUs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	snaps, err := s.mgr.SnapshotAll()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, snaps)
}

func (s *Server) handleGPUByPath(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/gpus/")
	parts := strings.Split(rest, "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	idx, err := strconv.Atoi(parts[0])
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad index"})
		return
	}
	if idx < 0 || idx >= s.mgr.Count() {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "gpu not found"})
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
			return
		}
		snap, err := s.mgr.Snapshot(idx)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, snap)
		return
	}
	switch parts[1] {
	case "stats":
		snap, err := s.mgr.Snapshot(idx)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, snap.Stats)
	case "power":
		s.handleGPUPower(w, r, idx)
	case "fan":
		s.handleGPUFan(w, r, idx)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

type powerReq struct {
	LimitWatts uint32 `json:"limit_watts"`
}

func (s *Server) handleGPUPower(w http.ResponseWriter, r *http.Request, idx int) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	var req powerReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	info, err := s.mgr.SetPowerLimit(idx, req.LimitWatts)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

type fanReq struct {
	SpeedPercent *int `json:"speed_percent,omitempty"`
	Auto         bool `json:"auto,omitempty"`
	FanIndex     int  `json:"fan_index"`
}

func (s *Server) handleGPUFan(w http.ResponseWriter, r *http.Request, idx int) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	var req fanReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	snap, err := s.mgr.Snapshot(idx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	targets := []int{req.FanIndex}
	if req.FanIndex < 0 {
		targets = nil
		for _, f := range snap.Fans {
			targets = append(targets, f.Index)
		}
	}
	switch {
	case req.Auto:
		err = gpu.ApplyFanAutoToFans(s.mgr, idx, targets)
	case req.SpeedPercent != nil:
		if *req.SpeedPercent < 0 || *req.SpeedPercent > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "speed_percent must be 0..100"})
			return
		}
		err = gpu.ApplyFanSpeedsToFans(s.mgr, idx, targets, *req.SpeedPercent)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "speed_percent or auto required"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	out, _ := s.mgr.Snapshot(idx)
	writeJSON(w, http.StatusOK, out)
}

type fanRangeDTO struct {
	MinTemperature int `json:"min_temperature"`
	MaxTemperature int `json:"max_temperature"`
	FanSpeed       int `json:"fan_speed"`
	Hysteresis     int `json:"hysteresis"`
}

type settingsFanReq struct {
	GPU               *int          `json:"gpu"`
	Enabled           *bool         `json:"enabled,omitempty"`
	TimeToUpdate      *int          `json:"time_to_update,omitempty"`
	CriticalTemp      *int          `json:"critical_temp,omitempty"`
	TemperatureRanges []fanRangeDTO `json:"temperature_ranges"`
}

type settingsPowerReq struct {
	GPU        *int   `json:"gpu"`
	LimitWatts uint32 `json:"limit_watts"`
}

type settingsResponse struct {
	Fan   config.Fan   `json:"fan"`
	Power config.Power `json:"power"`
}

func (s *Server) settingsReady() bool {
	return s.ctrl != nil && s.cfg != nil && s.configPath != ""
}

func dtoToRanges(dto []fanRangeDTO) []fancurve.Range {
	out := make([]fancurve.Range, len(dto))
	for i, r := range dto {
		out[i] = fancurve.Range{
			MinTemp:    r.MinTemperature,
			MaxTemp:    r.MaxTemperature,
			FanSpeed:   r.FanSpeed,
			Hysteresis: r.Hysteresis,
		}
	}
	return out
}

func (s *Server) HandleSettingsGet(w http.ResponseWriter, r *http.Request) {
	s.handleSettings(w, r)
}
func (s *Server) HandleSettingsFan(w http.ResponseWriter, r *http.Request) {
	s.handleSettingsFan(w, r)
}
func (s *Server) HandleSettingsPower(w http.ResponseWriter, r *http.Request) {
	s.handleSettingsPower(w, r)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if !s.settingsReady() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "settings unavailable"})
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	writeJSON(w, http.StatusOK, settingsResponse{Fan: s.cfg.Fan, Power: s.cfg.Power})
}

func (s *Server) handleSettingsFan(w http.ResponseWriter, r *http.Request) {
	if !s.settingsReady() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "settings unavailable"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	var req settingsFanReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ranges := dtoToRanges(req.TemperatureRanges)
	curveProvided := len(ranges) > 0
	if curveProvided {
		if err := fancurve.Validate(ranges); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	} else if req.Enabled == nil || *req.Enabled {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": fancurve.ErrEmpty.Error()})
		return
	}

	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	snapshot := *s.cfg
	snapshot.Fan = s.cfg.Fan
	if snapshot.Fan.CurvesPerGPU != nil {
		cp := make(map[int][]fancurve.Range, len(snapshot.Fan.CurvesPerGPU))
		for k, v := range snapshot.Fan.CurvesPerGPU {
			cp[k] = append([]fancurve.Range(nil), v...)
		}
		snapshot.Fan.CurvesPerGPU = cp
	}

	if req.Enabled != nil {
		s.cfg.Fan.Enabled = *req.Enabled
	} else {
		s.cfg.Fan.Enabled = true
	}
	if req.TimeToUpdate != nil && *req.TimeToUpdate > 0 {
		s.cfg.Fan.UpdateIntervalSeconds = *req.TimeToUpdate
	}
	if req.CriticalTemp != nil && *req.CriticalTemp > 0 {
		s.cfg.Fan.CriticalTempCelsius = *req.CriticalTemp
	}
	if curveProvided {
		if req.GPU == nil {
			s.cfg.Fan.Curve = ranges
			s.cfg.Fan.CurvesPerGPU = nil
		} else {
			idx := *req.GPU
			if idx < 0 || idx >= s.mgr.Count() {
				s.cfg.Fan = snapshot.Fan
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad gpu index"})
				return
			}
			if s.cfg.Fan.CurvesPerGPU == nil {
				s.cfg.Fan.CurvesPerGPU = map[int][]fancurve.Range{}
			}
			s.cfg.Fan.CurvesPerGPU[idx] = ranges
		}
	}

	if err := s.cfg.Validate(); err != nil {
		s.cfg.Fan = snapshot.Fan
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.Save(s.configPath, s.cfg); err != nil {
		s.cfg.Fan = snapshot.Fan
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.ctrl.UpdateFan(s.cfg)
	writeJSON(w, http.StatusOK, settingsResponse{Fan: s.cfg.Fan, Power: s.cfg.Power})
}

func (s *Server) handleSettingsPower(w http.ResponseWriter, r *http.Request) {
	if !s.settingsReady() {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "settings unavailable"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	var req settingsPowerReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if req.LimitWatts == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "limit_watts must be greater than zero"})
		return
	}

	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	snapshot := copyPower(s.cfg.Power)

	count := s.mgr.Count()
	limits := map[int]uint32{}
	if req.GPU == nil {
		for i := 0; i < count; i++ {
			limits[i] = req.LimitWatts
		}
		s.cfg.Power.Mode = "all"
		s.cfg.Power.LimitWatts = req.LimitWatts
		s.cfg.Power.ManualLimits = nil
	} else {
		idx := *req.GPU
		if idx < 0 || idx >= count {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad gpu index"})
			return
		}
		if err := controller.SeedManualLimits(s.cfg, s.mgr); err != nil {
			s.cfg.Power = snapshot
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		s.cfg.Power.ManualLimits[idx] = req.LimitWatts
		limits[idx] = req.LimitWatts
	}

	if err := s.cfg.Validate(); err != nil {
		s.cfg.Power = snapshot
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	prior, err := readPowerLimits(s.mgr, limits)
	if err != nil {
		s.cfg.Power = snapshot
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := gpu.ApplyPowerLimits(s.mgr, limits); err != nil {
		s.cfg.Power = snapshot
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := config.Save(s.configPath, s.cfg); err != nil {
		msg := err.Error()
		if rerr := gpu.ApplyPowerLimits(s.mgr, prior); rerr != nil {
			msg += "; hardware rollback failed: " + rerr.Error()
		}
		s.cfg.Power = snapshot
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": msg})
		return
	}
	writeJSON(w, http.StatusOK, settingsResponse{Fan: s.cfg.Fan, Power: s.cfg.Power})
}

func copyPower(p config.Power) config.Power {
	out := p
	if p.ManualLimits != nil {
		cp := make(map[int]uint32, len(p.ManualLimits))
		for k, v := range p.ManualLimits {
			cp[k] = v
		}
		out.ManualLimits = cp
	}
	return out
}

func readPowerLimits(mgr gpu.Manager, want map[int]uint32) (map[int]uint32, error) {
	out := make(map[int]uint32, len(want))
	for i := range want {
		snap, err := mgr.Snapshot(i)
		if err != nil {
			return nil, err
		}
		out[i] = snap.Power.LimitW
	}
	return out, nil
}

type powerBulkReq struct {
	Mode         string         `json:"mode"`
	LimitWatts   uint32         `json:"limit_watts"`
	ManualLimits map[int]uint32 `json:"manual_limits"`
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	var req powerBulkReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	count := s.mgr.Count()
	limits := map[int]uint32{}
	switch req.Mode {
	case "all":
		if req.LimitWatts == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "limit_watts must be greater than zero"})
			return
		}
		for i := 0; i < count; i++ {
			limits[i] = req.LimitWatts
		}
	case "manual":
		for i, watts := range req.ManualLimits {
			if i < 0 || i >= count {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad index"})
				return
			}
			limits[i] = watts
		}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mode must be all|manual"})
		return
	}
	if err := gpu.ApplyPowerLimits(s.mgr, limits); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	snaps, _ := s.mgr.SnapshotAll()
	writeJSON(w, http.StatusOK, snaps)
}

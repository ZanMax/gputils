package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/maxzanoga/gputils/internal/config"
	"github.com/maxzanoga/gputils/internal/controller"
	"github.com/maxzanoga/gputils/internal/fancurve"
	"github.com/maxzanoga/gputils/internal/gpu"
)

type tickMsg time.Time

type screen int

const (
	screenList screen = iota
	screenDetail
	screenSettings
)

type detailField int

const (
	detailPower detailField = iota
	detailFan
)

type settingsField struct {
	label   string
	kind    string
	rangeIx int
	colIx   int
}

type Model struct {
	mgr        gpu.Manager
	cfg        *config.Config
	configPath string

	snaps    []gpu.Snapshot
	screen   screen
	selected int
	status   string
	err      string
	width    int
	height   int

	detailFocus detailField

	settingsScope    int
	settingsCurve    []fancurve.Range
	settingsEnabled  bool
	settingsInterval int
	settingsCritical int
	settingsPower    int
	settingsFields   []settingsField
	settingsCursor   int
}

func New(mgr gpu.Manager) Model {
	return NewWithConfig(mgr, nil, "")
}

func NewWithConfig(mgr gpu.Manager, cfg *config.Config, configPath string) Model {
	m := Model{
		mgr:           mgr,
		cfg:           cfg,
		configPath:    configPath,
		settingsScope: -1,
	}
	m.refresh()
	return m
}

func Run(mgr gpu.Manager, cfg *config.Config, configPath string) error {
	_, err := tea.NewProgram(NewWithConfig(mgr, cfg, configPath), tea.WithAltScreen()).Run()
	return err
}

func (m *Model) refresh() {
	snaps, err := m.mgr.SnapshotAll()
	if err != nil {
		m.err = err.Error()
		return
	}
	m.snaps = snaps
	m.err = ""
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m Model) Init() tea.Cmd { return tick() }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.refresh()
		return m, tick()
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.screen {
	case screenList:
		return m.handleListKey(msg)
	case screenDetail:
		return m.handleDetailKey(msg)
	case screenSettings:
		return m.handleSettingsKey(msg)
	}
	return m, nil
}

func (m Model) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		if m.selected > 0 {
			m.selected--
		}
	case "down", "j":
		if m.selected < len(m.snaps)-1 {
			m.selected++
		}
	case "enter":
		if len(m.snaps) > 0 {
			m.screen = screenDetail
			m.detailFocus = detailPower
			m.status = ""
			m.err = ""
		}
	case "s":
		m.openSettings()
	}
	return m, nil
}

func (m Model) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "backspace":
		m.screen = screenList
		m.status = ""
		m.err = ""
		return m, nil
	case "up", "k":
		if m.detailFocus > 0 {
			m.detailFocus--
		}
	case "down", "j", "tab":
		if m.detailFocus < detailFan {
			m.detailFocus++
		}
	case "left", "h":
		m.detailAdjust(-1, false)
	case "right", "l":
		m.detailAdjust(+1, false)
	case "-", "_":
		m.detailAdjust(-1, true)
	case "+", "=":
		m.detailAdjust(+1, true)
	case "f":
		if m.detailFocus == detailFan {
			m.detailFanAuto()
		}
	}
	return m, nil
}

func (m *Model) detailAdjust(sign int, big bool) {
	if m.selected < 0 || m.selected >= len(m.snaps) {
		return
	}
	idx := m.selected
	s := m.snaps[idx]
	switch m.detailFocus {
	case detailPower:
		step := 5
		if big {
			step = 25
		}
		newW := int(s.Power.LimitW) + sign*step
		if newW < int(s.Power.MinLimitW) {
			newW = int(s.Power.MinLimitW)
		}
		if s.Power.MaxLimitW > 0 && newW > int(s.Power.MaxLimitW) {
			newW = int(s.Power.MaxLimitW)
		}
		if _, err := m.mgr.SetPowerLimit(idx, uint32(newW)); err != nil {
			m.err = err.Error()
			return
		}
		m.status = fmt.Sprintf("gpu %d power → %dW", idx, newW)
	case detailFan:
		step := 5
		if big {
			step = 10
		}
		for _, f := range s.Fans {
			newS := f.SpeedPct + sign*step
			if newS < 0 {
				newS = 0
			}
			if newS > 100 {
				newS = 100
			}
			if err := m.mgr.SetFanSpeed(idx, f.Index, newS); err != nil {
				m.err = err.Error()
				return
			}
		}
		m.status = fmt.Sprintf("gpu %d fan %+d%%", idx, sign*step)
	}
	m.refresh()
}

func (m *Model) detailFanAuto() {
	idx := m.selected
	if idx < 0 || idx >= len(m.snaps) {
		return
	}
	for _, f := range m.snaps[idx].Fans {
		if err := m.mgr.SetFanAuto(idx, f.Index); err != nil {
			m.err = err.Error()
			return
		}
	}
	m.status = fmt.Sprintf("gpu %d fan → auto", idx)
	m.refresh()
}

func (m *Model) openSettings() {
	m.screen = screenSettings
	m.status = ""
	m.err = ""
	m.settingsScope = -1
	m.settingsCursor = 0
	m.loadSettingsFromConfig()
	m.rebuildSettingsFields()
}

func (m *Model) loadSettingsFromConfig() {
	defaultCurve := []fancurve.Range{
		{MinTemp: 0, MaxTemp: 40, FanSpeed: 30, Hysteresis: 3},
		{MinTemp: 40, MaxTemp: 60, FanSpeed: 50, Hysteresis: 3},
		{MinTemp: 60, MaxTemp: 80, FanSpeed: 70, Hysteresis: 3},
		{MinTemp: 80, MaxTemp: 100, FanSpeed: 100, Hysteresis: 3},
	}
	m.settingsInterval = 5
	m.settingsCritical = 100
	m.settingsCurve = append([]fancurve.Range(nil), defaultCurve...)
	m.settingsPower = 0
	m.settingsEnabled = true

	if m.cfg != nil {
		m.settingsEnabled = m.cfg.Fan.Enabled
		if m.cfg.Fan.UpdateIntervalSeconds > 0 {
			m.settingsInterval = m.cfg.Fan.UpdateIntervalSeconds
		}
		if m.cfg.Fan.CriticalTempCelsius > 0 {
			m.settingsCritical = m.cfg.Fan.CriticalTempCelsius
		}
		if m.settingsScope == -1 {
			if len(m.cfg.Fan.Curve) > 0 {
				m.settingsCurve = append([]fancurve.Range(nil), m.cfg.Fan.Curve...)
			}
			if m.cfg.Power.Mode == "all" && m.cfg.Power.LimitWatts > 0 {
				m.settingsPower = int(m.cfg.Power.LimitWatts)
			}
		} else {
			if c, ok := m.cfg.Fan.CurvesPerGPU[m.settingsScope]; ok && len(c) > 0 {
				m.settingsCurve = append([]fancurve.Range(nil), c...)
			} else if len(m.cfg.Fan.Curve) > 0 {
				m.settingsCurve = append([]fancurve.Range(nil), m.cfg.Fan.Curve...)
			}
			if w, ok := m.cfg.Power.ManualLimits[m.settingsScope]; ok {
				m.settingsPower = int(w)
			}
		}
	}
	if m.settingsPower == 0 {
		if m.settingsScope >= 0 && m.settingsScope < len(m.snaps) {
			m.settingsPower = int(m.snaps[m.settingsScope].Power.LimitW)
		} else if len(m.snaps) > 0 {
			m.settingsPower = int(m.snaps[0].Power.LimitW)
		}
	}
}

func (m *Model) rebuildSettingsFields() {
	fields := []settingsField{
		{label: "scope", kind: "scope"},
		{label: "fan control", kind: "enabled"},
		{label: "power limit (W)", kind: "power"},
		{label: "update interval (s)", kind: "interval"},
		{label: "critical temp (°C)", kind: "critical"},
	}
	for i := range m.settingsCurve {
		fields = append(fields,
			settingsField{label: "min", kind: "curve", rangeIx: i, colIx: 0},
			settingsField{label: "max", kind: "curve", rangeIx: i, colIx: 1},
			settingsField{label: "speed", kind: "curve", rangeIx: i, colIx: 2},
			settingsField{label: "hyst", kind: "curve", rangeIx: i, colIx: 3},
		)
	}
	m.settingsFields = fields
	if m.settingsCursor >= len(fields) {
		m.settingsCursor = len(fields) - 1
	}
	if m.settingsCursor < 0 {
		m.settingsCursor = 0
	}
}

func (m Model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.screen = screenList
		return m, nil
	case "up", "k":
		if m.settingsCursor > 0 {
			m.settingsCursor--
		}
	case "down", "j":
		if m.settingsCursor < len(m.settingsFields)-1 {
			m.settingsCursor++
		}
	case "left", "h":
		m.settingsAdjust(-1, false)
	case "right", "l":
		m.settingsAdjust(+1, false)
	case "-", "_":
		m.settingsAdjust(-1, true)
	case "+", "=":
		m.settingsAdjust(+1, true)
	case "n":
		m.settingsAddRange()
	case "d":
		m.settingsDeleteRange()
	case "a", "enter":
		m.settingsApply()
	}
	return m, nil
}

func (m *Model) settingsAdjust(sign int, big bool) {
	if len(m.settingsFields) == 0 {
		return
	}
	f := m.settingsFields[m.settingsCursor]
	switch f.kind {
	case "scope":
		next := m.settingsScope + sign
		max := len(m.snaps) - 1
		if next < -1 {
			next = max
		}
		if next > max {
			next = -1
		}
		m.settingsScope = next
		m.loadSettingsFromConfig()
		m.rebuildSettingsFields()
	case "enabled":
		m.settingsEnabled = !m.settingsEnabled
	case "power":
		step := 5
		if big {
			step = 25
		}
		m.settingsPower += sign * step
		if m.settingsPower < 0 {
			m.settingsPower = 0
		}
	case "interval":
		m.settingsInterval += sign
		if m.settingsInterval < 1 {
			m.settingsInterval = 1
		}
	case "critical":
		step := 1
		if big {
			step = 5
		}
		m.settingsCritical += sign * step
		if m.settingsCritical < 50 {
			m.settingsCritical = 50
		}
		if m.settingsCritical > 120 {
			m.settingsCritical = 120
		}
	case "curve":
		if f.rangeIx < 0 || f.rangeIx >= len(m.settingsCurve) {
			return
		}
		r := &m.settingsCurve[f.rangeIx]
		step := 1
		if big {
			step = 5
		}
		switch f.colIx {
		case 0:
			r.MinTemp += sign * step
		case 1:
			r.MaxTemp += sign * step
		case 2:
			r.FanSpeed += sign * step
			if r.FanSpeed < 0 {
				r.FanSpeed = 0
			}
			if r.FanSpeed > 100 {
				r.FanSpeed = 100
			}
		case 3:
			r.Hysteresis += sign * step
			if r.Hysteresis < 0 {
				r.Hysteresis = 0
			}
		}
	}
}

func (m *Model) settingsAddRange() {
	last := fancurve.Range{MinTemp: 0, MaxTemp: 20, FanSpeed: 100, Hysteresis: 3}
	if n := len(m.settingsCurve); n > 0 {
		prev := m.settingsCurve[n-1]
		last = fancurve.Range{MinTemp: prev.MaxTemp, MaxTemp: prev.MaxTemp + 20, FanSpeed: 100, Hysteresis: 3}
	}
	m.settingsCurve = append(m.settingsCurve, last)
	m.rebuildSettingsFields()
}

func (m *Model) settingsDeleteRange() {
	if len(m.settingsFields) == 0 || len(m.settingsCurve) == 0 {
		return
	}
	f := m.settingsFields[m.settingsCursor]
	if f.kind != "curve" {
		return
	}
	i := f.rangeIx
	if i < 0 || i >= len(m.settingsCurve) {
		return
	}
	m.settingsCurve = append(m.settingsCurve[:i], m.settingsCurve[i+1:]...)
	m.rebuildSettingsFields()
}

func (m *Model) settingsApply() {
	if err := fancurve.Validate(m.settingsCurve); err != nil {
		m.err = err.Error()
		return
	}
	if m.settingsPower > 0 {
		count := m.mgr.Count()
		limits := map[int]uint32{}
		if m.settingsScope == -1 {
			for i := 0; i < count; i++ {
				limits[i] = uint32(m.settingsPower)
			}
		} else if m.settingsScope >= 0 && m.settingsScope < count {
			limits[m.settingsScope] = uint32(m.settingsPower)
		}
		if err := gpu.ApplyPowerLimits(m.mgr, limits); err != nil {
			m.err = err.Error()
			return
		}
	}
	if m.cfg != nil {
		m.cfg.Fan.Enabled = m.settingsEnabled
		if m.settingsInterval > 0 {
			m.cfg.Fan.UpdateIntervalSeconds = m.settingsInterval
		}
		if m.settingsCritical > 0 {
			m.cfg.Fan.CriticalTempCelsius = m.settingsCritical
		}
		if m.settingsScope == -1 {
			m.cfg.Fan.Curve = append([]fancurve.Range(nil), m.settingsCurve...)
			m.cfg.Fan.CurvesPerGPU = nil
			if m.settingsPower > 0 {
				m.cfg.Power.Mode = "all"
				m.cfg.Power.LimitWatts = uint32(m.settingsPower)
				m.cfg.Power.ManualLimits = nil
			}
		} else {
			if m.cfg.Fan.CurvesPerGPU == nil {
				m.cfg.Fan.CurvesPerGPU = map[int][]fancurve.Range{}
			}
			m.cfg.Fan.CurvesPerGPU[m.settingsScope] = append([]fancurve.Range(nil), m.settingsCurve...)
			if m.settingsPower > 0 {
				if err := controller.SeedManualLimits(m.cfg, m.mgr); err != nil {
					m.err = err.Error()
					return
				}
				m.cfg.Power.ManualLimits[m.settingsScope] = uint32(m.settingsPower)
			}
		}
		if m.configPath != "" {
			if err := config.Save(m.configPath, m.cfg); err != nil {
				m.err = err.Error()
				return
			}
			m.status = "saved to " + m.configPath
		} else {
			m.status = "saved (in-memory)"
		}
	} else {
		m.status = "applied (no config)"
	}
	m.refresh()
}

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	subStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	rowSelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("14"))
	tempWarn    = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	tempCrit    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	tempOk      = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	focusStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("14"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	labelStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("12"))
)

func tempStyled(t int) string {
	s := fmt.Sprintf("%d°C", t)
	switch {
	case t >= 85:
		return tempCrit.Render(s)
	case t >= 70:
		return tempWarn.Render(s)
	default:
		return tempOk.Render(s)
	}
}

func (m Model) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("gputils"))
	b.WriteString("  ")
	b.WriteString(subStyle.Render(fmt.Sprintf("· %d devices", len(m.snaps))))
	b.WriteString("\n\n")

	switch m.screen {
	case screenList:
		b.WriteString(m.viewList())
	case screenDetail:
		b.WriteString(m.viewDetail())
	case screenSettings:
		b.WriteString(m.viewSettings())
	}

	b.WriteString("\n")
	if m.err != "" {
		b.WriteString(errStyle.Render("error: " + m.err))
		b.WriteString("\n")
	} else if m.status != "" {
		b.WriteString(okStyle.Render(m.status))
		b.WriteString("\n")
	}
	b.WriteString("\n")
	b.WriteString(dimStyle.Render(m.helpLine()))
	b.WriteString("\n")
	return b.String()
}

func (m Model) helpLine() string {
	switch m.screen {
	case screenList:
		return "↑/↓ select  enter open  s settings  q quit"
	case screenDetail:
		return "↑/↓ field  ←/→ adjust  +/- big step  f auto (fan)  esc back"
	case screenSettings:
		return "↑/↓ field  ←/→ adjust  +/- big  n add range  d del range  a apply  esc back"
	}
	return ""
}

func (m Model) viewList() string {
	var b strings.Builder
	header := fmt.Sprintf("  %-3s %-22s %-7s %-14s %-7s %-13s %s",
		"#", "Name", "Util", "Mem", "Temp", "Power", "Fans")
	b.WriteString(labelStyle.Render(header))
	b.WriteString("\n")
	b.WriteString(dimStyle.Render(strings.Repeat("─", 88)))
	b.WriteString("\n")
	for i, s := range m.snaps {
		fans := ""
		for j, f := range s.Fans {
			if j > 0 {
				fans += ","
			}
			fans += fmt.Sprintf("%d%%", f.SpeedPct)
		}
		marker := "  "
		if i == m.selected {
			marker = "▸ "
		}
		row := fmt.Sprintf("%s%-3d %-22s %-7s %-14s %-7s %-13s %s",
			marker,
			s.Index,
			truncate(s.Name, 22),
			fmt.Sprintf("%d%%", s.Stats.UtilGPUPct),
			fmt.Sprintf("%d/%dMB", s.Stats.MemUsedMB, s.Stats.MemTotalMB),
			tempStyled(s.Stats.TempC),
			fmt.Sprintf("%d/%dW", s.Power.UsageW, s.Power.LimitW),
			fans,
		)
		if i == m.selected {
			b.WriteString(rowSelStyle.Render(row))
		} else {
			b.WriteString(row)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func (m Model) viewDetail() string {
	if m.selected < 0 || m.selected >= len(m.snaps) {
		return dimStyle.Render("no gpu selected")
	}
	s := m.snaps[m.selected]
	var b strings.Builder
	b.WriteString(labelStyle.Render(fmt.Sprintf("GPU %02d  %s", s.Index, s.Name)))
	b.WriteString("\n")
	b.WriteString(dimStyle.Render(s.UUID))
	b.WriteString("\n\n")

	b.WriteString(fmt.Sprintf("  Util       %d%%\n", s.Stats.UtilGPUPct))
	b.WriteString(fmt.Sprintf("  Memory     %d / %d MB\n", s.Stats.MemUsedMB, s.Stats.MemTotalMB))
	b.WriteString(fmt.Sprintf("  Temp       %s\n", tempStyled(s.Stats.TempC)))
	b.WriteString(fmt.Sprintf("  Draw       %d W\n", s.Power.UsageW))
	b.WriteString("\n")

	powerLine := fmt.Sprintf("POWER LIMIT   %s",
		bar(int(s.Power.LimitW), int(s.Power.MinLimitW), int(s.Power.MaxLimitW), 30))
	powerLine += fmt.Sprintf("  %d W  (%d–%d)", s.Power.LimitW, s.Power.MinLimitW, s.Power.MaxLimitW)
	if m.detailFocus == detailPower {
		b.WriteString(focusStyle.Render("▸ " + powerLine))
	} else {
		b.WriteString("  " + powerLine)
	}
	b.WriteString("\n")

	fanPct := 0
	if len(s.Fans) > 0 {
		fanPct = s.Fans[0].SpeedPct
	}
	fanLine := fmt.Sprintf("FAN SPEED     %s  %d%%", bar(fanPct, 0, 100, 30), fanPct)
	if m.detailFocus == detailFan {
		b.WriteString(focusStyle.Render("▸ " + fanLine))
	} else {
		b.WriteString("  " + fanLine)
	}
	b.WriteString("\n")
	return b.String()
}

func bar(value, min, max, width int) string {
	if max <= min {
		return strings.Repeat("·", width)
	}
	pct := float64(value-min) / float64(max-min)
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}
	filled := int(pct * float64(width))
	return "[" + strings.Repeat("█", filled) + strings.Repeat("·", width-filled) + "]"
}

func (m Model) viewSettings() string {
	var b strings.Builder
	b.WriteString(labelStyle.Render("SETTINGS"))
	b.WriteString("\n")
	b.WriteString(dimStyle.Render("edit fan curve & power limits — applies to selected scope"))
	b.WriteString("\n\n")
	for i, f := range m.settingsFields {
		focused := i == m.settingsCursor
		var line string
		switch f.kind {
		case "scope":
			scope := "ALL GPUs"
			if m.settingsScope >= 0 {
				scope = fmt.Sprintf("GPU %02d", m.settingsScope)
			}
			line = fmt.Sprintf("  scope                  ◂ %-12s ▸", scope)
		case "enabled":
			state := "OFF"
			if m.settingsEnabled {
				state = "ON"
			}
			line = fmt.Sprintf("  fan control            ◂ %-12s ▸", state)
		case "power":
			line = fmt.Sprintf("  power limit            %d W", m.settingsPower)
		case "interval":
			line = fmt.Sprintf("  update interval        %d s", m.settingsInterval)
		case "critical":
			line = fmt.Sprintf("  critical temp          %d °C", m.settingsCritical)
		case "curve":
			r := m.settingsCurve[f.rangeIx]
			values := []string{
				fmt.Sprintf("min %3d", r.MinTemp),
				fmt.Sprintf("max %3d", r.MaxTemp),
				fmt.Sprintf("speed %3d%%", r.FanSpeed),
				fmt.Sprintf("hyst %2d", r.Hysteresis),
			}
			marker := " "
			if f.colIx == 0 {
				marker = "▸"
			}
			line = fmt.Sprintf("  %s curve[%d]  %s  %s  %s  %s",
				marker, f.rangeIx, values[0], values[1], values[2], values[3])
			if f.colIx > 0 {
				line = fmt.Sprintf("            ↳ %s", values[f.colIx])
			}
		}
		if focused {
			b.WriteString(focusStyle.Render(line))
		} else {
			b.WriteString(line)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

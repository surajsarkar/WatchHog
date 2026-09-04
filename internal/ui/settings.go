package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"watchtower/internal/models"
)

type configReceivedMsg struct {
	config models.Config
	err    error
}

type configSavedMsg struct {
	err error
}

type clearStatusMsg struct{}

func clearStatusCmd() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(3 * time.Second)
		return clearStatusMsg{}
	}
}

func fetchConfigCmd(apiPort int) tea.Cmd {
	return func() tea.Msg {
		client := http.Client{Timeout: 2 * time.Second}
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/config", apiPort))
		if err != nil {
			return configReceivedMsg{err: err}
		}
		defer resp.Body.Close()

		var config models.Config
		if err := json.NewDecoder(resp.Body).Decode(&config); err != nil {
			return configReceivedMsg{err: err}
		}
		return configReceivedMsg{config: config}
	}
}

func saveConfig(apiPort int, config models.Config) tea.Cmd {
	return func() tea.Msg {
		data, _ := json.Marshal(config)
		resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/config", apiPort), "application/json", bytes.NewBuffer(data))
		if err != nil {
			return configSavedMsg{err: err}
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return configSavedMsg{err: fmt.Errorf("bad status: %d", resp.StatusCode)}
		}
		return configSavedMsg{err: nil}
	}
}

type SettingsModel struct {
	inputs                []textinput.Model
	profilingEnabled      bool
	socketTrackingEnabled bool
	ignoreIdle            bool
	slackEnabled          bool
	emailEnabled          bool
	focusIndex            int
	config                *models.Config
	status                string
	width                 int
	height                int
	apiPort               int
}

func NewSettingsModel(apiPort int) SettingsModel {
	m := SettingsModel{
		inputs:                make([]textinput.Model, 17),
		focusIndex:            0,
		profilingEnabled:      false,
		socketTrackingEnabled: false,
		ignoreIdle:            true,
		slackEnabled:          false,
		emailEnabled:          false,
		apiPort:               apiPort,
	}

	var t textinput.Model
	for i := range m.inputs {
		t = textinput.New()
		t.Cursor.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
		t.CharLimit = 200
		t.Width = 60

		switch i {
		case 0:
			t.Prompt = " CPU THRESHOLD %: "
			t.Placeholder = "80.0"
		case 1:
			t.Prompt = " MEMORY THRESHOLD %: "
			t.Placeholder = "90.0"
		case 2:
			t.Prompt = " LOG CPU THRESHOLD %: "
			t.Placeholder = "40.0"
		case 3:
			t.Prompt = " LOG MEMORY THRESHOLD %: "
			t.Placeholder = "50.0"
		case 4:
			t.Prompt = " TOP K PROCESSES: "
			t.Placeholder = "5"
		case 5:
			t.Prompt = " POLLING INTERVAL (S): "
			t.Placeholder = "2.0"
		case 6:
			t.Prompt = " DISK THRESHOLD %: "
			t.Placeholder = "90.0"
		case 7:
			t.Prompt = " DISKS TO MONITOR (CSV): "
			t.Placeholder = "/,/mnt/data"
		case 8:
			t.Prompt = " LOG RETENTION (DAYS): "
			t.Placeholder = "7"
		case 9:
			t.Prompt = " ALERT COOLDOWN (MINS): "
			t.Placeholder = "120"
		case 10:
			t.Prompt = " WEBHOOK URL: "
			t.Placeholder = "https://hooks.slack.com/..."
		case 11:
			t.Prompt = " SMTP SERVER: "
			t.Placeholder = "127.0.0.1"
		case 12:
			t.Prompt = " SMTP PORT: "
			t.Placeholder = "1025"
		case 13:
			t.Prompt = " SMTP USERNAME: "
			t.Placeholder = "user"
		case 14:
			t.Prompt = " SMTP PASSWORD: "
			t.Placeholder = "pass"
			t.EchoMode = textinput.EchoPassword
			t.EchoCharacter = '*'
		case 15:
			t.Prompt = " FROM ADDRESS: "
			t.Placeholder = "watchhog@localhost"
		case 16:
			t.Prompt = " TO ADDRESSES (CSV): "
			t.Placeholder = "dev@company.com"
		}

		m.inputs[i] = t
	}

	return m
}

func (m SettingsModel) Init() tea.Cmd {
	return fetchConfigCmd(m.apiPort)
}

func (m SettingsModel) Update(msg tea.Msg) (SettingsModel, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		inputWidth := msg.Width - 28
		if inputWidth < 10 {
			inputWidth = 10
		}
		if inputWidth > 60 {
			inputWidth = 60
		}
		for i := range m.inputs {
			m.inputs[i].Width = inputWidth
		}
		return m, nil

	case configReceivedMsg:
		if msg.err == nil {
			m.config = &msg.config
			m.inputs[0].SetValue(fmt.Sprintf("%.1f", m.config.CPUThresholdPercentage))
			m.inputs[1].SetValue(fmt.Sprintf("%.1f", m.config.MemoryThresholdPercentage))
			m.inputs[2].SetValue(fmt.Sprintf("%.1f", m.config.LogCPUThresholdPercentage))
			m.inputs[3].SetValue(fmt.Sprintf("%.1f", m.config.LogMemoryThresholdPercentage))
			m.inputs[4].SetValue(fmt.Sprintf("%d", m.config.TopK))
			m.inputs[5].SetValue(fmt.Sprintf("%.1f", m.config.PollInterval.Seconds()))
			m.inputs[6].SetValue(fmt.Sprintf("%.1f", m.config.DiskThresholdPercentage))
			m.inputs[7].SetValue(strings.Join(m.config.DisksToMonitor, ","))
			m.inputs[8].SetValue(fmt.Sprintf("%d", m.config.LogRetentionDays))
			m.inputs[9].SetValue(fmt.Sprintf("%.0f", m.config.Alerting.Cooldown.Minutes()))

			m.profilingEnabled = m.config.EnableProfiling
			m.socketTrackingEnabled = m.config.EnableSocketTracking
			m.ignoreIdle = m.config.IgnoreIdle

			m.slackEnabled = m.config.Alerting.Slack.Enabled
			m.inputs[10].SetValue(m.config.Alerting.Slack.WebhookURL)

			m.emailEnabled = m.config.Alerting.Email.Enabled
			m.inputs[11].SetValue(m.config.Alerting.Email.SMTPServer)
			m.inputs[12].SetValue(fmt.Sprintf("%d", m.config.Alerting.Email.SMTPPort))
			m.inputs[13].SetValue(m.config.Alerting.Email.Username)
			m.inputs[14].SetValue(m.config.Alerting.Email.Password)
			m.inputs[15].SetValue(m.config.Alerting.Email.FromAddr)
			m.inputs[16].SetValue(strings.Join(m.config.Alerting.Email.ToAddrs, ","))

			m.status = "Config loaded from daemon."
			cmds = append(cmds, m.updateFocus())
		} else {
			m.status = "Error loading config: " + msg.err.Error()
		}
		return m, nil

	case configSavedMsg:
		if msg.err == nil {
			m.status = "Configuration pushed to Daemon live!"
			cmds = append(cmds, clearStatusCmd())
		} else {
			m.status = "Error saving config: " + msg.err.Error()
		}
		return m, tea.Batch(cmds...)

	case clearStatusMsg:
		m.status = "Config loaded from daemon."
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "up", "shift+tab":
			m.focusIndex--
			if m.focusIndex < 0 {
				m.focusIndex = 21
			}
			cmds = append(cmds, m.updateFocus())
		case "down", "tab":
			m.focusIndex++
			if m.focusIndex > 21 {
				m.focusIndex = 0
			}
			cmds = append(cmds, m.updateFocus())
		case " ":
			if m.focusIndex == 9 {
				m.profilingEnabled = !m.profilingEnabled
			} else if m.focusIndex == 10 {
				m.socketTrackingEnabled = !m.socketTrackingEnabled
			} else if m.focusIndex == 11 {
				m.ignoreIdle = !m.ignoreIdle
			} else if m.focusIndex == 13 {
				m.slackEnabled = !m.slackEnabled
			} else if m.focusIndex == 15 {
				m.emailEnabled = !m.emailEnabled
			}
		case "enter":
			if m.config != nil {
				cpu, _ := strconv.ParseFloat(m.inputs[0].Value(), 64)
				mem, _ := strconv.ParseFloat(m.inputs[1].Value(), 64)
				logCpu, _ := strconv.ParseFloat(m.inputs[2].Value(), 64)
				logMem, _ := strconv.ParseFloat(m.inputs[3].Value(), 64)
				topK, _ := strconv.Atoi(m.inputs[4].Value())
				interval, _ := strconv.ParseFloat(m.inputs[5].Value(), 64)
				disk, _ := strconv.ParseFloat(m.inputs[6].Value(), 64)
				disksCsv := m.inputs[7].Value()
				retentionDays, _ := strconv.Atoi(m.inputs[8].Value())
				cooldownMins, _ := strconv.ParseFloat(m.inputs[9].Value(), 64)

				slackUrl := m.inputs[10].Value()
				smtpServer := m.inputs[11].Value()
				smtpPort, _ := strconv.Atoi(m.inputs[12].Value())
				smtpUser := m.inputs[13].Value()
				smtpPass := m.inputs[14].Value()
				fromAddr := m.inputs[15].Value()
				toAddrsStr := m.inputs[16].Value()

				var toAddrs []string
				if toAddrsStr != "" {
					parts := strings.Split(toAddrsStr, ",")
					for _, p := range parts {
						p = strings.TrimSpace(p)
						if p != "" {
							toAddrs = append(toAddrs, p)
						}
					}
				}

				var disksToMonitor []string
				if disksCsv != "" {
					parts := strings.Split(disksCsv, ",")
					for _, p := range parts {
						p = strings.TrimSpace(p)
						if p != "" {
							disksToMonitor = append(disksToMonitor, p)
						}
					}
				}
				if len(disksToMonitor) == 0 {
					disksToMonitor = []string{"/"}
				}

				m.config.CPUThresholdPercentage = cpu
				m.config.MemoryThresholdPercentage = mem
				m.config.LogCPUThresholdPercentage = logCpu
				m.config.LogMemoryThresholdPercentage = logMem
				m.config.DiskThresholdPercentage = disk
				m.config.DisksToMonitor = disksToMonitor
				m.config.TopK = topK
				m.config.PollInterval = time.Duration(interval * float64(time.Second))
				m.config.LogRetentionDays = retentionDays
				m.config.EnableProfiling = m.profilingEnabled
				m.config.EnableSocketTracking = m.socketTrackingEnabled
				m.config.IgnoreIdle = m.ignoreIdle

				m.config.Alerting.Cooldown = time.Duration(cooldownMins * float64(time.Minute))
				m.config.Alerting.Slack.WebhookURL = slackUrl
				m.config.Alerting.Slack.Enabled = m.slackEnabled

				m.config.Alerting.Email.SMTPServer = smtpServer
				m.config.Alerting.Email.SMTPPort = smtpPort
				m.config.Alerting.Email.Username = smtpUser
				m.config.Alerting.Email.Password = smtpPass
				m.config.Alerting.Email.FromAddr = fromAddr
				m.config.Alerting.Email.ToAddrs = toAddrs
				m.config.Alerting.Email.Enabled = m.emailEnabled

				m.status = "Saving configuration..."
				return m, saveConfig(m.apiPort, *m.config)
			}
		}
	}

	for i := range m.inputs {
		var cmd tea.Cmd
		m.inputs[i], cmd = m.inputs[i].Update(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	return m, tea.Batch(cmds...)
}

func (m *SettingsModel) updateFocus() tea.Cmd {
	var cmds []tea.Cmd

	// Map focusIndex to textinput index. Gaps are boolean toggles.
	inputFocusMap := map[int]int{
		0: 0, 1: 1, 2: 2, 3: 3, 4: 4, 5: 5, 6: 6, 7: 7, 8: 8,
		// 9 is Profiling Toggle
		// 10 is Socket Tracking Toggle
		// 11 is Ignore Idle Toggle
		12: 9, // Alert Cooldown
		// 13 is Slack Toggle
		14: 10,
		// 15 is Email Toggle
		16: 11, 17: 12, 18: 13, 19: 14, 20: 15, 21: 16,
	}

	for i := 0; i < len(m.inputs); i++ {
		m.inputs[i].Blur()
		m.inputs[i].PromptStyle = lipgloss.NewStyle()
		m.inputs[i].TextStyle = lipgloss.NewStyle()
	}

	if idx, ok := inputFocusMap[m.focusIndex]; ok {
		cmds = append(cmds, m.inputs[idx].Focus())
		m.inputs[idx].PromptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)
		m.inputs[idx].TextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
	}

	return tea.Batch(cmds...)
}

func (m SettingsModel) renderToggle(label string, enabled bool, focused bool) string {
	state := "[ ] DISABLED"
	color := lipgloss.Color("240")

	if enabled {
		state = "[x] ENABLED "
		color = lipgloss.Color("42")
	}

	style := lipgloss.NewStyle().Foreground(color)
	if focused {
		style = style.Background(lipgloss.Color("236")).Bold(true)
	}

	return fmt.Sprintf(" %s %s", lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Render(label), style.Render(state))
}

func (m SettingsModel) View() string {
	boxWidth := m.width - 2
	if boxWidth < 20 {
		boxWidth = 20
	}
	if m.width > 0 && boxWidth > m.width {
		boxWidth = m.width
	}

	logo := logoStyle.Width(boxWidth).MaxWidth(boxWidth).Render(models.BrandName)
	logoLines := 1

	boxHeight := m.height - logoLines - 4
	if boxHeight < 8 {
		boxHeight = 8
	}
	if m.height > 0 && boxHeight > m.height-2 {
		boxHeight = m.height - 2
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("62")).
		Padding(1, 4).
		Width(boxWidth).
		Height(boxHeight)

	title := lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true).Render("SETTINGS")

	sectionStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("62")).Bold(true).Underline(true).MarginTop(1).MarginBottom(1)
	subSectionStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Bold(true).MarginTop(1)

	var b strings.Builder

	b.WriteString(sectionStyle.Render("APP"))
	b.WriteString("\n")
	for i := 0; i < 9; i++ {
		b.WriteString(m.inputs[i].View() + "\n")
	}
	b.WriteString(m.renderToggle("PPROF PROFILING:", m.profilingEnabled, m.focusIndex == 9) + "\n")
	b.WriteString(m.renderToggle("SOCKET TRACKING:", m.socketTrackingEnabled, m.focusIndex == 10) + "\n")
	b.WriteString(m.renderToggle("IGNORE IDLE:", m.ignoreIdle, m.focusIndex == 11) + "\n")

	b.WriteString(sectionStyle.Render("ALERTS"))
	b.WriteString("\n")
	b.WriteString(m.inputs[9].View() + "\n")

	b.WriteString(subSectionStyle.Render("SLACK"))
	b.WriteString("\n")
	b.WriteString(m.renderToggle("ENABLE:", m.slackEnabled, m.focusIndex == 13) + "\n")
	b.WriteString(m.inputs[10].View() + "\n")

	b.WriteString(subSectionStyle.Render("EMAIL"))
	b.WriteString("\n")
	b.WriteString(m.renderToggle("ENABLE:", m.emailEnabled, m.focusIndex == 15) + "\n")
	for i := 11; i < 17; i++ {
		b.WriteString(m.inputs[i].View() + "\n")
	}

	status := lipgloss.NewStyle().Foreground(lipgloss.Color("36")).Render("\n" + m.status)

	content := lipgloss.JoinVertical(lipgloss.Left, title, b.String(), status)
	formBox := box.Render(content)

	helpText := "[Up/Down/Tab] Navigate  •  [Space] Toggle  •  [Enter] Push live to Daemon"
	if boxWidth < 64 {
		helpText = "[↑↓]  [Space] Toggle  [Enter] Save"
	}
	help := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).MarginTop(1).Width(boxWidth).MaxWidth(boxWidth).Align(lipgloss.Center).Render(helpText)

	mainView := lipgloss.JoinVertical(lipgloss.Left, logo, formBox, help)
	return clampView(mainView, m.width, m.height)
}

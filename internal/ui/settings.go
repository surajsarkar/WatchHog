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

func fetchConfig() tea.Msg {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://127.0.0.1:9099/config")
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

func saveConfig(config models.Config) tea.Cmd {
	return func() tea.Msg {
		data, _ := json.Marshal(config)
		resp, err := http.Post("http://127.0.0.1:9099/config", "application/json", bytes.NewBuffer(data))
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
	inputs     []textinput.Model
	focusIndex int
	config     *models.Config
	status     string
	width      int
	height     int
}

func NewSettingsModel() SettingsModel {
	m := SettingsModel{
		inputs: make([]textinput.Model, 4),
	}

	var t textinput.Model
	for i := range m.inputs {
		t = textinput.New()
		t.Cursor.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
		t.CharLimit = 10
		
		switch i {
		case 0:
			t.Prompt = " CPU Threshold %: "
			t.Placeholder = "80.0"
		case 1:
			t.Prompt = " Memory Threshold %: "
			t.Placeholder = "90.0"
		case 2:
			t.Prompt = " Top K Processes to Log: "
			t.Placeholder = "5"
		case 3:
			t.Prompt = " Polling Interval (s): "
			t.Placeholder = "2.0"
		}

		m.inputs[i] = t
	}

	return m
}

func (m SettingsModel) Init() tea.Cmd {
	return fetchConfig
}

func (m SettingsModel) Update(msg tea.Msg) (SettingsModel, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case configReceivedMsg:
		if msg.err == nil {
			m.config = &msg.config
			m.inputs[0].SetValue(fmt.Sprintf("%.1f", m.config.CPUThresholdPercentage))
			m.inputs[1].SetValue(fmt.Sprintf("%.1f", m.config.MemoryThresholdPercentage))
			m.inputs[2].SetValue(fmt.Sprintf("%d", m.config.TopK))
			m.inputs[3].SetValue(fmt.Sprintf("%.1f", m.config.PollInterval.Seconds()))
			m.status = "Config loaded from daemon."
			cmds = append(cmds, m.updateFocus()) // trigger visual focus on first input
		} else {
			m.status = "Error loading config: " + msg.err.Error()
		}
		return m, nil

	case configSavedMsg:
		if msg.err == nil {
			m.status = "Configuration pushed to Daemon live!"
		} else {
			m.status = "Error saving config: " + msg.err.Error()
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "up", "shift+tab":
			m.focusIndex--
			if m.focusIndex < 0 {
				m.focusIndex = len(m.inputs) - 1
			}
			cmds = append(cmds, m.updateFocus())
		case "down", "tab":
			m.focusIndex++
			if m.focusIndex > len(m.inputs)-1 {
				m.focusIndex = 0
			}
			cmds = append(cmds, m.updateFocus())
		case "enter":
			// Save
			if m.config != nil {
				cpu, _ := strconv.ParseFloat(m.inputs[0].Value(), 64)
				mem, _ := strconv.ParseFloat(m.inputs[1].Value(), 64)
				topK, _ := strconv.Atoi(m.inputs[2].Value())
				interval, _ := strconv.ParseFloat(m.inputs[3].Value(), 64)
				
				m.config.CPUThresholdPercentage = cpu
				m.config.MemoryThresholdPercentage = mem
				m.config.TopK = topK
				m.config.PollInterval = time.Duration(interval * float64(time.Second))
				
				m.status = "Saving configuration..."
				cmds = append(cmds, saveConfig(*m.config))
			}
		}
	}

	// Update inputs for typing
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
	for i := 0; i < len(m.inputs); i++ {
		if i == m.focusIndex {
			cmds = append(cmds, m.inputs[i].Focus())
			m.inputs[i].PromptStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)
			m.inputs[i].TextStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))
		} else {
			m.inputs[i].Blur()
			m.inputs[i].PromptStyle = lipgloss.NewStyle()
			m.inputs[i].TextStyle = lipgloss.NewStyle()
		}
	}
	return tea.Batch(cmds...)
}

func (m SettingsModel) View() string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("62")).
		Padding(1, 4).
		Width(60)

	title := lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true).Render("DAEMON CONFIGURATION")

	var b strings.Builder
	for i := range m.inputs {
		b.WriteString(m.inputs[i].View())
		if i < len(m.inputs)-1 {
			b.WriteRune('\n')
			b.WriteRune('\n')
		}
	}

	help := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render("\n\n[Up/Down] Navigate  •  [Enter] Push live to Daemon")
	status := lipgloss.NewStyle().Foreground(lipgloss.Color("36")).Render("\n" + m.status)

	content := lipgloss.JoinVertical(lipgloss.Center, title, "\n", b.String(), help, status)
	
	// Center it perfectly in the available window space
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box.Render(content))
}

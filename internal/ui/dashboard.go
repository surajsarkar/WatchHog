package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"watchtower/internal/models"
)

var (
	logoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("62")).Bold(true).Align(lipgloss.Center)
	boxStyle  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240")).Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)
	statStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("36")).Bold(true)
	popupStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(lipgloss.Color("196")). // Red border for popup to pop
			Padding(1, 3).
			Align(lipgloss.Center)
)

const watchtowerLogo = `
  _       __      __       __    __                         
 | |     / /___ _/ /______/ /_  / /_____ _      _____  _____
 | | /| / / __  / __/ ___/ __ \/ __/ __ \ | /| / / _ \/ ___/
 | |/ |/ / /_/ / /_/ /__/ / / / /_/ /_/ / |/ |/ /  __/ /    
 |__/|__/\__,_/\__/\___/_/ /_/\__/\____/|__/|__/\___/_/     
`

type metricsReceivedMsg struct {
	snapshot models.ResourceSnapshot
	err      error
}

func fetchLiveMetrics() tea.Msg {
	client := http.Client{Timeout: 2 * time.Second}
	response, err := client.Get("http://127.0.0.1:9099/metrics")
	if err != nil {
		return metricsReceivedMsg{err: err}
	}
	defer response.Body.Close()

	var snapshot models.ResourceSnapshot
	if err := json.NewDecoder(response.Body).Decode(&snapshot); err != nil {
		return metricsReceivedMsg{err: err}
	}

	return metricsReceivedMsg{snapshot: snapshot}
}

// DashboardModel handles the complex state for the live view
type DashboardModel struct {
	table           table.Model
	searchInput     textinput.Model
	latestSnapshot  *models.ResourceSnapshot
	fetchError      error
	showPopup       bool
	selectedProcess models.ProcessStats
	width           int
	height          int
}

func NewDashboardModel() DashboardModel {
	columns := []table.Column{
		{Title: "PID", Width: 8},
		{Title: "NAME", Width: 30},
		{Title: "CPU %", Width: 10},
		{Title: "MEM %", Width: 10},
		{Title: "MEM (MB)", Width: 12},
	}

	t := table.New(
		table.WithColumns(columns),
		table.WithRows([]table.Row{}),
		table.WithFocused(true),
		table.WithHeight(15), // Fallback height
	)
	s := table.DefaultStyles()
	s.Header = s.Header.BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("240")).BorderBottom(true).Bold(true)
	s.Selected = s.Selected.Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57")).Bold(false)
	t.SetStyles(s)

	ti := textinput.New()
	ti.Placeholder = "Search process by name..."
	ti.CharLimit = 50
	ti.Width = 40

	return DashboardModel{
		table:       t,
		searchInput: ti,
		width:       100, // Fallback width
		height:      40,  // Fallback height
	}
}

func (m DashboardModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m DashboardModel) Update(msg tea.Msg) (DashboardModel, tea.Cmd) {
	var cmd tea.Cmd
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		// Dynamically resize the table to fill vertical space
		// Logo is ~7, search is 3, bottom panel is 9, navigation header is 1.
		tableHeight := m.height - 23
		if tableHeight < 5 {
			tableHeight = 5
		}
		m.table.SetHeight(tableHeight)

		// Dynamically stretch the 'NAME' column to fill horizontal space
		contentWidth := m.width - 4
		if contentWidth < 60 {
			contentWidth = 60
		}
		nameWidth := contentWidth - 8 - 10 - 10 - 12 - 12 // Account for other columns and borders
		if nameWidth < 20 {
			nameWidth = 20
		}

		cols := []table.Column{
			{Title: "PID", Width: 8},
			{Title: "NAME", Width: nameWidth},
			{Title: "CPU %", Width: 10},
			{Title: "MEM %", Width: 10},
			{Title: "MEM (MB)", Width: 12},
		}
		m.table.SetColumns(cols)

	case metricsReceivedMsg:
		if msg.err != nil {
			m.fetchError = msg.err
		} else {
			m.fetchError = nil
			m.latestSnapshot = &msg.snapshot
			m.updateTable()
		}

	case tea.KeyMsg:
		// If the popup is open, intercept everything to close it
		if m.showPopup {
			if msg.String() == "esc" || msg.String() == "enter" || msg.String() == "q" {
				m.showPopup = false
				m.table.Focus()
			}
			return m, nil
		}

		// Activate search bar
		if msg.String() == "/" && !m.searchInput.Focused() {
			m.searchInput.Focus()
			m.table.Blur()
			return m, nil
		}

		if m.searchInput.Focused() {
			// Escape completely clears search and returns to table
			if msg.String() == "esc" {
				m.searchInput.Blur()
				m.searchInput.SetValue("")
				m.table.Focus()
				m.updateTable()
				return m, nil
			}
			
			// Navigation or confirmation keys gracefully shift focus back to the table
			if msg.String() == "enter" || msg.String() == "tab" || msg.String() == "down" {
				m.searchInput.Blur()
				m.table.Focus()
				
				// If it's down arrow, let it fall through so the table handles the movement
				if msg.String() != "down" {
					return m, nil
				}
			}
		} else if m.table.Focused() {
			// Enter key on a selected row opens the detail popup
			if msg.String() == "enter" {
				row := m.table.SelectedRow()
				if row != nil && m.latestSnapshot != nil {
					pid, _ := strconv.Atoi(row[0])
					for _, p := range m.latestSnapshot.Processes {
						if p.PID == int32(pid) {
							m.selectedProcess = p
							m.showPopup = true
							m.table.Blur()
							break
						}
					}
				}
				return m, nil
			}
		}
	}

	// Always update textinput to support blinking cursor
	m.searchInput, cmd = m.searchInput.Update(msg)
	cmds = append(cmds, cmd)

	// Live search filter on keypresses
	if m.searchInput.Focused() {
		m.updateTable()
	}

	// Route events to the table if it's focused
	if m.table.Focused() {
		m.table, cmd = m.table.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m *DashboardModel) updateTable() {
	if m.latestSnapshot == nil {
		return
	}

	oldCursor := m.table.Cursor()
	filter := strings.ToLower(m.searchInput.Value())
	var rows []table.Row

	for _, p := range m.latestSnapshot.Processes {
		if filter != "" && !strings.Contains(strings.ToLower(p.Name), filter) {
			continue
		}
		rows = append(rows, table.Row{
			fmt.Sprintf("%d", p.PID),
			p.Name,
			fmt.Sprintf("%.1f", p.CPUPercentage),
			fmt.Sprintf("%.1f", p.MemPercentage),
			fmt.Sprintf("%d", p.MemBytes/1024/1024),
		})
	}

	m.table.SetRows(rows)

	if oldCursor < len(rows) {
		m.table.SetCursor(oldCursor)
	} else if len(rows) > 0 {
		m.table.SetCursor(len(rows) - 1)
	}
}

func drawProgressBar(percent float64, width int, color string) string {
	if width <= 0 {
		return ""
	}
	filled := int((percent / 100.0) * float64(width))
	if filled > width {
		filled = width
	}
	empty := width - filled
	if empty < 0 {
		empty = 0
	}

	bar := lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(strings.Repeat("█", filled))
	bar += lipgloss.NewStyle().Foreground(lipgloss.Color("237")).Render(strings.Repeat("░", empty))
	return bar
}

func (m DashboardModel) View() string {
	if m.fetchError != nil {
		return fmt.Sprintf("\n [!] Error connecting to Daemon API: %v\n (Are you sure the daemon is running?)", m.fetchError)
	}
	if m.latestSnapshot == nil {
		return "\n [~] Waiting for metrics..."
	}

	// Popup rendering overlay
	if m.showPopup {
		popupStr := fmt.Sprintf("Detailed Process Inspection\n\nName: %s\nPID: %d\nCPU Usage: %.2f%%\nMemory Usage: %.2f%%\nMemory (MB): %d MB\n\n[Press ESC to close]",
			statStyle.Render(m.selectedProcess.Name),
			m.selectedProcess.PID,
			m.selectedProcess.CPUPercentage,
			m.selectedProcess.MemPercentage,
			m.selectedProcess.MemBytes/1024/1024,
		)
		return "\n\n\n" + lipgloss.PlaceHorizontal(m.width, lipgloss.Center, popupStyle.Render(popupStr))
	}

	contentWidth := m.width - 4
	if contentWidth < 60 {
		contentWidth = 60
	}

	// 1. Heading Logo
	logo := logoStyle.Width(contentWidth).Render(watchtowerLogo)

	// 2. Search Bar
	searchBox := boxStyle.Width(contentWidth).Render(fmt.Sprintf(" %s %s", titleStyle.Render("[ / to search ]"), m.searchInput.View()))

	// 3. Process Table
	tableBox := boxStyle.Width(contentWidth).Render(m.table.View())

	// 4. Graphs and Top 5
	halfWidth := (contentWidth / 2) - 1
	if halfWidth < 20 {
		halfWidth = 20
	}

	barWidth := halfWidth - 20
	if barWidth < 5 {
		barWidth = 5
	}
	
	cpuBar := drawProgressBar(m.latestSnapshot.TotalCPUPercentage, barWidth, "205")
	memBar := drawProgressBar(m.latestSnapshot.TotalMemoryPercentage, barWidth, "36")
	stats := fmt.Sprintf("\n%s\n[%s] %.1f%%\n\n%s\n[%s] %.1f%%\n",
		titleStyle.Render("System CPU"), cpuBar, m.latestSnapshot.TotalCPUPercentage,
		titleStyle.Render("System Mem"), memBar, m.latestSnapshot.TotalMemoryPercentage)

	statBox := boxStyle.Width(halfWidth).Height(7).Render(stats)

	topHogs := ""
	limit := 5
	if len(m.latestSnapshot.Processes) < 5 {
		limit = len(m.latestSnapshot.Processes)
	}
	for i := 0; i < limit; i++ {
		p := m.latestSnapshot.Processes[i]
		
		// Truncate process name if it's too long for the box
		name := p.Name
		maxNameLen := halfWidth - 32
		if maxNameLen < 5 {
			maxNameLen = 5
		}
		if len(name) > maxNameLen {
			name = name[:maxNameLen-3] + "..."
		}
		
		topHogs += fmt.Sprintf(" %d. %s [%.1f%% C | %.1f%% M]\n", i+1, name, p.CPUPercentage, p.MemPercentage)
	}
	hogBox := boxStyle.Width(halfWidth).Height(7).Render(titleStyle.Render("Top 5 Recent Hogs:") + "\n" + topHogs)

	bottomPanel := lipgloss.JoinHorizontal(lipgloss.Top, hogBox, statBox)

	// Combine all vertically
	mainView := lipgloss.JoinVertical(lipgloss.Left, logo, searchBox, tableBox, bottomPanel)

	// Center the entire layout in the terminal
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, mainView)
}

package ui

import (
	"encoding/gob"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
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
	logoStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("62")).Bold(true).Align(lipgloss.Center)
	boxStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("240")).Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("205")).Bold(true)
	statStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("36")).Bold(true)
	popupStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(lipgloss.Color("196")). // Red border for popup to pop
			Padding(1, 3).
			Align(lipgloss.Center)
)

const watchtowerLogo = `
██     ██  █████  ████████  ██████ ██   ██ ████████  ██████  ██     ██ ███████ ██████  
██     ██ ██   ██    ██    ██      ██   ██    ██    ██    ██ ██     ██ ██      ██   ██ 
██  █  ██ ███████    ██    ██      ███████    ██    ██    ██ ██  █  ██ █████   ██████  
██ ███ ██ ██   ██    ██    ██      ██   ██    ██    ██    ██ ██ ███ ██ ██      ██   ██ 
 ███ ███  ██   ██    ██     ██████ ██   ██    ██     ██████   ███ ███  ███████ ██   ██ 
`

type metricsReceivedMsg struct {
	snapshot models.ResourceSnapshot
	err      error
}

var httpClient = &http.Client{Timeout: 2 * time.Second}

func formatBytes(bytes float64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%.0f B", bytes)
	} else if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", bytes/1024)
	} else if bytes < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", bytes/(1024*1024))
	}
	return fmt.Sprintf("%.2f GB", bytes/(1024*1024*1024))
}

func fetchLiveMetricsCmd(apiPort int) tea.Cmd {
	return func() tea.Msg {
		response, err := httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d/metrics", apiPort))
		if err != nil {
			return metricsReceivedMsg{err: err}
		}
		defer response.Body.Close()

		var snapshot models.ResourceSnapshot
		if err := gob.NewDecoder(response.Body).Decode(&snapshot); err != nil {
			return metricsReceivedMsg{err: err}
		}

		return metricsReceivedMsg{snapshot: snapshot}
	}
}

// DashboardModel handles the complex state for the live view
type DashboardModel struct {
	table                 table.Model
	searchInput           textinput.Model
	history               []models.ResourceSnapshot
	scrubIndex            int
	isPaused              bool
	isReplayMode          bool
	width                 int
	height                int
	fetchError            error
	showPopup             bool
	selectedProcess       models.ProcessStats
	selectedParentName    string
	selectedChildrenCount int
	apiPort               int
	isSorting             bool
	sortMode              int
}

func parseJSONLLastN(path string, n int) []models.ResourceSnapshot {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	lines := strings.Split(string(data), "\n")
	var history []models.ResourceSnapshot

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var snap models.ResourceSnapshot
		if err := json.Unmarshal([]byte(line), &snap); err == nil {
			history = append(history, snap)
		}
	}

	if n > 0 && len(history) > n {
		history = history[len(history)-n:]
	}
	return history
}

func NewDashboardModel(apiPort int, replayFile string) DashboardModel {
	columns := []table.Column{
		{Title: "PID", Width: 8},
		{Title: "USER", Width: 12},
		{Title: "NAME", Width: 30},
		{Title: "CPU %", Width: 10},
		{Title: "MEM %", Width: 10},
		{Title: "MEM (MB)", Width: 12},
		{Title: "SOCKETS", Width: 9},
	}

	t := table.New(
		table.WithColumns(columns),
		table.WithRows([]table.Row{}),
		table.WithFocused(true),
		table.WithHeight(15),
	)
	s := table.DefaultStyles()
	s.Header = s.Header.BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("240")).BorderBottom(true).Bold(true)
	s.Selected = s.Selected.Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57")).Bold(false)
	t.SetStyles(s)

	ti := textinput.New()
	ti.Placeholder = "Search Name, or type @ to filter..."
	ti.CharLimit = 50
	ti.Width = 40
	ti.ShowSuggestions = true
	ti.SetSuggestions([]string{"@user:", "@cpu:>", "@cpu:<", "@mem:>", "@mem:<", "@mb:>", "@mb:<", "@pid:", "@sockets:>", "@sockets:<"})

	m := DashboardModel{
		table:        t,
		searchInput:  ti,
		width:        100,
		height:       40,
		isReplayMode: replayFile != "",
		apiPort:      apiPort,
	}

	if replayFile != "" {
		m.isPaused = true
		m.history = parseJSONLLastN(replayFile, 0)
		if len(m.history) > 0 {
			m.scrubIndex = len(m.history) - 1
			m = m.updateTable()
		} else {
			m.fetchError = fmt.Errorf("no valid snapshots found in %s", replayFile)
		}
	} else {
		homeDir, _ := os.UserHomeDir()
		historyPath := filepath.Join(homeDir, ".watchtower", "history.jsonl")
		m.history = parseJSONLLastN(historyPath, 500)
		if len(m.history) > 0 {
			m.scrubIndex = len(m.history) - 1
			m = m.updateTable()
		}
	}

	return m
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

		tableHeight := m.height - 8
		if tableHeight < 5 {
			tableHeight = 5
		}
		m.table.SetHeight(tableHeight)

		contentWidth := m.width - 4
		sidebarWidth := 35
		tableWidth := contentWidth - sidebarWidth - 2
		if tableWidth < 60 {
			tableWidth = 60
		}

		// Table overhead: 7 columns = 6 separators + 2 borders = 8 chars
		// Each column has left/right padding (7 * 2 = 14 chars)
		// Total table overhead = 22 chars
		// Box overhead: 2 border + 2 padding = 4 chars
		// Total horizontal overhead = 26 chars
		nameWidth := tableWidth - 8 - 12 - 10 - 10 - 12 - 12 - 26
		if nameWidth < 10 {
			nameWidth = 10
		}

		cols := []table.Column{
			{Title: "PID", Width: 8},
			{Title: "USER", Width: 12},
			{Title: "NAME", Width: nameWidth},
			{Title: "CPU %", Width: 10},
			{Title: "MEM %", Width: 10},
			{Title: "MEM (MB)", Width: 12},
			{Title: "SOCKETS", Width: 12},
		}
		m.table.SetColumns(cols)

	case metricsReceivedMsg:
		if m.isReplayMode {
			return m, nil // Discard live metrics if we are in offline replay mode
		}
		if msg.err != nil {
			m.fetchError = msg.err
		} else {
			m.fetchError = nil
			if len(m.history) == 500 {
				copy(m.history, m.history[1:])
				m.history[499] = msg.snapshot
			} else {
				m.history = append(m.history, msg.snapshot)
			}
			if !m.isPaused {
				m.scrubIndex = len(m.history) - 1
				m = m.updateTable()
			}
		}

	case tea.KeyMsg:

		if m.isSorting {
			switch msg.String() {
			case "esc", "q", "s":
				m.isSorting = false
				return m, nil
			case "1":
				m.sortMode = 1
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			case "2":
				m.sortMode = 2
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			case "3":
				m.sortMode = 3
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			case "4":
				m.sortMode = 4
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			case "5":
				m.sortMode = 5
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			case "6":
				m.sortMode = 6
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			case "0":
				m.sortMode = 0
				m.isSorting = false
				m = m.updateTable()
				return m, nil
			}
			return m, nil
		}

		// Time Travel / Scrubbing Controls
		if !m.searchInput.Focused() && !m.showPopup {
			switch msg.String() {
			case "p":
				if !m.isReplayMode {
					m.isPaused = !m.isPaused
					if !m.isPaused && len(m.history) > 0 {
						m.scrubIndex = len(m.history) - 1 // Snap back to present
					}
					m = m.updateTable()
				}
				return m, nil
			case "left":
				if m.isPaused && m.scrubIndex > 0 {
					m.scrubIndex--
					m = m.updateTable()
					return m, nil
				}
			case "right":
				if m.isPaused && m.scrubIndex < len(m.history)-1 {
					m.scrubIndex++
					m = m.updateTable()
					return m, nil
				}
			}
		}

		// If the popup is open, intercept everything to close it
		if m.showPopup {
			if msg.String() == "esc" || msg.String() == "enter" || msg.String() == "q" {
				m.showPopup = false
				m.table.Focus()
			}
			return m, nil
		}

		if msg.String() == "s" && !m.searchInput.Focused() && !m.showPopup && m.table.Focused() {
			m.isSorting = true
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
				m = m.updateTable()
				return m, nil
			}

			// If there's an active autocomplete suggestion, don't steal tab/down
			hasSuggestion := m.searchInput.CurrentSuggestion() != ""
			isNavigatingSuggestion := msg.String() == "tab" || msg.String() == "down" || msg.String() == "up"

			if !(hasSuggestion && isNavigatingSuggestion) {
				// Navigation or confirmation keys gracefully shift focus back to the table
				if msg.String() == "enter" || msg.String() == "tab" || msg.String() == "down" {
					m.searchInput.Blur()
					m.table.Focus()

					// If it's down arrow, let it fall through so the table handles the movement
					if msg.String() != "down" {
						return m, nil
					}
				}
			}
		} else if m.table.Focused() {
			// Enter key on a selected row opens the detail popup
			if msg.String() == "enter" {
				row := m.table.SelectedRow()
				if row != nil && len(m.history) > 0 && m.scrubIndex < len(m.history) {
					pid, _ := strconv.Atoi(row[0])
					snapshot := m.history[m.scrubIndex]
					for _, p := range snapshot.Processes {
						if p.PID == int32(pid) {
							m.selectedProcess = p
							m.showPopup = true
							m.table.Blur()

							m.selectedChildrenCount = 0
							m.selectedParentName = "Unknown/Init"
							for _, p2 := range snapshot.Processes {
								if p2.PPID == m.selectedProcess.PID && p2.PID != m.selectedProcess.PID {
									m.selectedChildrenCount++
								}
								if p2.PID == m.selectedProcess.PPID {
									m.selectedParentName = p2.Name
								}
							}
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
		m = m.updateTable()
	}

	// Route events to the table if it's focused
	if m.table.Focused() {
		m.table, cmd = m.table.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m DashboardModel) updateTable() DashboardModel {
	if len(m.history) == 0 || m.scrubIndex >= len(m.history) {
		return m
	}

	snapshot := m.history[m.scrubIndex]

	oldCursor := m.table.Cursor()
	filter := strings.ToLower(m.searchInput.Value())

	socketsTitle := "SOCKETS"
	if len(snapshot.Processes) > 0 && snapshot.Processes[0].NumSockets == -1 {
		socketsTitle = "SOCKETS(OFF)"
	}
	cols := m.table.Columns()
	if len(cols) == 7 && cols[6].Title != socketsTitle {
		cols[6].Title = socketsTitle
		m.table.SetColumns(cols)
	}

	// 1. Filter processes and build map
	processMap := make(map[int32]*models.ProcessStats)
	for i := range snapshot.Processes {
		p := &snapshot.Processes[i]
		if !processMatchesFilter(p, filter) {
			continue
		}
		processMap[p.PID] = p
	}

	// 2. Build adjacency list (children) and identify roots
	children := make(map[int32][]int32)
	var roots []int32

	for pid, p := range processMap {
		// A process is a child if its PPID exists in the filtered map AND is not itself
		if _, exists := processMap[p.PPID]; exists && p.PPID != pid {
			children[p.PPID] = append(children[p.PPID], pid)
		} else {
			roots = append(roots, pid)
		}
	}

	sortFunc := func(pids []int32) {
		sort.Slice(pids, func(i, j int) bool {
			p1, p2 := processMap[pids[i]], processMap[pids[j]]
			switch m.sortMode {
			case 1:
				return p1.PID < p2.PID
			case 2:
				return strings.ToLower(p1.Name) < strings.ToLower(p2.Name)
			case 3:
				if p1.CPUPercentage == p2.CPUPercentage {
					return p1.PID < p2.PID
				}
				return p1.CPUPercentage > p2.CPUPercentage
			case 4:
				if p1.MemPercentage == p2.MemPercentage {
					return p1.PID < p2.PID
				}
				return p1.MemPercentage > p2.MemPercentage
			case 5:
				if p1.MemBytes == p2.MemBytes {
					return p1.PID < p2.PID
				}
				return p1.MemBytes > p2.MemBytes
			case 6:
				if p1.NumSockets == p2.NumSockets {
					return p1.PID < p2.PID
				}
				return p1.NumSockets > p2.NumSockets
			default:
				return false
			}
		})
	}

	if m.sortMode == 0 {
		// Default tree logic: roots by CPU, children by Mem
		sort.Slice(roots, func(i, j int) bool {
			if processMap[roots[i]].CPUPercentage == processMap[roots[j]].CPUPercentage {
				return processMap[roots[i]].MemBytes > processMap[roots[j]].MemBytes
			}
			return processMap[roots[i]].CPUPercentage > processMap[roots[j]].CPUPercentage
		})

		for _, childPids := range children {
			sort.Slice(childPids, func(i, j int) bool {
				if processMap[childPids[i]].MemBytes == processMap[childPids[j]].MemBytes {
					return childPids[i] < childPids[j]
				}
				return processMap[childPids[i]].MemBytes > processMap[childPids[j]].MemBytes
			})
		}
	} else {
		sortFunc(roots)
		for _, childPids := range children {
			sortFunc(childPids)
		}
	}

	// 4. Traverse tree and build table rows
	var rows []table.Row
	var traverse func(pid int32, depth int, isLast bool, prefix string)

	traverse = func(pid int32, depth int, isLast bool, prefix string) {
		p := processMap[pid]

		treeChar := ""
		if depth > 0 {
			if isLast {
				treeChar = "└── "
			} else {
				treeChar = "├── "
			}
		}

		name := prefix + treeChar + p.Name

		rows = append(rows, table.Row{
			fmt.Sprintf("%d", p.PID),
			p.User,
			name,
			fmt.Sprintf("%.1f", p.CPUPercentage),
			fmt.Sprintf("%.1f", p.MemPercentage),
			fmt.Sprintf("%d", p.MemBytes/1024/1024),
			func() string {
				if p.NumSockets == -1 {
					return "-"
				}
				return fmt.Sprintf("%d", p.NumSockets)
			}(),
		})

		childPids := children[pid]
		for i, childPID := range childPids {
			newPrefix := prefix
			if depth > 0 {
				if isLast {
					newPrefix += "    "
				} else {
					newPrefix += "│   "
				}
			}
			traverse(childPID, depth+1, i == len(childPids)-1, newPrefix)
		}
	}

	for _, rootPID := range roots {
		traverse(rootPID, 0, false, "")
	}

	m.table.SetRows(rows)

	if oldCursor < len(rows) {
		m.table.SetCursor(oldCursor)
	} else if len(rows) > 0 {
		m.table.SetCursor(len(rows) - 1)
	}

	return m
}

func processMatchesFilter(p *models.ProcessStats, filterStr string) bool {
	if filterStr == "" {
		return true
	}

	terms := strings.Fields(filterStr)
	for _, term := range terms {
		matched := false
		if strings.HasPrefix(term, "user:") || strings.HasPrefix(term, "@user:") {
			val := strings.TrimPrefix(term, "user:")
			val = strings.TrimPrefix(val, "@user:")
			if strings.Contains(strings.ToLower(p.User), val) {
				matched = true
			}
		} else if strings.HasPrefix(term, "cpu:>") || strings.HasPrefix(term, "@cpu:>") {
			valStr := strings.TrimPrefix(term, "cpu:>")
			valStr = strings.TrimPrefix(valStr, "@cpu:>")
			if val, err := strconv.ParseFloat(valStr, 64); err == nil {
				if p.CPUPercentage > val {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "cpu:<") || strings.HasPrefix(term, "@cpu:<") {
			valStr := strings.TrimPrefix(term, "cpu:<")
			valStr = strings.TrimPrefix(valStr, "@cpu:<")
			if val, err := strconv.ParseFloat(valStr, 64); err == nil {
				if p.CPUPercentage < val {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "mem:>") || strings.HasPrefix(term, "@mem:>") {
			valStr := strings.TrimPrefix(term, "mem:>")
			valStr = strings.TrimPrefix(valStr, "@mem:>")
			if val, err := strconv.ParseFloat(valStr, 64); err == nil {
				if p.MemPercentage > val {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "mem:<") || strings.HasPrefix(term, "@mem:<") {
			valStr := strings.TrimPrefix(term, "mem:<")
			valStr = strings.TrimPrefix(valStr, "@mem:<")
			if val, err := strconv.ParseFloat(valStr, 64); err == nil {
				if p.MemPercentage < val {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "mb:>") || strings.HasPrefix(term, "@mb:>") {
			valStr := strings.TrimPrefix(term, "mb:>")
			valStr = strings.TrimPrefix(valStr, "@mb:>")
			if val, err := strconv.ParseUint(valStr, 10, 64); err == nil {
				if p.MemBytes/1024/1024 > val {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "mb:<") || strings.HasPrefix(term, "@mb:<") {
			valStr := strings.TrimPrefix(term, "mb:<")
			valStr = strings.TrimPrefix(valStr, "@mb:<")
			if val, err := strconv.ParseUint(valStr, 10, 64); err == nil {
				if p.MemBytes/1024/1024 < val {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "pid:") || strings.HasPrefix(term, "@pid:") {
			valStr := strings.TrimPrefix(term, "pid:")
			valStr = strings.TrimPrefix(valStr, "@pid:")
			if val, err := strconv.Atoi(valStr); err == nil {
				if int32(val) == p.PID {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "sockets:>") || strings.HasPrefix(term, "@sockets:>") {
			valStr := strings.TrimPrefix(term, "sockets:>")
			valStr = strings.TrimPrefix(valStr, "@sockets:>")
			if val, err := strconv.Atoi(valStr); err == nil {
				if p.NumSockets > int32(val) {
					matched = true
				}
			}
		} else if strings.HasPrefix(term, "sockets:<") || strings.HasPrefix(term, "@sockets:<") {
			valStr := strings.TrimPrefix(term, "sockets:<")
			valStr = strings.TrimPrefix(valStr, "@sockets:<")
			if val, err := strconv.Atoi(valStr); err == nil {
				if p.NumSockets < int32(val) {
					matched = true
				}
			}
		} else {
			// Regular text search across Name and User
			if strings.Contains(strings.ToLower(p.Name), term) || strings.Contains(strings.ToLower(p.User), term) {
				matched = true
			}
		}

		if !matched {
			return false // AND logic: if any term fails, the process fails
		}
	}
	return true
}

func drawSparkline(data []float64, width int, height int, color string, explicitMax float64) string {
	if len(data) == 0 || width <= 0 || height <= 0 {
		return ""
	}

	startIdx := len(data) - width
	if startIdx < 0 {
		startIdx = 0
	}
	subset := data[startIdx:]

	padded := make([]float64, width)
	offset := width - len(subset)
	for i, val := range subset {
		padded[i+offset] = val
	}

	maxVal := explicitMax
	if maxVal <= 0.0 {
		for _, val := range subset {
			if val > maxVal {
				maxVal = val
			}
		}
		if maxVal == 0 {
			maxVal = 1.0
		}
	}

	var rows []string

	blocks := []string{" ", "\u2581", "\u2582", "\u2583", "\u2584", "\u2585", "\u2586", "\u2587", "\u2588"}

	for r := height - 1; r >= 0; r-- {
		rowStr := ""
		rowMin := (float64(r) / float64(height)) * maxVal
		rowMax := (float64(r+1) / float64(height)) * maxVal

		for _, val := range padded {
			if val <= rowMin {
				rowStr += " "
			} else if val >= rowMax {
				rowStr += "\u2588"
			} else {
				fraction := (val - rowMin) / (rowMax - rowMin)
				idx := int(math.Ceil(fraction * 8))
				if idx < 1 {
					idx = 1
				}
				if idx > 8 {
					idx = 8
				}
				rowStr += blocks[idx]
			}
		}
		rows = append(rows, lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(rowStr))
	}

	return strings.Join(rows, "\n")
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
	if m.fetchError != nil || (len(m.history) == 0 && !m.isReplayMode) {
		contentWidth := m.width - 4
		if contentWidth < 60 {
			contentWidth = 60
		}
		logo := logoStyle.Width(contentWidth).Render(watchtowerLogo)

		msg := ""
		if m.fetchError != nil {
			msg = fmt.Sprintf("\n\n[!] Error connecting to Daemon: %v\n\nIs the Watchtower daemon running in the background?\nRun 'watchtower daemon' to start it.", m.fetchError)
		} else {
			msg = "\n\n[~] Waiting for metrics from Daemon..."
		}

		msgStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("204")).Align(lipgloss.Center).Width(contentWidth)
		mainView := lipgloss.JoinVertical(lipgloss.Left, logo, msgStyle.Render(msg))

		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, mainView)
	}

	if len(m.history) == 0 || m.scrubIndex >= len(m.history) {
		return "\n [~] Waiting for offline metrics..."
	}

	snapshot := m.history[m.scrubIndex]

	// Popup rendering overlay
	if m.showPopup {
		exePath := m.selectedProcess.Exe
		if len(exePath) > m.width-20 && m.width > 20 {
			exePath = "..." + exePath[len(exePath)-(m.width-25):] // truncate based on terminal width
		} else if exePath == "" {
			exePath = "N/A"
		}

		boxWidth := m.width - 4
		if boxWidth < 60 {
			boxWidth = 60
		}

		boxHeight := m.height - 4
		if boxHeight < 20 {
			boxHeight = 20
		}

		popupBox := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("62")).
			Padding(1, 4).
			Width(boxWidth).
			Height(boxHeight)

		title := lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true).Render("PROCESS INSPECTOR")

		uptime := "N/A"
		if m.selectedProcess.CreateTime > 0 {
			uptimeDur := time.Since(time.UnixMilli(m.selectedProcess.CreateTime))
			uptime = uptimeDur.Round(time.Second).String()
		}

		cmdLine := m.selectedProcess.Cmdline
		maxCmdLen := boxWidth - 30 // Leave room for margins and label
		if maxCmdLen < 10 {
			maxCmdLen = 10
		}
		if len(cmdLine) > maxCmdLen {
			cmdLine = cmdLine[:maxCmdLen] + "..."
		}

		info := fmt.Sprintf("%s %s\n\n%s %d\n\n%s %s\n\n%s %s (PID: %d)\n\n%s %d\n\n%s %d\n\n%s %s\n\n%s %s\n\n%s %.2f%%\n\n%s %.2f%% (%d MB)\n\n%s %s\n\n%s %s\n\n%s %s\n\n%s %.2fs (User) / %.2fs (Sys)",
			titleStyle.Render("NAME:"), statStyle.Render(m.selectedProcess.Name),
			titleStyle.Render("PID:"), m.selectedProcess.PID,
			titleStyle.Render("USER:"), m.selectedProcess.User,
			titleStyle.Render("PARENT:"), statStyle.Render(m.selectedParentName), m.selectedProcess.PPID,
			titleStyle.Render("CHILDREN:"), m.selectedChildrenCount,
			titleStyle.Render("THREADS:"), m.selectedProcess.NumThreads,
			titleStyle.Render("SOCKETS:"), func() string {
				if m.selectedProcess.NumSockets == -1 {
					return "DISABLED"
				}
				if m.selectedProcess.NumTCPSockets == -1 {
					return fmt.Sprintf("%d", m.selectedProcess.NumSockets)
				}
				otherSockets := m.selectedProcess.NumSockets - (m.selectedProcess.NumTCPSockets + m.selectedProcess.NumUDPSockets + m.selectedProcess.NumUNIXSockets)
				if otherSockets < 0 {
					otherSockets = 0
				}
				return fmt.Sprintf("%d (TCP: %d, UDP: %d, UNIX: %d, Other: %d)",
					m.selectedProcess.NumSockets, m.selectedProcess.NumTCPSockets, m.selectedProcess.NumUDPSockets, m.selectedProcess.NumUNIXSockets, otherSockets)
			}(),
			titleStyle.Render("STATUS:"), m.selectedProcess.Status,
			titleStyle.Render("CPU USAGE:"), m.selectedProcess.CPUPercentage,
			titleStyle.Render("MEM USAGE:"), m.selectedProcess.MemPercentage, m.selectedProcess.MemBytes/1024/1024,
			titleStyle.Render("EXECUTABLE:"), exePath,
			titleStyle.Render("COMMAND:"), cmdLine,
			titleStyle.Render("WALL CLOCK (UPTIME):"), uptime,
			titleStyle.Render("CPU TIME:"), m.selectedProcess.CPUTimeUser, m.selectedProcess.CPUTimeSystem,
		)

		content := lipgloss.JoinVertical(lipgloss.Left, title, "", info)
		formBox := popupBox.Render(content)

		helpWidth := m.width - 4
		if helpWidth < 60 {
			helpWidth = 60
		}
		help := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).MarginTop(1).Width(helpWidth).Align(lipgloss.Center).Render("[Press ESC to return to Dashboard]")

		mainView := lipgloss.JoinVertical(lipgloss.Left, formBox, help)

		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, mainView)
	}

	contentWidth := m.width - 4
	if contentWidth < 60 {
		contentWidth = 60
	}

	var timeStr string
	currentBoxStyle := boxStyle
	if m.isReplayMode {
		timeStr = titleStyle.Render(fmt.Sprintf("[ OFFLINE REPLAY | %s ]", snapshot.Timestamp.Format("15:04:05")))
		currentBoxStyle = currentBoxStyle.BorderForeground(lipgloss.Color("205")) // Pink border for replay
	} else if m.isPaused {
		timeStr = titleStyle.Render(fmt.Sprintf("[ TIME TRAVEL | PAUSED | %s ]", snapshot.Timestamp.Format("15:04:05")))
		currentBoxStyle = currentBoxStyle.BorderForeground(lipgloss.Color("220")) // Yellow border for time travel
	} else {
		timeStr = titleStyle.Render(fmt.Sprintf("[ LIVE | %s ]", snapshot.Timestamp.Format("15:04:05")))
		currentBoxStyle = currentBoxStyle.BorderForeground(lipgloss.Color("240")) // Grey border for live
	}

	// Extract history arrays for sparklines
	var cpuHist []float64
	var memHist []float64
	var txHist []float64
	var rxHist []float64

	for i, h := range m.history {
		cpuHist = append(cpuHist, h.TotalCPUPercentage)
		memHist = append(memHist, h.TotalMemoryPercentage)

		if i > 0 {
			prev := m.history[i-1]
			deltaT := h.Timestamp.Sub(prev.Timestamp).Seconds()
			if deltaT > 0 {
				txHist = append(txHist, float64(h.NetBytesSent-prev.NetBytesSent)/deltaT)
				rxHist = append(rxHist, float64(h.NetBytesRecv-prev.NetBytesRecv)/deltaT)
			} else {
				txHist = append(txHist, 0)
				rxHist = append(rxHist, 0)
			}
		} else {
			txHist = append(txHist, 0)
			rxHist = append(rxHist, 0)
		}
	}

	// 1. Search Bar (Full width)
	searchBox := currentBoxStyle.Width(contentWidth).Render(fmt.Sprintf(" %s %s", titleStyle.Render("[/] SEARCH:"), m.searchInput.View()))

	// 2. Sidebar (Fixed 35 chars)
	sidebarWidth := 35
	sparkWidth := sidebarWidth - 4

	netBoxStyle := currentBoxStyle.Width(sparkWidth).Padding(0, 0)
	innerSparkWidth := sparkWidth - 2

	cpuSpark := drawSparkline(cpuHist, innerSparkWidth, 3, "205", 100.0)
	memSpark := drawSparkline(memHist, innerSparkWidth, 3, "36", 100.0)
	
	cpuContent := fmt.Sprintf("%s %.1f%%\n%s", titleStyle.Render("CPU:"), snapshot.TotalCPUPercentage, cpuSpark)
	memContent := fmt.Sprintf("%s %.1f%%\n%s", titleStyle.Render("MEM:"), snapshot.TotalMemoryPercentage, memSpark)
	
	cpuBox := netBoxStyle.Render(cpuContent)
	memBox := netBoxStyle.Render(memContent)

	var txRate, rxRate float64
	if len(m.history) >= 2 {
		curr := m.history[len(m.history)-1]
		prev := m.history[len(m.history)-2]
		deltaT := curr.Timestamp.Sub(prev.Timestamp).Seconds()
		if deltaT > 0 {
			txRate = float64(curr.NetBytesSent-prev.NetBytesSent) / deltaT
			rxRate = float64(curr.NetBytesRecv-prev.NetBytesRecv) / deltaT
		}
	}

	txSpark := drawSparkline(txHist, innerSparkWidth, 1, "117", 0.0)
	rxSpark := drawSparkline(rxHist, innerSparkWidth, 1, "42", 0.0)

	txContent := fmt.Sprintf("%s %s/s\n%s", statStyle.Render("TX:"), formatBytes(txRate), txSpark)
	rxContent := fmt.Sprintf("%s %s/s\n%s", statStyle.Render("RX:"), formatBytes(rxRate), rxSpark)

	txBox := netBoxStyle.Render(txContent)
	rxBox := netBoxStyle.Render(rxContent)

	sidebarContent := fmt.Sprintf("%s\n%s\n\n%s\n%s\n%s\n\n",
		cpuBox, memBox,
		titleStyle.Render("NETWORK:"), txBox, rxBox,
	)

	// Sort disks alphabetically by mountpoint for consistent UI rendering
	sort.Slice(snapshot.Disks, func(i, j int) bool {
		return snapshot.Disks[i].Mountpoint < snapshot.Disks[j].Mountpoint
	})

	for _, d := range snapshot.Disks {
		diskLabel := "DISK (" + d.Mountpoint + ")"
		if d.Mountpoint == "/" {
			diskLabel = "SYSTEM DISK (/)"
		}
		
		usedBytes := float64(d.TotalBytes - d.FreeBytes)
		totalBytes := float64(d.TotalBytes)
		usageStr := fmt.Sprintf("%.1f%% (%s / %s)", d.UsedPercent, formatBytes(usedBytes), formatBytes(totalBytes))
		
		diskBar := drawProgressBar(d.UsedPercent, sparkWidth-2, "208")
		diskBar = fmt.Sprintf("[%s]", diskBar)
		sidebarContent += fmt.Sprintf("%s  %s\n%s\n\n", titleStyle.Render(diskLabel+":"), usageStr, diskBar)
	}

	// Top 5 Hogs
	topHogs := ""
	limit := 5
	if len(snapshot.Processes) < 5 {
		limit = len(snapshot.Processes)
	}
	for i := 0; i < limit; i++ {
		p := snapshot.Processes[i]
		name := p.Name
		maxNameLen := sidebarWidth - 20
		if maxNameLen < 5 {
			maxNameLen = 5
		}
		if len(name) > maxNameLen {
			name = name[:maxNameLen-3] + "..."
		}
		topHogs += fmt.Sprintf("%d. %s [%.0f%%C | %.0f%%M]\n", i+1, name, p.CPUPercentage, p.MemPercentage)
	}

	sidebarContent += "\n" + titleStyle.Render("TOP 5 PROCESSES:") + "\n" + topHogs

	sidebarBox := currentBoxStyle.Width(sidebarWidth).Height(m.table.Height() + 2).Render(sidebarContent)

	// 3. Process Table (Fill the exact remaining width so it aligns perfectly with searchBox)
	tableBox := currentBoxStyle.Width(contentWidth - sidebarWidth - 2).Render(m.table.View())

	// 4. Middle Panel (Join Sidebar + Table)
	middlePanel := lipgloss.JoinHorizontal(lipgloss.Top, sidebarBox, tableBox)

	// 5. Footer (Help & Time)
	var helpText string
	if m.isSorting {
		helpText = "[0] DEFAULT  [1] PID  [2] NAME  [3] CPU  [4] MEM%  [5] MB  [6] SOCKETS  [Esc] CANCEL"
	} else if m.searchInput.Focused() {
		helpText = "[Enter/Down] APPLY FILTER  •  [Esc] CLEAR SEARCH  •  [Tab] CHANGE VIEW"
	} else {
		helpText = "[Up/Down/j/k] NAVIGATE  •  [Enter] INSPECT  •  [/] SEARCH  •  [s] SORT  •  [Tab] CHANGE VIEW  •  [p] PAUSE  •  [<-/->] SCRUB"
	}
	help := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render(helpText)

	footerText := fmt.Sprintf("%s    %s", help, timeStr)
	footer := lipgloss.NewStyle().MarginTop(1).Width(contentWidth).Align(lipgloss.Center).Render(footerText)

	// Combine all vertically
	mainView := lipgloss.JoinVertical(lipgloss.Left, searchBox, middlePanel, footer)

	// Center the entire layout in the terminal
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, mainView)
}

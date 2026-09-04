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

const watchhogLogo = `
██     ██   █████   ████████   ██████  ██   ██  ██   ██   ██████    ██████ 
██     ██  ██   ██     ██     ██       ██   ██  ██   ██  ██    ██  ██      
██  █  ██  ███████     ██     ██       ███████  ███████  ██    ██  ██   ███
██ ███ ██  ██   ██     ██     ██       ██   ██  ██   ██  ██    ██  ██    ██
 ███ ███   ██   ██     ██      ██████  ██   ██  ██   ██   ██████    ██████ 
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
	showTree              bool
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
	s.Header = lipgloss.NewStyle().
		Bold(true).
		Padding(0, 1).
		Border(lipgloss.NormalBorder(), false, false, true, false).
		BorderForeground(lipgloss.Color("240"))
	s.Cell = lipgloss.NewStyle().Padding(0, 1)
	s.Selected = lipgloss.NewStyle().Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57"))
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
	m = m.applyLayout()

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
		dataDir, _ := models.DataDir()
		historyPath := filepath.Join(dataDir, "history.jsonl")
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
		m = m.applyLayout()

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

		if !m.searchInput.Focused() && !m.showPopup && m.table.Focused() {
			switch msg.String() {
			case "s":
				m.isSorting = true
				return m, nil
			case "t":
				m.showTree = !m.showTree
				m = m.updateTable()
				return m, nil
			}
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

func (m DashboardModel) applyLayout() DashboardModel {
	socketsOff := false
	if len(m.history) > 0 && m.scrubIndex < len(m.history) {
		procs := m.history[m.scrubIndex].Processes
		if len(procs) > 0 && procs[0].NumSockets == -1 {
			socketsOff = true
		}
	}
	l := computeDashLayout(m.width, m.height, socketsOff)
	m.table.SetHeight(l.tableHeight)
	m.table.SetColumns(l.columns)
	inner := l.tableWidth - boxChrome
	if inner < 8 {
		inner = 8
	}
	m.table.SetWidth(inner)
	searchWidth := l.contentWidth - 18
	if searchWidth < 8 {
		searchWidth = 8
	}
	m.searchInput.Width = searchWidth
	return m
}

func (m DashboardModel) updateTable() DashboardModel {
	m = m.applyLayout()
	if len(m.history) == 0 || m.scrubIndex >= len(m.history) {
		return m
	}

	snapshot := m.history[m.scrubIndex]

	oldCursor := m.table.Cursor()
	filter := strings.ToLower(m.searchInput.Value())

	// 1. Filter processes and build map
	processMap := make(map[int32]*models.ProcessStats)
	for i := range snapshot.Processes {
		p := &snapshot.Processes[i]
		if !processMatchesFilter(p, filter) {
			continue
		}
		processMap[p.PID] = p
	}

	less := func(a, b *models.ProcessStats) bool {
		return processLess(a, b, m.sortMode)
	}

	sortPIDs := func(pids []int32) {
		sort.SliceStable(pids, func(i, j int) bool {
			return less(processMap[pids[i]], processMap[pids[j]])
		})
	}

	var rows []table.Row
	cols := m.table.Columns()
	appendRow := func(p *models.ProcessStats, name string) {
		rows = append(rows, processRow(p, name, cols))
	}

	if m.showTree {
		children := make(map[int32][]int32)
		var roots []int32
		for pid, p := range processMap {
			if _, exists := processMap[p.PPID]; exists && p.PPID != pid {
				children[p.PPID] = append(children[p.PPID], pid)
			} else {
				roots = append(roots, pid)
			}
		}
		sortPIDs(roots)
		for pid, childPids := range children {
			sortPIDs(childPids)
			children[pid] = childPids
		}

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
			appendRow(p, prefix+treeChar+p.Name)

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
	} else {
		pids := make([]int32, 0, len(processMap))
		for pid := range processMap {
			pids = append(pids, pid)
		}
		sortPIDs(pids)
		for _, pid := range pids {
			p := processMap[pid]
			appendRow(p, p.Name)
		}
	}

	m.table.SetRows(rows)

	if oldCursor < len(rows) {
		m.table.SetCursor(oldCursor)
	} else if len(rows) > 0 {
		m.table.SetCursor(len(rows) - 1)
	}

	return m
}

func processLess(a, b *models.ProcessStats, sortMode int) bool {
	switch sortMode {
	case 1:
		return a.PID < b.PID
	case 2:
		an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if an == bn {
			return a.PID < b.PID
		}
		return an < bn
	case 4:
		if a.MemPercentage == b.MemPercentage {
			return a.PID < b.PID
		}
		return a.MemPercentage > b.MemPercentage
	case 5:
		if a.MemBytes == b.MemBytes {
			return a.PID < b.PID
		}
		return a.MemBytes > b.MemBytes
	case 6:
		if a.NumSockets == b.NumSockets {
			return a.PID < b.PID
		}
		return a.NumSockets > b.NumSockets
	default:
		// 0 DEFAULT and 3 CPU: hottest first, then memory, then PID.
		if a.CPUPercentage == b.CPUPercentage {
			if a.MemBytes == b.MemBytes {
				return a.PID < b.PID
			}
			return a.MemBytes > b.MemBytes
		}
		return a.CPUPercentage > b.CPUPercentage
	}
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
	socketsOff := false
	if len(m.history) > 0 && m.scrubIndex < len(m.history) {
		procs := m.history[m.scrubIndex].Processes
		if len(procs) > 0 && procs[0].NumSockets == -1 {
			socketsOff = true
		}
	}
	l := computeDashLayout(m.width, m.height, socketsOff)

	if m.fetchError != nil || (len(m.history) == 0 && !m.isReplayMode) {
		brand := renderBrand(l.contentWidth)
		msg := ""
		if m.fetchError != nil {
			msg = fmt.Sprintf("\n[!] Error connecting to Daemon: %v\n\nIs the WatchHog daemon running?\nRun 'watchhog daemon' to start it.", m.fetchError)
		} else {
			msg = "\n[~] Waiting for metrics from Daemon..."
		}
		msgStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("204")).Align(lipgloss.Center).Width(l.contentWidth).MaxWidth(l.contentWidth)
		mainView := lipgloss.JoinVertical(lipgloss.Left, brand, msgStyle.Render(msg))
		return clampView(mainView, m.width, m.height)
	}

	if len(m.history) == 0 || m.scrubIndex >= len(m.history) {
		return "\n [~] Waiting for offline metrics..."
	}

	snapshot := m.history[m.scrubIndex]

	// Popup rendering overlay
	if m.showPopup {
		boxWidth := m.width
		if boxWidth < 20 {
			boxWidth = 20
		}
		help := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Width(boxWidth).Align(lipgloss.Center).Render("[ESC] back")
		boxHeight := m.height - lipgloss.Height(help) - 1
		if boxHeight < 8 {
			boxHeight = 8
		}

		innerW := boxWidth - boxBorder - 8 // padding (1, 4)
		if innerW < 10 {
			innerW = 10
		}

		exePath := m.selectedProcess.Exe
		if exePath == "" {
			exePath = "N/A"
		} else if len(exePath) > innerW {
			exePath = "..." + exePath[len(exePath)-(innerW-3):]
		}

		title := lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true).Render("PROCESS INSPECTOR")

		uptime := "N/A"
		if m.selectedProcess.CreateTime > 0 {
			uptimeDur := time.Since(time.UnixMilli(m.selectedProcess.CreateTime))
			uptime = uptimeDur.Round(time.Second).String()
		}

		cmdLine := m.selectedProcess.Cmdline
		maxCmdLen := innerW - 10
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
		frame := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("62")).
			Padding(1, 4)
		formBox := outerBox(frame, content, boxWidth, boxHeight)
		mainView := lipgloss.JoinVertical(lipgloss.Left, formBox, "", help)
		return clampView(mainView, m.width, m.height)
	}

	contentWidth := l.contentWidth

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

	// 1. Search Bar (Full width)
	searchLabel := "[/] SEARCH:"
	if l.compact {
		searchLabel = "[/]"
	}
	searchBox := outerBox(currentBoxStyle, fmt.Sprintf(" %s %s", titleStyle.Render(searchLabel), m.searchInput.View()), contentWidth, 0)
	footerText := dashboardFooter(m, contentWidth, timeStr)
	footer := lipgloss.NewStyle().Width(contentWidth).Align(lipgloss.Center).Render(footerText)

	remain := m.height - lipgloss.Height(searchBox) - lipgloss.Height(footer) - 1 // 1 = gap above footer
	if remain < 5 {
		remain = 5
	}
	// SetHeight is pre-extra-newline; the table then sits inside a 2-row border.
	m.table.SetHeight(remain - tableBoxVChrome - tableViewExtra)

	tableBox := outerBox(currentBoxStyle, m.table.View(), l.tableWidth, remain)

	var middlePanel string
	if l.showSidebar {
		sidebarWidth := l.sidebarWidth
		sparkOuter := sidebarWidth - boxChrome
		if sparkOuter < 10 {
			sparkOuter = 10
		}
		sparkInner := sparkOuter - boxBorder
		if sparkInner < 8 {
			sparkInner = 8
		}
		sparkStyle := currentBoxStyle.Padding(0, 0)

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

		cpuSpark := drawSparkline(cpuHist, sparkInner, 3, "205", 100.0)
		memSpark := drawSparkline(memHist, sparkInner, 3, "36", 100.0)
		cpuBox := outerBox(sparkStyle, fmt.Sprintf("%s %.1f%%\n%s", titleStyle.Render("CPU:"), snapshot.TotalCPUPercentage, cpuSpark), sparkOuter, 0)
		memBox := outerBox(sparkStyle, fmt.Sprintf("%s %.1f%%\n%s", titleStyle.Render("MEM:"), snapshot.TotalMemoryPercentage, memSpark), sparkOuter, 0)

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

		txSpark := drawSparkline(txHist, sparkInner, 1, "117", 0.0)
		rxSpark := drawSparkline(rxHist, sparkInner, 1, "42", 0.0)
		txBox := outerBox(sparkStyle, fmt.Sprintf("%s %s/s\n%s", statStyle.Render("TX:"), formatBytes(txRate), txSpark), sparkOuter, 0)
		rxBox := outerBox(sparkStyle, fmt.Sprintf("%s %s/s\n%s", statStyle.Render("RX:"), formatBytes(rxRate), rxSpark), sparkOuter, 0)

		sidebarContent := fmt.Sprintf("%s\n%s\n\n%s\n%s\n%s\n\n",
			cpuBox, memBox,
			titleStyle.Render("NETWORK:"), txBox, rxBox,
		)

		sort.Slice(snapshot.Disks, func(i, j int) bool {
			return snapshot.Disks[i].Mountpoint < snapshot.Disks[j].Mountpoint
		})

		barWidth := sparkInner
		if barWidth < 4 {
			barWidth = 4
		}
		for _, d := range snapshot.Disks {
			diskLabel := "DISK (" + d.Mountpoint + ")"
			if d.Mountpoint == "/" {
				diskLabel = "SYSTEM DISK (/)"
			}
			usedBytes := float64(d.TotalBytes - d.FreeBytes)
			totalBytes := float64(d.TotalBytes)
			usageStr := fmt.Sprintf("%.0f%% %s/%s", d.UsedPercent, formatBytes(usedBytes), formatBytes(totalBytes))
			diskBar := fmt.Sprintf("[%s]", drawProgressBar(d.UsedPercent, barWidth, "208"))
			sidebarContent += fmt.Sprintf("%s\n%s\n%s\n\n", titleStyle.Render(diskLabel), usageStr, diskBar)
		}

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

		sidebarBox := outerBox(currentBoxStyle, sidebarContent, sidebarWidth, remain)
		middlePanel = lipgloss.JoinHorizontal(lipgloss.Top, sidebarBox, tableBox)
	} else {
		middlePanel = tableBox
	}

	mainView := lipgloss.JoinVertical(lipgloss.Left, searchBox, middlePanel, "", footer)
	return clampView(mainView, m.width, m.height)
}

func renderBrand(width int) string {
	if width < 72 {
		return logoStyle.Width(width).MaxWidth(width).Render("WatchHog")
	}
	return logoStyle.Width(width).MaxWidth(width).Render(watchhogLogo)
}

func dashboardFooter(m DashboardModel, width int, timeStr string) string {
	treeHint := "[t] TREE"
	if m.showTree {
		treeHint = "[t] FLAT"
	}
	helpStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("240"))

	var options []string
	switch {
	case m.isSorting:
		options = []string{
			"[0] DEFAULT  [1] PID  [2] NAME  [3] CPU  [4] MEM%  [5] MB  [6] SOCKETS  [Esc] CANCEL",
			"[0]DEF [1]PID [2]NAME [3]CPU [4]MEM [5]MB [6]SOCK [Esc]",
			"[0-6] sort  [Esc]",
		}
	case m.searchInput.Focused():
		options = []string{
			"[Enter/Down] APPLY FILTER  •  [Esc] CLEAR SEARCH  •  [Tab] CHANGE VIEW",
			"[Enter] APPLY  [Esc] CLEAR  [Tab]",
		}
	default:
		options = []string{
			"[↑↓] NAV  [Enter] INSPECT  [/] [s] SORT  " + treeHint + "  [p] PAUSE  [←→] SCRUB  [Tab]  [Q]",
			"[↑↓] [/] [s] " + treeHint + " [p] [Enter] [Tab] [Q]",
			"[↑↓] [s] " + treeHint + " [p] [Tab] [Q]",
		}
	}

	for _, help := range options {
		line := helpStyle.Render(help) + "  " + timeStr
		if lipgloss.Width(line) <= width {
			return line
		}
	}
	shortest := options[len(options)-1]
	helpLine := helpStyle.Render(shortest)
	if lipgloss.Width(helpLine) <= width {
		return helpLine + "\n" + timeStr
	}
	return helpLine
}

func clampView(view string, width, height int) string {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	return lipgloss.NewStyle().MaxWidth(width).MaxHeight(height).Render(view)
}

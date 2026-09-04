package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"watchtower/internal/models"
)

func TestDashboardUpdate(t *testing.T) {
	baseSnapshot := models.ResourceSnapshot{
		Timestamp: time.Now(),
		Processes: []models.ProcessStats{
			{PID: 1, Name: "init", CPUPercentage: 1.0, MemBytes: 1024},
			{PID: 2, Name: "malicious\x00process", CPUPercentage: 99.0, MemBytes: 2048, PPID: 1},
		},
	}

	tests := []struct {
		name       string
		setup      func(m *DashboardModel)
		msgs       []tea.Msg
		assertions func(t *testing.T, m DashboardModel)
	}{
		{
			name: "core logic: ingest valid metric snapshot",
			setup: func(m *DashboardModel) {
				m.isPaused = false
			},
			msgs: []tea.Msg{
				metricsReceivedMsg{snapshot: baseSnapshot},
			},
			assertions: func(t *testing.T, m DashboardModel) {
				if len(m.history) != 1 {
					t.Fatalf("expected 1 snapshot in history, got %d", len(m.history))
				}
				if m.scrubIndex != 0 {
					t.Fatalf("expected scrubIndex 0, got %d", m.scrubIndex)
				}
			},
		},
		{
			name: "security: handle malicious ANSI/control characters in search input without panic",
			setup: func(m *DashboardModel) {
				m.history = append(m.history, baseSnapshot)
				m.scrubIndex = 0
			},
			msgs: []tea.Msg{
				tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")},
				tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\x1b[31;1mboom\x00\x08")},
			},
			assertions: func(t *testing.T, m DashboardModel) {
				if !m.searchInput.Focused() {
					t.Fatal("expected search input to be focused")
				}
			},
		},
		{
			name: "security: prevent out-of-bounds scrub index panics on rapid keypresses",
			setup: func(m *DashboardModel) {
				m.history = append(m.history, baseSnapshot)
				m.isPaused = true
			},
			msgs: []tea.Msg{
				tea.KeyMsg{Type: tea.KeyLeft},
				tea.KeyMsg{Type: tea.KeyLeft},
				tea.KeyMsg{Type: tea.KeyRight},
				tea.KeyMsg{Type: tea.KeyRight},
			},
			assertions: func(t *testing.T, m DashboardModel) {
				if m.scrubIndex < 0 || m.scrubIndex >= len(m.history) {
					t.Fatalf("scrubIndex out of bounds: %d", m.scrubIndex)
				}
			},
		},
		{
			name: "ui flow: open and escape popup details cleanly",
			setup: func(m *DashboardModel) {
				m.history = append(m.history, baseSnapshot)
				m.scrubIndex = 0
				*m = m.updateTable()
				m.table.SetCursor(0)
			},
			msgs: []tea.Msg{
				tea.KeyMsg{Type: tea.KeyEnter},
				tea.KeyMsg{Type: tea.KeyEsc},
			},
			assertions: func(t *testing.T, m DashboardModel) {
				if m.showPopup {
					t.Fatal("expected popup to be closed after hitting escape")
				}
				if !m.table.Focused() {
					t.Fatal("expected table to regain focus")
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := NewDashboardModel(9099, "dummy.jsonl")
			m.isReplayMode = false
			m.fetchError = nil
			m.history = []models.ResourceSnapshot{}

			if tc.setup != nil {
				tc.setup(&m)
			}

			updated := m
			for _, msg := range tc.msgs {
				updated, _ = updated.Update(msg)
			}

			tc.assertions(t, updated)
		})
	}
}

func TestProcessMatchesFilter(t *testing.T) {
	// Tests the Advanced Search Engine operators and implicit AND stacking logic
	p := &models.ProcessStats{
		Name:          "chrome",
		User:          "root",
		PID:           1234,
		CPUPercentage: 45.5,
		MemPercentage: 12.0,
		MemBytes:      500 * 1024 * 1024, // 500 MB
		NumSockets:    150,
	}

	tests := []struct {
		name     string
		filter   string
		expected bool
	}{
		{"empty filter", "", true},
		{"fuzzy name match", "chrom", true},
		{"fuzzy name mismatch", "firefox", false},
		{"fuzzy user match", "roo", true},

		{"exact user match", "@user:root", true},
		{"exact user mismatch", "@user:suraj", false},

		{"cpu greater true", "@cpu:>40", true},
		{"cpu greater false", "@cpu:>50", false},
		{"cpu less true", "@cpu:<50", true},
		{"cpu less false", "@cpu:<40", false},

		{"mem greater true", "@mem:>10", true},
		{"mem greater false", "@mem:>20", false},
		{"mem less true", "@mem:<15", true},
		{"mem less false", "@mem:<10", false},

		{"mb greater true", "@mb:>400", true},
		{"mb greater false", "@mb:>600", false},
		{"mb less true", "@mb:<600", true},
		{"mb less false", "@mb:<400", false},

		{"exact pid match", "@pid:1234", true},
		{"exact pid mismatch", "@pid:999", false},

		{"sockets greater true", "@sockets:>100", true},
		{"sockets greater false", "@sockets:>200", false},
		{"sockets less true", "@sockets:<200", true},
		{"sockets less false", "@sockets:<100", false},
		{"sockets massive value panic check", "@sockets:>9999999999999999999999", false}, // Security: Ensure integer overflow in parser doesn't panic

		{"stacking AND logic true", "@user:root @cpu:>40 chrom", true},
		{"stacking AND logic false", "@user:root @cpu:>50 chrom", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := processMatchesFilter(p, tt.filter)
			if result != tt.expected {
				t.Errorf("filter '%s' expected %v, got %v", tt.filter, tt.expected, result)
			}
		})
	}
}

func TestProcessTableColumns_FitsInnerWidth(t *testing.T) {
	for _, inner := range []int{20, 32, 48, 80, 120} {
		cols := processTableColumns(inner, false)
		used := columnWidthSum(cols) + cellPad*len(cols)
		if used > inner {
			t.Fatalf("inner %d: columns+padding use %d", inner, used)
		}
		if len(cols) < 2 {
			t.Fatalf("inner %d: expected at least PID and NAME, got %d cols", inner, len(cols))
		}
	}
	narrow := processTableColumns(28, false)
	for _, c := range narrow {
		if c.Title == "SOCK" || c.Title == "USER" {
			t.Fatalf("narrow table should drop optional columns, still has %s", c.Title)
		}
	}
}

func TestComputeDashLayout_TableFitsVertically(t *testing.T) {
	height := 24
	l := computeDashLayout(120, height, false)
	// SetHeight includes the table header; box + search + app header + footer must still fit.
	if l.tableHeight >= height {
		t.Fatalf("tableHeight %d leaves no room for chrome in height %d", l.tableHeight, height)
	}
}

func TestComputeDashLayout_HidesSidebarOnNarrowScreens(t *testing.T) {
	narrow := computeDashLayout(70, 24, false)
	if narrow.showSidebar {
		t.Fatal("expected sidebar hidden at 70 columns")
	}
	if narrow.tableWidth > 70 {
		t.Fatalf("table width %d exceeds terminal 70", narrow.tableWidth)
	}

	wide := computeDashLayout(140, 40, false)
	if !wide.showSidebar {
		t.Fatal("expected sidebar on a 140-column terminal")
	}
}

func TestDashboardFooter_DoesNotExceedWidth(t *testing.T) {
	m := NewDashboardModel(9099, "")
	for _, width := range []int{40, 60, 80, 100, 120} {
		out := dashboardFooter(m, width, "[ LIVE | 14:20:00 ]")
		for _, line := range strings.Split(out, "\n") {
			if lipgloss.Width(line) > width {
				t.Fatalf("footer line width %d exceeds %d: %q", lipgloss.Width(line), width, line)
			}
		}
	}
}

func TestDashboardUpdate_SortingLogic(t *testing.T) {
	m := NewDashboardModel(9099, "dummy.jsonl")
	m.table.Focus()

	// Test activating sort menu
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	if !m.isSorting {
		t.Fatal("expected isSorting to be true after pressing 's'")
	}

	// Test escaping sort menu
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.isSorting {
		t.Fatal("expected isSorting to be false after pressing esc")
	}

	// Re-activate and test setting sort mode
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'3'}})

	if m.isSorting {
		t.Fatal("expected isSorting to be false after selecting a mode")
	}
	if m.sortMode != 3 {
		t.Fatalf("expected sortMode to be 3, got %d", m.sortMode)
	}
}

func TestDashboard_DefaultSortIsFlatHottestFirst(t *testing.T) {
	m := NewDashboardModel(9099, "")
	m.history = []models.ResourceSnapshot{{
		Processes: []models.ProcessStats{
			{PID: 1, Name: "systemd", CPUPercentage: 0.2, MemBytes: 8 * 1024 * 1024},
			{PID: 50, PPID: 1, Name: "idle", CPUPercentage: 0.0, MemBytes: 1 * 1024 * 1024},
			{PID: 100, PPID: 1, Name: "chrome", CPUPercentage: 80.0, MemBytes: 200 * 1024 * 1024},
		},
	}}
	m.scrubIndex = 0
	m.sortMode = 0
	m = m.updateTable()

	rows := m.table.Rows()
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0][0] != "100" || rows[0][2] != "chrome" {
		t.Fatalf("default sort should put hottest child first, got pid=%s name=%s", rows[0][0], rows[0][2])
	}
	if strings.Contains(rows[0][2], "├──") || strings.Contains(rows[0][2], "└──") {
		t.Fatalf("default sort should be flat, got tree prefix in %q", rows[0][2])
	}
}

func TestDashboard_CPUSortIsFlatHottestFirst(t *testing.T) {
	m := NewDashboardModel(9099, "")
	m.history = []models.ResourceSnapshot{{
		Processes: []models.ProcessStats{
			{PID: 1, Name: "systemd", CPUPercentage: 1.0, MemBytes: 8 * 1024 * 1024},
			{PID: 200, PPID: 1, Name: "hog", CPUPercentage: 55.0, MemBytes: 10 * 1024 * 1024},
			{PID: 201, PPID: 200, Name: "hog-worker", CPUPercentage: 40.0, MemBytes: 10 * 1024 * 1024},
		},
	}}
	m.scrubIndex = 0
	m.sortMode = 3
	m = m.updateTable()

	rows := m.table.Rows()
	if rows[0][2] != "hog" || rows[1][2] != "hog-worker" {
		t.Fatalf("CPU sort should be flat hottest-first, got %s then %s", rows[0][2], rows[1][2])
	}
}

func TestDashboard_TTogglesTreeAndKeepsSort(t *testing.T) {
	m := NewDashboardModel(9099, "")
	m.table.Focus()
	m.history = []models.ResourceSnapshot{{
		Processes: []models.ProcessStats{
			{PID: 1, Name: "systemd", CPUPercentage: 0.2, MemBytes: 8 * 1024 * 1024},
			{PID: 50, PPID: 1, Name: "idle", CPUPercentage: 0.0, MemBytes: 1 * 1024 * 1024},
			{PID: 100, PPID: 1, Name: "chrome", CPUPercentage: 80.0, MemBytes: 200 * 1024 * 1024},
		},
	}}
	m.scrubIndex = 0
	m.sortMode = 3
	m = m.updateTable()

	flat := m.table.Rows()
	if flat[0][2] != "chrome" {
		t.Fatalf("flat CPU list should start with chrome, got %q", flat[0][2])
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if !m.showTree {
		t.Fatal("expected showTree after pressing t")
	}
	tree := m.table.Rows()
	if tree[0][2] != "systemd" {
		t.Fatalf("tree should start at the parent, got %q", tree[0][2])
	}
	if !strings.Contains(tree[1][2], "chrome") {
		t.Fatalf("hottest child should be first under the parent, got %q then %q", tree[1][2], tree[2][2])
	}
	if !strings.Contains(tree[1][2], "└──") && !strings.Contains(tree[1][2], "├──") {
		t.Fatalf("tree view should indent children, got %q", tree[1][2])
	}

	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if m.showTree {
		t.Fatal("expected flat list after pressing t again")
	}
	again := m.table.Rows()
	if again[0][2] != "chrome" {
		t.Fatalf("toggling back should restore the sorted flat list, got %q", again[0][2])
	}
}

func TestDashboard_PIDSortIsFlatUnlessTree(t *testing.T) {
	m := NewDashboardModel(9099, "")
	m.history = []models.ResourceSnapshot{{
		Processes: []models.ProcessStats{
			{PID: 1, Name: "systemd", CPUPercentage: 0.1, MemBytes: 8 * 1024 * 1024},
			{PID: 100, PPID: 1, Name: "chrome", CPUPercentage: 80.0, MemBytes: 200 * 1024 * 1024},
		},
	}}
	m.scrubIndex = 0
	m.sortMode = 1
	m = m.updateTable()

	rows := m.table.Rows()
	if rows[0][0] != "1" || rows[1][0] != "100" {
		t.Fatalf("PID sort should be a flat PID order, got %s then %s", rows[0][0], rows[1][0])
	}
	if strings.Contains(rows[1][2], "└──") || strings.Contains(rows[1][2], "├──") {
		t.Fatalf("PID sort should not force the tree, got %q", rows[1][2])
	}
}

func TestOuterBox_KeepsBordersAndExactSize(t *testing.T) {
	style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	out := outerBox(style, "hello\nworld", 20, 6)
	if w := lipgloss.Width(out); w != 20 {
		t.Fatalf("width %d want 20", w)
	}
	if h := lipgloss.Height(out); h != 6 {
		t.Fatalf("height %d want 6", h)
	}
	lines := strings.Split(ansi.Strip(out), "\n")
	if !strings.HasPrefix(lines[0], "╭") || !strings.HasSuffix(lines[0], "╮") {
		t.Fatalf("missing top-right border: %q", lines[0])
	}
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "╰") || !strings.HasSuffix(last, "╯") {
		t.Fatalf("missing bottom-right border: %q", last)
	}
}

func TestDashboardView_FitsTerminal(t *testing.T) {
	snap := models.ResourceSnapshot{
		Timestamp:             time.Now(),
		TotalCPUPercentage:    12.5,
		TotalMemoryPercentage: 40,
		Processes: []models.ProcessStats{
			{PID: 1, Name: "systemd", User: "root", CPUPercentage: 1, MemPercentage: 0.5, MemBytes: 8 * 1024 * 1024},
			{PID: 100, PPID: 1, Name: "chrome", User: "surajsarkar", CPUPercentage: 40, MemPercentage: 3, MemBytes: 200 * 1024 * 1024},
		},
		Disks: []models.DiskStats{
			{Mountpoint: "/", UsedPercent: 41, FreeBytes: 200e9, TotalBytes: 400e9},
			{Mountpoint: "/run", UsedPercent: 1, FreeBytes: 2e9, TotalBytes: 2e9},
		},
	}

	sizes := [][2]int{{80, 24}, {90, 28}, {100, 30}, {110, 24}, {140, 40}, {180, 50}}
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		m := NewDashboardModel(9099, "")
		m.fetchError = nil
		m.history = []models.ResourceSnapshot{snap}
		m.scrubIndex = 0
		m.width = w
		m.height = h
		m = m.updateTable()

		view := m.View()
		if got := lipgloss.Width(view); got > w {
			t.Errorf("%dx%d: view width %d exceeds terminal", w, h, got)
		}
		if got := lipgloss.Height(view); got > h {
			t.Errorf("%dx%d: view height %d exceeds terminal", w, h, got)
		}
		if strings.Contains(view, "Switch Views") {
			t.Errorf("%dx%d: purple app header should not render", w, h)
		}
		if !strings.Contains(view, "LIVE") {
			t.Errorf("%dx%d: footer missing", w, h)
		}

		lines := strings.Split(ansi.Strip(view), "\n")
		if len(lines) == 0 {
			t.Errorf("%dx%d: empty view", w, h)
			continue
		}
		top := lines[0]
		if !strings.HasPrefix(strings.TrimSpace(top), "╭") || !strings.HasSuffix(strings.TrimRight(top, " "), "╮") {
			t.Errorf("%dx%d: search box missing right border: %q", w, h, top)
		}

		var bottomBorders []int
		for i, line := range lines {
			if strings.Contains(line, "╰") {
				bottomBorders = append(bottomBorders, i)
			}
		}
		if len(bottomBorders) == 0 {
			t.Errorf("%dx%d: no bottom border", w, h)
			continue
		}
		lastBox := lines[bottomBorders[len(bottomBorders)-1]]
		if !strings.HasSuffix(strings.TrimRight(lastBox, " "), "╯") {
			t.Errorf("%dx%d: table/sidebar missing right-bottom corner: %q", w, h, lastBox)
		}
		if w >= sidebarBreakpoint {
			if strings.Count(lastBox, "╰") < 2 || strings.Count(lastBox, "╯") < 2 {
				t.Errorf("%dx%d: sidebar and table bottoms should share a row, got %q", w, h, lastBox)
			}
		}
		if bottomBorders[len(bottomBorders)-1] >= len(lines)-1 {
			t.Errorf("%dx%d: footer missing below boxes (last line is a border)", w, h)
		}
	}
}

func TestProcessInspector_KeepsRightBorder(t *testing.T) {
	snap := models.ResourceSnapshot{
		Timestamp: time.Now(),
		Processes: []models.ProcessStats{
			{PID: 4834, Name: "warp-terminal", User: "surajsarkar", PPID: 3659, NumThreads: 72, NumSockets: -1, Status: "sleep", CPUPercentage: 30.86, MemPercentage: 2.87, MemBytes: 680 * 1024 * 1024, Exe: "/opt/warpdotdev/warp-terminal/warp", Cmdline: "/usr/bin/warp-terminal"},
		},
	}
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {180, 50}} {
		w, h := sz[0], sz[1]
		m := NewDashboardModel(9099, "")
		m.fetchError = nil
		m.history = []models.ResourceSnapshot{snap}
		m.scrubIndex = 0
		m.width = w
		m.height = h
		m.showPopup = true
		m.selectedProcess = snap.Processes[0]
		m.selectedParentName = "gnome-shell"

		view := m.View()
		if got := lipgloss.Width(view); got > w {
			t.Errorf("%dx%d: inspector width %d exceeds terminal", w, h, got)
		}
		lines := strings.Split(ansi.Strip(view), "\n")
		if len(lines) == 0 {
			t.Errorf("%dx%d: empty inspector", w, h)
			continue
		}
		top := lines[0]
		if !strings.HasPrefix(strings.TrimSpace(top), "╭") || !strings.HasSuffix(strings.TrimRight(top, " "), "╮") {
			t.Errorf("%dx%d: inspector missing right border: %q", w, h, top)
		}
		var bottom string
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.Contains(lines[i], "╰") {
				bottom = lines[i]
				break
			}
		}
		if !strings.HasSuffix(strings.TrimRight(bottom, " "), "╯") {
			t.Errorf("%dx%d: inspector missing bottom-right corner: %q", w, h, bottom)
		}
		if !strings.Contains(view, "PROCESS INSPECTOR") {
			t.Errorf("%dx%d: missing title", w, h)
		}
	}
}

func TestMainModelView_NoHeaderBar(t *testing.T) {
	m := NewMainModel(9099, "")
	m.dashboard.fetchError = nil
	m.dashboard.history = []models.ResourceSnapshot{{
		Timestamp: time.Now(),
		Processes: []models.ProcessStats{{PID: 1, Name: "init", CPUPercentage: 1}},
	}}
	m.dashboard.scrubIndex = 0
	m.dashboard.width = 90
	m.dashboard.height = 28
	m.dashboard = m.dashboard.updateTable()

	view := m.View()
	if strings.Contains(view, "Switch Views") || strings.Contains(view, "WatchHog |") {
		t.Fatal("app header bar should not appear on the live dashboard")
	}
}

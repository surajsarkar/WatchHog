package ui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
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

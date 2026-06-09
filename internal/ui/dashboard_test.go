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
			m := NewDashboardModel("dummy.jsonl")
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

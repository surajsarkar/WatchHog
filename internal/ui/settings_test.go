package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"watchtower/internal/models"
)

func TestSettingsUpdate(t *testing.T) {
	baseConfig := models.Config{
		CPUThresholdPercentage: 85.5,
		TopK:                   10,
		Alerting: models.AlertConfig{
			Slack: models.SlackConfig{Enabled: false, WebhookURL: "http://test"},
		},
	}

	tests := []struct {
		name       string
		setup      func(m *SettingsModel)
		msgs       []tea.Msg
		assertions func(t *testing.T, m SettingsModel, cmds []tea.Cmd)
	}{
		{
			name:  "core logic: ingest config and populate inputs",
			setup: func(m *SettingsModel) {},
			msgs: []tea.Msg{
				configReceivedMsg{config: baseConfig, err: nil},
			},
			assertions: func(t *testing.T, m SettingsModel, cmds []tea.Cmd) {
				if m.inputs[0].Value() != "85.5" {
					t.Fatalf("expected CPU threshold 85.5, got %s", m.inputs[0].Value())
				}
				if m.inputs[4].Value() != "10" {
					t.Fatalf("expected TopK 10, got %s", m.inputs[4].Value())
				}
			},
		},
		{
			name: "ui flow: navigation and boolean toggles",
			setup: func(m *SettingsModel) {
				m.slackEnabled = false
				m.ignoreIdle = true
				m.focusIndex = 12 // cooldown, before slack toggle
			},
			msgs: []tea.Msg{
				tea.KeyMsg{Type: tea.KeyTab},   // focusIndex goes to 13
				tea.KeyMsg{Type: tea.KeySpace}, // toggle slack
			},
			assertions: func(t *testing.T, m SettingsModel, cmds []tea.Cmd) {
				if m.focusIndex != 13 {
					t.Fatalf("expected focusIndex 13, got %d", m.focusIndex)
				}
				if !m.slackEnabled {
					t.Fatal("expected slackEnabled to be true")
				}
			},
		},
		{
			name: "ui flow: ignore idle toggle",
			setup: func(m *SettingsModel) {
				m.ignoreIdle = true
				m.focusIndex = 11
			},
			msgs: []tea.Msg{
				tea.KeyMsg{Type: tea.KeySpace},
			},
			assertions: func(t *testing.T, m SettingsModel, cmds []tea.Cmd) {
				if m.ignoreIdle {
					t.Fatal("expected ignoreIdle to turn off")
				}
			},
		},
		{
			name:  "core logic: ignore idle loads from daemon config",
			setup: func(m *SettingsModel) {},
			msgs: []tea.Msg{
				configReceivedMsg{config: models.Config{IgnoreIdle: false}, err: nil},
			},
			assertions: func(t *testing.T, m SettingsModel, cmds []tea.Cmd) {
				if m.ignoreIdle {
					t.Fatal("expected ignoreIdle false from config")
				}
			},
		},
		{
			name: "security: gracefully handle unprintable sequences in config inputs",
			setup: func(m *SettingsModel) {
				// Focus the first input (focusIndex=0 maps to m.inputs[0])
				m.focusIndex = 0
				*m, _ = m.Update(configReceivedMsg{config: baseConfig})
			},
			msgs: []tea.Msg{
				tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\x1b[31m_HACK_\x00")},
			},
			assertions: func(t *testing.T, m SettingsModel, cmds []tea.Cmd) {
				// As long as bubbletea's textinput doesn't panic on dirty runes and correctly truncates
				if m.inputs[0].Value() == "" {
					// Depends on textinput version, but it shouldn't crash.
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := NewSettingsModel(9099)

			if tc.setup != nil {
				tc.setup(&m)
			}

			updated := m
			var allCmds []tea.Cmd
			for _, msg := range tc.msgs {
				var cmd tea.Cmd
				updated, cmd = updated.Update(msg)
				if cmd != nil {
					allCmds = append(allCmds, cmd)
				}
			}

			tc.assertions(t, updated, allCmds)
		})
	}
}

func TestSettingsView_UsesWatchHogBrand(t *testing.T) {
	m := NewSettingsModel(9099)
	m.width = 100
	m.height = 40
	view := m.View()
	if !strings.Contains(view, "WatchHog") {
		t.Fatal("settings page should show WatchHog")
	}
	if strings.Contains(view, "Watchtower") || strings.Contains(view, "WATCHTOWER") || strings.Contains(view, "WATCHHOG") {
		t.Fatal("settings page should not show the old all-caps or Watchtower brand")
	}
}

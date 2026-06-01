package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"watchtower/internal/models"
)

// activeView is a custom type to track which screen the user is on.
type activeView int

const (
	viewLiveDashboard activeView = iota
	viewReplayer
	viewSettings
)

// MainModel is the absolute root of our TUI application.
type MainModel struct {
	currentView    activeView
	latestSnapshot *models.ResourceSnapshot
	fetchError     error
}

// NewMainModel initializes the starting state of the user interface.
func NewMainModel() MainModel {
	return MainModel{
		currentView: viewLiveDashboard,
	}
}

// tickMsg is an empty struct used just to trigger the polling loop.
type tickMsg struct{}

// tickCommand tells Bubble Tea to wait 2 seconds and then send a tickMsg.
func tickCommand() tea.Cmd {
	return tea.Tick(time.Second*2, func(t time.Time) tea.Msg {
		return tickMsg{}
	})
}

// Init is the first function called by Bubble Tea when the app starts.
func (model MainModel) Init() tea.Cmd {
	// Immediately fetch data on startup, and start the polling loop.
	return tea.Batch(fetchLiveMetrics, tickCommand())
}

// Update handles incoming events (like keyboard presses) and returns the modified state.
func (model MainModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {

	case tea.KeyMsg:
		switch message.String() {
		case "q", "ctrl+c":
			// Time to pack it up and go home.
			return model, tea.Quit
		case "tab":
			// Cycle endlessly through our three main tabs.
			model.currentView = (model.currentView + 1) % 3
		}

	case tickMsg:
		// Every few seconds, we ask the background command to fetch data again
		// and we queue up the NEXT tick.
		return model, tea.Batch(fetchLiveMetrics, tickCommand())

	case metricsReceivedMsg:
		// The fetchLiveMetrics command finished and gave us this message.
		if message.err != nil {
			model.fetchError = message.err
		} else {
			model.fetchError = nil
			model.latestSnapshot = &message.snapshot
		}
	}

	return model, nil
}

// View actually renders the string that gets printed to the terminal screen.
func (model MainModel) View() string {
	header := " Watchtower System Monitor \n"
	header += " Navigation: [Tab] switch views | [Q] quit\n"
	header += " ------------------------------------------\n\n"

	var content string
	switch model.currentView {
	case viewLiveDashboard:
		content = renderDashboard(model.latestSnapshot, model.fetchError)
	case viewReplayer:
		content = " [TIME-TRAVEL REPLAYER]\n Scrubber for historical JSONL logs goes here..."
	case viewSettings:
		content = " [SETTINGS VIEW]\n Sliders and toggles go here..."
	}

	return header + content
}

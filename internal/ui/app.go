package ui

import (
	tea "github.com/charmbracelet/bubbletea"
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
	currentView activeView
	// In the next steps, we will embed sub-models here (like the dashboard logic).
}

// NewMainModel initializes the starting state of the user interface.
func NewMainModel() MainModel {
	return MainModel{
		currentView: viewLiveDashboard,
	}
}

// Init is the first function called by Bubble Tea when the app starts.
// We use it to kick off initial data fetching (none needed just yet).
func (model MainModel) Init() tea.Cmd {
	return nil 
}

// Update handles incoming events (like keyboard presses) and returns the modified state.
func (model MainModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {

	// Is it a key press?
	case tea.KeyMsg:
		switch message.String() {
		
		case "q", "ctrl+c":
			// Time to pack it up and go home.
			return model, tea.Quit 
			
		case "tab":
			// Cycle endlessly through our three main tabs.
			model.currentView = (model.currentView + 1) % 3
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
		content = " [LIVE DASHBOARD VIEW]\n Connects to Daemon API here..."
	case viewReplayer:
		content = " [TIME-TRAVEL REPLAYER]\n Scrubber for historical JSONL logs goes here..."
	case viewSettings:
		content = " [SETTINGS VIEW]\n Sliders and toggles go here..."
	}

	return header + content
}

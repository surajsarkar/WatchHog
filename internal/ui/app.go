package ui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type activeView int

const (
	viewLiveDashboard activeView = iota
	viewReplayer
	viewSettings
)

type MainModel struct {
	currentView activeView
	dashboard   DashboardModel
}

func NewMainModel() MainModel {
	return MainModel{
		currentView: viewLiveDashboard,
		dashboard:   NewDashboardModel(),
	}
}

type tickMsg struct{}

func tickCommand() tea.Cmd {
	return tea.Tick(time.Second*2, func(t time.Time) tea.Msg {
		return tickMsg{}
	})
}

func (model MainModel) Init() tea.Cmd {
	return tea.Batch(fetchLiveMetrics, tickCommand())
}

func (model MainModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch message := message.(type) {
	case tea.KeyMsg:
		// We only intercept Tab and Q globally if the dashboard isn't doing something critical
		// like typing in the search bar or viewing a popup.
		searchActive := model.currentView == viewLiveDashboard && model.dashboard.searchInput.Focused()
		popupActive := model.currentView == viewLiveDashboard && model.dashboard.showPopup

		if !searchActive {
			switch message.String() {
			case "ctrl+c":
				return model, tea.Quit
			case "q":
				if !popupActive {
					return model, tea.Quit
				}
			case "tab":
				model.currentView = (model.currentView + 1) % 3
				return model, nil
			}
		}

	case tickMsg:
		cmds = append(cmds, tea.Batch(fetchLiveMetrics, tickCommand()))
	}

	// Route all messages down to the active sub-model
	if model.currentView == viewLiveDashboard {
		newDash, cmd := model.dashboard.Update(message)
		model.dashboard = newDash
		cmds = append(cmds, cmd)
	}

	return model, tea.Batch(cmds...)
}

func (model MainModel) View() string {
	header := lipgloss.NewStyle().
		Foreground(lipgloss.Color("229")).
		Background(lipgloss.Color("57")).
		Padding(0, 1).
		Render(" Watchtower | [Tab] Switch Views | [Q] Quit | [/] Search | [Enter] Inspect ")
	
	header += "\n"

	var content string
	switch model.currentView {
	case viewLiveDashboard:
		content = model.dashboard.View()
	case viewReplayer:
		content = "\n [TIME-TRAVEL REPLAYER]\n Scrubber for historical JSONL logs goes here..."
	case viewSettings:
		content = "\n" + renderSettings()
	}

	return header + content
}

package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"watchtower/internal/models"
)

// metricsReceivedMsg is the payload sent to Bubble Tea's event loop when an HTTP request finishes.
type metricsReceivedMsg struct {
	snapshot models.ResourceSnapshot
	err      error
}

// fetchLiveMetrics is a Bubble Tea Command that makes an HTTP request to the daemon's API
// asynchronously in the background.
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

// renderDashboard is a helper to format the live dashboard view.
func renderDashboard(snapshot *models.ResourceSnapshot, fetchError error) string {
	if fetchError != nil {
		return fmt.Sprintf(" [!] Error connecting to Daemon API: %v\n (Are you sure the daemon is running on port 9099?)", fetchError)
	}

	if snapshot == nil || snapshot.TotalMemoryBytes == 0 {
		return " [~] Waiting for first metrics batch from daemon..."
	}

	// We'll use very basic formatting here. In a production app, we would use Lipgloss 
	// to draw actual progress bars or Asciigraph to draw sparklines.
	content := fmt.Sprintf(" CPU Usage: %.2f%%\n", snapshot.TotalCPUPercentage)
	content += fmt.Sprintf(" Memory Usage: %.2f%% (%d bytes)\n", snapshot.TotalMemoryPercentage, snapshot.TotalMemoryBytes)
	content += "\n --- Top Resource Hogs ---\n"

	for i, process := range snapshot.TopKProcesses {
		content += fmt.Sprintf(" %d. %s [PID: %d] | CPU: %.2f%% | Mem: %.2f%%\n", 
			i+1, process.Name, process.PID, process.CPUPercentage, process.MemPercentage)
	}

	return content
}

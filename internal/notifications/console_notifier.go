package notifications

import (
	"fmt"
	"watchtower/internal/models"
)

// ConsoleNotifier is a simple plugin that just prints the alert to the terminal.
// It serves as a great default/testing Notifier.
type ConsoleNotifier struct{}

// Name returns the name of this plugin.
func (notifier ConsoleNotifier) Name() string {
	return "Console stdout"
}

// SendAlert implements the Notifier interface.
func (notifier ConsoleNotifier) SendAlert(alert models.AlertData) error {
	fmt.Printf("\n[ALERT TRIGGERED] %s\n", alert.Reason)
	fmt.Printf("Timestamp: %s\n", alert.Snapshot.Timestamp.Format("2006-01-02 15:04:05"))
	
	topHog := "None"
	if len(alert.Snapshot.TopKProcesses) > 0 {
		topHog = fmt.Sprintf("%s (PID: %d) CPU: %.2f%% Mem: %.2f%%", 
			alert.Snapshot.TopKProcesses[0].Name, 
			alert.Snapshot.TopKProcesses[0].PID,
			alert.Snapshot.TopKProcesses[0].CPUPercentage,
			alert.Snapshot.TopKProcesses[0].MemPercentage,
		)
	}
	
	fmt.Printf("Top Resource Hog: %s\n\n", topHog)
	
	return nil
}

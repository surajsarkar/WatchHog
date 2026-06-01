package ui

import "fmt"

// renderSettings returns the string representation of the settings tab.
// In a fully fleshed out TUI, we would use the 'textinput' Bubble Tea component
// to allow the user to modify these fields and send a POST request
// back to the daemon API to update the live configuration.
func renderSettings() string {
	content := " [SETTINGS & CONFIGURATION]\n\n"
	
	content += " Use the arrow keys (Up/Down) to select a setting. (Editable inputs pending.)\n\n"

	// For now, we render a static representation of what the settings menu looks like.
	content += " > [ CPU Alert Threshold ]:       80.00%\n"
	content += "   [ Memory Alert Threshold ]:    90.00%\n"
	content += "   [ Top K Processes Tracked ]:   5\n"
	content += "   [ Polling Interval ]:          2s\n"

	content += "\n [Press Enter to push configuration to Daemon via API]\n"

	return content
}

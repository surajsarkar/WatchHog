package notifications

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"watchtower/internal/models"
)

// SlackNotifier implements the Notifier interface to send webhook alerts.
type SlackNotifier struct {
	getConfig func() models.Config
}

// NewSlackNotifier creates a new plugin connected to the daemon's live configuration.
func NewSlackNotifier(getConfig func() models.Config) *SlackNotifier {
	return &SlackNotifier{
		getConfig: getConfig,
	}
}

// Name returns the plugin's identifier.
func (s *SlackNotifier) Name() string {
	return "Slack Webhook"
}

// SendAlert fires a message to the configured Slack Webhook URL.
func (s *SlackNotifier) SendAlert(alert models.AlertData) error {
	cfg := s.getConfig().Alerting.Slack
	
	// If the user hasn't enabled Slack or provided a webhook, safely skip.
	if !cfg.Enabled || cfg.WebhookURL == "" {
		return nil
	}

	// Construct the Slack Markdown message
	message := fmt.Sprintf(":rotating_light: *Watchtower Resource Alert!* :rotating_light:\n*%s*\n", alert.Reason)
	
	if len(alert.Snapshot.Processes) > 0 {
		topHog := alert.Snapshot.Processes[0]
		message += fmt.Sprintf("\n> *Top Offender:* `%s` (PID: %d)\n> *CPU:* %.1f%%  |  *Memory:* %.1f%%", 
			topHog.Name, topHog.PID, topHog.CPUPercentage, topHog.MemPercentage)
	}

	message += "\n\n_Check the `~/.watchtower/history.jsonl` file on the server for full details._"

	payload := map[string]string{
		"text": message,
	}
	
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := http.Post(cfg.WebhookURL, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("slack webhook rejected payload with status code: %d", resp.StatusCode)
	}

	return nil
}

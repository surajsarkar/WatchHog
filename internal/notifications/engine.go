package notifications

import (
	"context"
	"log"

	"watchtower/internal/models"
)

// Engine manages the various notification plugins and dispatches alerts to them.
type Engine struct {
	plugins      []models.Notifier
	alertChannel <-chan models.AlertData
}

// NewEngine creates a new Notification Engine.
func NewEngine(alertChannel <-chan models.AlertData) *Engine {
	return &Engine{
		plugins:      make([]models.Notifier, 0),
		alertChannel: alertChannel,
	}
}

// RegisterPlugin adds a new notification integration (like Slack, Email, etc.)
func (engine *Engine) RegisterPlugin(plugin models.Notifier) {
	engine.plugins = append(engine.plugins, plugin)
}

// Start launches a background goroutine that listens for alerts and sends them to all plugins.
func (engine *Engine) Start(context context.Context) {
	go func() {
		for {
			select {
			case <-context.Done():
				return
			case alertPayload := <-engine.alertChannel:
				// An alert was received from the Orchestrator.
				// Dispatch it to every registered plugin.
				for _, plugin := range engine.plugins {
					err := plugin.SendAlert(alertPayload)
					if err != nil {
						// We log failures here so one bad plugin (e.g. Slack is down)
						// doesn't crash the entire daemon.
						log.Printf("Failed to send alert via %s: %v\n", plugin.Name(), err)
					}
				}
			}
		}
	}()
}

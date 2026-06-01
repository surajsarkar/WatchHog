package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"watchtower/internal/metrics"
	"watchtower/internal/models"
)

// Orchestrator coordinates the producers, logger, and notifiers.
type Orchestrator struct {
	config       models.Config
	logFile      *os.File
	alertChannel chan models.AlertData
	apiServer    *APIServer
}

// NewOrchestrator creates a new Orchestrator, opening the historical log file.
func NewOrchestrator(config models.Config, logFilePath string, alertChannel chan models.AlertData, apiServer *APIServer) (*Orchestrator, error) {
	// Open the file in append mode. Create it if it doesn't exist.
	file, err := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}

	return &Orchestrator{
		config:       config,
		logFile:      file,
		alertChannel: alertChannel,
		apiServer:    apiServer,
	}, nil
}

// Run starts the daemon. It launches the metrics producer and listens for snapshots.
func (orchestrator *Orchestrator) Run(context context.Context) {
	// Ensure we close the log file when the orchestrator is stopped.
	defer orchestrator.logFile.Close()

	// Create a channel to receive snapshots from the producer.
	// We add a small buffer (10) so the producer doesn't get blocked easily.
	snapshotChannel := make(chan models.ResourceSnapshot, 10)

	// Start the background goroutine to gather metrics.
	metrics.StartProducer(context, orchestrator.config.PollInterval, orchestrator.config.TopK, snapshotChannel)

	// The main event loop for the Orchestrator.
	for {
		select {
		case <-context.Done():
			// The application is shutting down.
			return
		case systemSnapshot := <-snapshotChannel:
			// We received fresh data from the producer.
			orchestrator.processSnapshot(systemSnapshot)
		}
	}
}

// processSnapshot handles a single snapshot: logging it and checking against thresholds.
func (orchestrator *Orchestrator) processSnapshot(systemSnapshot models.ResourceSnapshot) {
	// 0. Update the API server so the TUI can fetch the absolute latest live data.
	if orchestrator.apiServer != nil {
		orchestrator.apiServer.UpdateLatestSnapshot(systemSnapshot)
	}

	// 1. Write structured log for our UI "time-travel" debugging feature later.
	orchestrator.writeToJSONLLog(systemSnapshot)

	// 2. Evaluate thresholds and trigger alerts if necessary.
	if systemSnapshot.TotalCPUPercentage > orchestrator.config.CPUThresholdPercentage {
		alertReason := fmt.Sprintf("CPU threshold breached: %.2f%%", systemSnapshot.TotalCPUPercentage)
		orchestrator.triggerAlert(systemSnapshot, alertReason)
	}

	if systemSnapshot.TotalMemoryPercentage > orchestrator.config.MemoryThresholdPercentage {
		alertReason := fmt.Sprintf("Memory threshold breached: %.2f%%", systemSnapshot.TotalMemoryPercentage)
		orchestrator.triggerAlert(systemSnapshot, alertReason)
	}
}

// writeToJSONLLog serializes the snapshot and appends it to the log file.
func (orchestrator *Orchestrator) writeToJSONLLog(systemSnapshot models.ResourceSnapshot) {
	// Truncate the processes array to TopK so our log file doesn't explode in size
	if len(systemSnapshot.Processes) > orchestrator.config.TopK {
		systemSnapshot.Processes = systemSnapshot.Processes[:orchestrator.config.TopK]
	}

	// Convert the snapshot struct to a JSON byte array.
	jsonData, err := json.Marshal(systemSnapshot)
	if err != nil {
		// In a real production scenario, we should log this serialization error.
		return 
	}

	// Append a newline character to make it valid JSON Lines (JSONL) format.
	jsonData = append(jsonData, '\n')
	
	// Write the bytes to the open file.
	_, _ = orchestrator.logFile.Write(jsonData)
}

// triggerAlert attempts to send an alert down the channel.
func (orchestrator *Orchestrator) triggerAlert(systemSnapshot models.ResourceSnapshot, reason string) {
	alert := models.AlertData{
		Snapshot: systemSnapshot,
		Reason:   reason,
	}

	// We use a non-blocking send to the alert channel.
	// If the notification engine is too slow or backed up, we drop the alert 
	// rather than freezing the entire daemon loop.
	select {
	case orchestrator.alertChannel <- alert:
		// Alert was successfully pushed to the queue.
	default:
		// Alert channel is full, so we drop the alert to keep monitoring fast.
	}
}

package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"watchtower/internal/metrics"
	"watchtower/internal/models"
)

// Orchestrator coordinates the producers, logger, and notifiers.
type Orchestrator struct {
	configMutex  sync.RWMutex
	config       models.Config
	configPath   string
	logFile      *os.File
	alertChannel chan models.AlertData
	apiServer    *APIServer
}

// NewOrchestrator creates a new Orchestrator, opening the historical log file.
func NewOrchestrator(config models.Config, configPath string, logFilePath string, alertChannel chan models.AlertData, apiServer *APIServer) (*Orchestrator, error) {
	file, err := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}

	o := &Orchestrator{
		config:       config,
		configPath:   configPath,
		logFile:      file,
		alertChannel: alertChannel,
		apiServer:    apiServer,
	}

	// Link API server back to Orchestrator to allow config updates
	if apiServer != nil {
		apiServer.SetOrchestrator(o)
	}

	return o, nil
}

// GetConfig returns a thread-safe copy of the current configuration.
func (orchestrator *Orchestrator) GetConfig() models.Config {
	orchestrator.configMutex.RLock()
	defer orchestrator.configMutex.RUnlock()
	return orchestrator.config
}

// UpdateConfig updates the running daemon configuration thread-safely and writes to disk.
func (orchestrator *Orchestrator) UpdateConfig(newConfig models.Config) {
	orchestrator.configMutex.Lock()
	defer orchestrator.configMutex.Unlock()
	orchestrator.config = newConfig

	if orchestrator.configPath != "" {
		if data, err := json.MarshalIndent(newConfig, "", "  "); err == nil {
			_ = os.WriteFile(orchestrator.configPath, data, 0644)
		}
	}
}

// Run starts the daemon. It launches the metrics producer and listens for snapshots.
func (orchestrator *Orchestrator) Run(context context.Context) {
	defer orchestrator.logFile.Close()

	snapshotChannel := make(chan models.ResourceSnapshot, 10)

	cfg := orchestrator.GetConfig()
	metrics.StartProducer(context, cfg.PollInterval, cfg.TopK, snapshotChannel)

	for {
		select {
		case <-context.Done():
			return
		case systemSnapshot := <-snapshotChannel:
			orchestrator.processSnapshot(systemSnapshot)
		}
	}
}

// processSnapshot handles a single snapshot: logging it and checking against thresholds.
func (orchestrator *Orchestrator) processSnapshot(systemSnapshot models.ResourceSnapshot) {
	if orchestrator.apiServer != nil {
		orchestrator.apiServer.UpdateLatestSnapshot(systemSnapshot)
	}

	orchestrator.writeToJSONLLog(systemSnapshot)

	cfg := orchestrator.GetConfig()

	if systemSnapshot.TotalCPUPercentage > cfg.CPUThresholdPercentage {
		alertReason := fmt.Sprintf("CPU threshold breached: %.2f%%", systemSnapshot.TotalCPUPercentage)
		orchestrator.triggerAlert(systemSnapshot, alertReason)
	}

	if systemSnapshot.TotalMemoryPercentage > cfg.MemoryThresholdPercentage {
		alertReason := fmt.Sprintf("Memory threshold breached: %.2f%%", systemSnapshot.TotalMemoryPercentage)
		orchestrator.triggerAlert(systemSnapshot, alertReason)
	}
}

// writeToJSONLLog serializes the snapshot and appends it to the log file.
func (orchestrator *Orchestrator) writeToJSONLLog(systemSnapshot models.ResourceSnapshot) {
	cfg := orchestrator.GetConfig()
	
	if len(systemSnapshot.Processes) > cfg.TopK {
		systemSnapshot.Processes = systemSnapshot.Processes[:cfg.TopK]
	}

	jsonData, err := json.Marshal(systemSnapshot)
	if err != nil {
		return 
	}

	jsonData = append(jsonData, '\n')
	_, _ = orchestrator.logFile.Write(jsonData)
}

// triggerAlert attempts to send an alert down the channel.
func (orchestrator *Orchestrator) triggerAlert(systemSnapshot models.ResourceSnapshot, reason string) {
	alert := models.AlertData{
		Snapshot: systemSnapshot,
		Reason:   reason,
	}

	select {
	case orchestrator.alertChannel <- alert:
	default:
	}
}

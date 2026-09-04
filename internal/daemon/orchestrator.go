package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"watchtower/internal/metrics"
	"watchtower/internal/models"
)

// Orchestrator coordinates the producers, logger, and notifiers.
type Orchestrator struct {
	configMutex    sync.RWMutex
	config         models.Config
	configPath     string
	logFile        *os.File
	logFilePath    string
	maxLogSize     int64
	alertChannel   chan<- models.AlertData
	apiServer      *APIServer
	lastAlertTimes map[string]time.Time
}

// NewOrchestrator creates a new Orchestrator, opening the historical log file.
func NewOrchestrator(config models.Config, configPath string, logFilePath string, alertChannel chan models.AlertData, apiServer *APIServer) (*Orchestrator, error) {
	file, err := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to open log file: %w", err)
	}

	o := &Orchestrator{
		config:         config,
		configPath:     configPath,
		logFile:        file,
		logFilePath:    logFilePath,
		maxLogSize:     5 * 1024 * 1024, // 5MB threshold
		alertChannel:   alertChannel,
		apiServer:      apiServer,
		lastAlertTimes: make(map[string]time.Time),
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

	metrics.StartProducer(context, orchestrator.GetConfig, snapshotChannel)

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
		// Publish a copy so log truncation (TopK) cannot shrink the live /metrics list.
		orchestrator.apiServer.UpdateLatestSnapshot(cloneSnapshot(systemSnapshot))
	}

	orchestrator.writeToJSONLLog(systemSnapshot)

	cfg := orchestrator.GetConfig()

	if systemSnapshot.TotalCPUPercentage > cfg.CPUThresholdPercentage {
		alertReason := fmt.Sprintf("CPU threshold breached: %.2f%%", systemSnapshot.TotalCPUPercentage)
		orchestrator.triggerAlert(systemSnapshot, "CPU", alertReason)
	}

	if systemSnapshot.TotalMemoryPercentage > cfg.MemoryThresholdPercentage {
		alertReason := fmt.Sprintf("Memory threshold breached: %.2f%%", systemSnapshot.TotalMemoryPercentage)
		orchestrator.triggerAlert(systemSnapshot, "Memory", alertReason)
	}

	for _, d := range systemSnapshot.Disks {
		if d.UsedPercent > cfg.DiskThresholdPercentage {
			alertReason := fmt.Sprintf("Disk threshold breached on %s: %.2f%%", d.Mountpoint, d.UsedPercent)
			orchestrator.triggerAlert(systemSnapshot, "Disk-"+d.Mountpoint, alertReason)
		}
	}
}

// writeToJSONLLog serializes the snapshot and appends it to the log file.
func (orchestrator *Orchestrator) writeToJSONLLog(systemSnapshot models.ResourceSnapshot) {
	cfg := orchestrator.GetConfig()

	if len(systemSnapshot.Processes) > cfg.TopK {
		trimmed := make([]models.ProcessStats, cfg.TopK)
		copy(trimmed, systemSnapshot.Processes[:cfg.TopK])
		systemSnapshot.Processes = trimmed
	}

	// Apply logging threshold optimization: only save processes if system is actually under strain
	if systemSnapshot.TotalCPUPercentage < cfg.LogCPUThresholdPercentage && systemSnapshot.TotalMemoryPercentage < cfg.LogMemoryThresholdPercentage {
		systemSnapshot.Processes = nil // Save massive amounts of disk I/O and storage
	}

	jsonData, err := json.Marshal(systemSnapshot)
	if err != nil {
		return
	}

	jsonData = append(jsonData, '\n')

	// Perform log rotation if file exceeds threshold (e.g. 5MB)
	if stat, err := orchestrator.logFile.Stat(); err == nil && stat.Size() >= orchestrator.maxLogSize {
		orchestrator.rotateLogFile()
	}

	_, _ = orchestrator.logFile.Write(jsonData)
}

// rotateLogFile renames the current log file with a timestamp and opens a fresh one
func (orchestrator *Orchestrator) rotateLogFile() {
	orchestrator.logFile.Close()

	timestamp := time.Now().Format("20060102-150405")
	backupPath := fmt.Sprintf("%s.%s", orchestrator.logFilePath, timestamp)

	_ = os.Rename(orchestrator.logFilePath, backupPath)

	// Open fresh file
	file, err := os.OpenFile(orchestrator.logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		orchestrator.logFile = file
	}

	orchestrator.cleanupOldLogs()
}

func (orchestrator *Orchestrator) cleanupOldLogs() {
	cfg := orchestrator.GetConfig()
	if cfg.LogRetentionDays <= 0 {
		return
	}

	pattern := orchestrator.logFilePath + ".*"
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return
	}

	cutoff := time.Now().Add(-time.Duration(cfg.LogRetentionDays) * 24 * time.Hour)

	for _, match := range matches {
		info, err := os.Stat(match)
		if err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(match)
		}
	}
}

// triggerAlert attempts to send an alert down the channel, observing category cooldowns.
func (orchestrator *Orchestrator) triggerAlert(systemSnapshot models.ResourceSnapshot, category string, reason string) {
	cfg := orchestrator.GetConfig()

	if lastTime, exists := orchestrator.lastAlertTimes[category]; exists {
		if time.Since(lastTime) < cfg.Alerting.Cooldown {
			return // Cooldown active, drop alert
		}
	}
	orchestrator.lastAlertTimes[category] = time.Now()

	alert := models.AlertData{
		Snapshot: systemSnapshot,
		Reason:   reason,
	}

	select {
	case orchestrator.alertChannel <- alert:
	default:
	}
}

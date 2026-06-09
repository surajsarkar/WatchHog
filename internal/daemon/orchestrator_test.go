package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"watchtower/internal/models"
)

func TestOrchestrator_ConfigUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "test.jsonl")
	configPath := filepath.Join(tmpDir, "config.json")

	o, err := NewOrchestrator(models.Config{TopK: 1}, configPath, logPath, nil, nil)
	if err != nil {
		t.Fatalf("failed to create orchestrator: %v", err)
	}

	o.UpdateConfig(models.Config{TopK: 42})
	if o.GetConfig().TopK != 42 {
		t.Fatalf("expected TopK 42, got %v", o.GetConfig().TopK)
	}

	b, err := os.ReadFile(configPath)
	if err != nil || len(b) == 0 {
		t.Fatalf("config file was not persisted to disk securely")
	}
}

func TestOrchestrator_AlertCooldowns(t *testing.T) {
	alertChan := make(chan models.AlertData, 5)
	logPath := filepath.Join(t.TempDir(), "test.jsonl")

	cfg := models.Config{
		CPUThresholdPercentage: 50.0,
		Alerting: models.AlertConfig{
			Cooldown: 10 * time.Minute,
		},
	}
	o, _ := NewOrchestrator(cfg, "", logPath, alertChan, nil)

	snap := models.ResourceSnapshot{TotalCPUPercentage: 99.0}
	
	// 1. Initial breach should alert
	o.processSnapshot(snap)
	select {
	case <-alertChan:
		// Passed
	default:
		t.Fatal("expected first alert to fire immediately")
	}

	// 2. Second breach immediately after should be suppressed
	o.processSnapshot(snap)
	select {
	case <-alertChan:
		t.Fatal("expected second alert to be suppressed by cooldown")
	default:
		// Passed
	}
}

func TestOrchestrator_LogTruncation(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "test.jsonl")
	cfg := models.Config{TopK: 2}

	o, _ := NewOrchestrator(cfg, "", logPath, nil, nil)

	snap := models.ResourceSnapshot{
		Processes: []models.ProcessStats{
			{PID: 1}, {PID: 2}, {PID: 3}, {PID: 4}, // 4 processes
		},
	}

	// Write should truncate down to TopK (2)
	o.writeToJSONLLog(snap)
	o.logFile.Close()

	b, _ := os.ReadFile(logPath)
	var written models.ResourceSnapshot
	if err := json.Unmarshal(b, &written); err != nil {
		t.Fatalf("corrupted JSON written to log: %v", err)
	}

	if len(written.Processes) != 2 {
		t.Fatalf("expected log to drop trailing processes, got %d processes saved", len(written.Processes))
	}
}

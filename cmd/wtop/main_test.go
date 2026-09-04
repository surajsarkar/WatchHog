package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"watchtower/internal/models"
)

func TestLoadConfig_NoFileReturnsDefaults(t *testing.T) {
	// Ensures that first-time boot correctly seeds the environment
	cfg := models.LoadConfig("/does/not/exist.json")

	if cfg.TopK != 5 {
		t.Fatalf("expected TopK default of 5, got %d", cfg.TopK)
	}
	if cfg.CPUThresholdPercentage != 80.0 {
		t.Fatalf("expected CPU threshold default of 80.0, got %v", cfg.CPUThresholdPercentage)
	}
	if cfg.LogRetentionDays != 7 {
		t.Fatalf("expected log retention of 7 days, got %d", cfg.LogRetentionDays)
	}
	if !cfg.IgnoreIdle {
		t.Fatal("expected ignore_idle to default to true")
	}
}

func TestLoadConfig_IgnoreIdleExplicitFalse(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "config.json")
	_ = os.WriteFile(tmpFile, []byte(`{"ignore_idle": false}`), 0644)
	cfg := models.LoadConfig(tmpFile)
	if cfg.IgnoreIdle {
		t.Fatal("expected ignore_idle false when set in config")
	}
}

func TestLoadConfig_MalformedJSON(t *testing.T) {
	// Security/Robustness: If the config file gets corrupted (e.g. power loss during write),
	// the daemon shouldn't panic on boot. It should gracefully fallback to defaults.
	tmpFile := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(tmpFile, []byte(`{ "missing_quote: true }`), 0644)

	cfg := models.LoadConfig(tmpFile)
	if cfg.TopK != 5 {
		t.Fatal("expected fallback to default values on corrupted json")
	}
}

func TestLoadConfig_ZeroValueSanitization(t *testing.T) {
	// Security: If an attacker or confused user sets TopK to 0, or PollInterval to 0,
	// the daemon could drop into an infinite spin-loop or allocate massive arrays.
	tmpFile := filepath.Join(t.TempDir(), "zero.json")

	// Valid JSON, but extremely dangerous values
	badVals := `{"top_k": 0, "poll_interval": 0, "cpu_threshold_percentage": -1}`
	_ = os.WriteFile(tmpFile, []byte(badVals), 0644)

	cfg := models.LoadConfig(tmpFile)

	if cfg.TopK != 5 {
		t.Fatalf("expected TopK to be sanitized to 5 to prevent array bounds issues, got %d", cfg.TopK)
	}
	if cfg.PollInterval != 2*time.Second {
		t.Fatalf("expected PollInterval to be sanitized to 2s to prevent spin-loop DoS, got %v", cfg.PollInterval)
	}
	if cfg.CPUThresholdPercentage != 80.0 {
		t.Fatalf("expected CPUThreshold to be sanitized to 80.0, got %v", cfg.CPUThresholdPercentage)
	}
}

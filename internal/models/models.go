package models

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const (
	BrandName         = "WatchHog"
	CLIName           = "watchhog"
	dataDirName       = ".watchhog"
	legacyDataDirName = ".watchtower"
)

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// DataDir returns the user data directory for config and logs.
// New installs use ~/.watchhog; existing ~/.watchtower installs keep working.
func DataDir() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	preferred := filepath.Join(homeDir, dataDirName)
	legacy := filepath.Join(homeDir, legacyDataDirName)

	hogHasData := fileExists(filepath.Join(preferred, "config.json")) || fileExists(filepath.Join(preferred, "history.jsonl"))
	legacyHasData := fileExists(filepath.Join(legacy, "config.json")) || fileExists(filepath.Join(legacy, "history.jsonl"))

	if hogHasData {
		return preferred, nil
	}
	if legacyHasData {
		return legacy, nil
	}
	return preferred, nil
}

// ProcessStats holds metric data for a single process.
// We use JSON tags here so we can easily serialize this into our JSONL log later.
type ProcessStats struct {
	PID            int32   `json:"pid"`
	PPID           int32   `json:"ppid"`
	Name           string  `json:"name"`
	User           string  `json:"user"`
	Exe            string  `json:"exe"`
	Cmdline        string  `json:"cmdline"`
	Status         string  `json:"status"`
	NumThreads     int32   `json:"num_threads"`
	NumSockets     int32   `json:"num_sockets"`
	NumTCPSockets  int32   `json:"num_tcp_sockets"`
	NumUDPSockets  int32   `json:"num_udp_sockets"`
	NumUNIXSockets int32   `json:"num_unix_sockets"`
	CreateTime     int64   `json:"create_time"`
	CPUTimeUser    float64 `json:"cpu_time_user"`
	CPUTimeSystem  float64 `json:"cpu_time_system"`
	CPUPercentage  float64 `json:"cpu_percentage"`
	MemPercentage  float64 `json:"mem_percentage"`
	MemBytes       uint64  `json:"mem_bytes"`
}

type DiskStats struct {
	Mountpoint  string  `json:"mountpoint"`
	Fstype      string  `json:"fstype"`
	UsedPercent float64 `json:"used_percent"`
	FreeBytes   uint64  `json:"free_bytes"`
	TotalBytes  uint64  `json:"total_bytes"`
}

// ResourceSnapshot represents the state of the system at a given point in time.
// This is the core payload that our goroutines will pass around.
type ResourceSnapshot struct {
	Timestamp             time.Time      `json:"timestamp"`
	TotalCPUPercentage    float64        `json:"total_cpu_percentage"`
	TotalMemoryBytes      uint64         `json:"total_memory_bytes"`
	TotalMemoryPercentage float64        `json:"total_memory_percentage"`
	NetBytesSent          uint64         `json:"net_bytes_sent"`
	NetBytesRecv          uint64         `json:"net_bytes_recv"`
	Processes             []ProcessStats `json:"processes"`
	Disks                 []DiskStats    `json:"disks"`
}

// AlertData is the payload sent to Notifiers when a threshold is breached.
type AlertData struct {
	Snapshot ResourceSnapshot
	Reason   string // E.g., "Memory threshold breached: 95%"
}

// Notifier is the interface all notification plugins must implement.
// Any new integration (Slack, Email, etc.) just needs to satisfy this.
type Notifier interface {
	SendAlert(alert AlertData) error
	Name() string
}

// Config holds the daemon configuration.
type Config struct {
	MemoryThresholdPercentage    float64       `json:"memory_threshold_percentage"`
	CPUThresholdPercentage       float64       `json:"cpu_threshold_percentage"`
	DiskThresholdPercentage      float64       `json:"disk_threshold_percentage"`
	LogCPUThresholdPercentage    float64       `json:"log_cpu_threshold_percentage"`
	LogMemoryThresholdPercentage float64       `json:"log_memory_threshold_percentage"`
	DisksToMonitor               []string      `json:"disks_to_monitor"`
	TopK                         int           `json:"top_k"`
	PollInterval                 time.Duration `json:"poll_interval"`
	LogRetentionDays             int           `json:"log_retention_days"`
	EnableProfiling              bool          `json:"enable_profiling"`
	EnableSocketTracking         bool          `json:"enable_socket_tracking"`
	IgnoreIdle                   bool          `json:"ignore_idle"`
	APIPort                      int           `json:"api_port"`
	Alerting                     AlertConfig   `json:"alerting"`
}

func LoadConfig(path string) Config {
	cfg := Config{
		CPUThresholdPercentage:       80.0,
		MemoryThresholdPercentage:    90.0,
		DiskThresholdPercentage:      90.0,
		LogCPUThresholdPercentage:    40.0,
		LogMemoryThresholdPercentage: 50.0,
		DisksToMonitor:               []string{"/"},
		TopK:                         5,
		PollInterval:                 2 * time.Second,
		LogRetentionDays:             7,
		EnableSocketTracking:         false,
		IgnoreIdle:                   true,
		APIPort:                      9099,
		Alerting: AlertConfig{
			Cooldown: 2 * time.Hour,
		},
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg
	}

	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.TopK <= 0 {
		cfg.TopK = 5
	}
	if cfg.CPUThresholdPercentage <= 0 {
		cfg.CPUThresholdPercentage = 80.0
	}
	if cfg.MemoryThresholdPercentage <= 0 {
		cfg.MemoryThresholdPercentage = 90.0
	}
	if cfg.DiskThresholdPercentage <= 0 {
		cfg.DiskThresholdPercentage = 90.0
	}
	if cfg.LogCPUThresholdPercentage <= 0 {
		cfg.LogCPUThresholdPercentage = 40.0
	}
	if cfg.LogMemoryThresholdPercentage <= 0 {
		cfg.LogMemoryThresholdPercentage = 50.0
	}
	if len(cfg.DisksToMonitor) == 0 {
		cfg.DisksToMonitor = []string{"/"}
	}
	if cfg.Alerting.Cooldown <= 0 {
		cfg.Alerting.Cooldown = 2 * time.Hour
	}
	if cfg.LogRetentionDays <= 0 {
		cfg.LogRetentionDays = 7
	}
	if cfg.APIPort <= 0 {
		cfg.APIPort = 9099
	}

	return cfg
}

type AlertConfig struct {
	Cooldown time.Duration `json:"cooldown"`
	Slack    SlackConfig   `json:"slack"`
	Email    EmailConfig   `json:"email"`
}

type EmailConfig struct {
	Enabled    bool     `json:"enabled"`
	SMTPServer string   `json:"smtp_server"`
	SMTPPort   int      `json:"smtp_port"`
	Username   string   `json:"username"`
	Password   string   `json:"password"`
	FromAddr   string   `json:"from_addr"`
	ToAddrs    []string `json:"to_addrs"`
}

type SlackConfig struct {
	Enabled    bool   `json:"enabled"`
	WebhookURL string `json:"webhook_url"`
}

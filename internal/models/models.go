package models

import "time"

// ProcessStats holds metric data for a single process.
// We use JSON tags here so we can easily serialize this into our JSONL log later.
type ProcessStats struct {
	PID           int32   `json:"pid"`
	Name          string  `json:"name"`
	CPUPercentage float64 `json:"cpu_percentage"`
	MemPercentage float64 `json:"mem_percentage"`
	MemBytes      uint64  `json:"mem_bytes"`
}

// ResourceSnapshot represents the state of the system at a given point in time.
// This is the core payload that our goroutines will pass around.
type ResourceSnapshot struct {
	Timestamp      time.Time      `json:"timestamp"`
	TotalCPUPrcnt  float64        `json:"total_cpu_prcnt"`
	TotalMemBytes  uint64         `json:"total_mem_bytes"`
	TotalMemPrcnt  float64        `json:"total_mem_prcnt"`
	TopKProcesses  []ProcessStats `json:"top_k_processes"`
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
	MemThresholdPrcnt float64
	CPUThresholdPrcnt float64
	TopK              int
	PollInterval      time.Duration
}

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"watchtower/internal/daemon"
	"watchtower/internal/models"
	"watchtower/internal/notifications"
	"watchtower/internal/ui"
)

var profileFlag bool

func main() {
	var rootCmd = &cobra.Command{
		Use:   "watchtower",
		Short: "Watchtower is a low-overhead system monitor and alerting TUI",
	}

	var daemonCmd = &cobra.Command{
		Use:   "daemon",
		Short: "Start the background monitoring daemon",
		Run:   runDaemon,
	}

	var replayFile string

	var uiCmd = &cobra.Command{
		Use:   "ui",
		Short: "Start the Bubble Tea TUI dashboard",
		Run: func(cmd *cobra.Command, args []string) {
			p := tea.NewProgram(ui.NewMainModel(replayFile), tea.WithAltScreen())
			if _, err := p.Run(); err != nil {
				fmt.Printf("Error starting UI: %v\n", err)
				os.Exit(1)
			}
		},
	}

	uiCmd.Flags().StringVarP(&replayFile, "replay", "r", "", "Path to history.jsonl file to replay offline")
	daemonCmd.Flags().BoolVarP(&profileFlag, "profile", "p", false, "Enable pprof profiling endpoints on :9099/debug/pprof/")

	rootCmd.AddCommand(daemonCmd, uiCmd)

	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func loadConfig(path string) models.Config {
	cfg := models.Config{
		CPUThresholdPercentage:    80.0,
		MemoryThresholdPercentage: 90.0,
		DiskThresholdPercentage:   90.0,
		DisksToMonitor:            []string{"/"},
		TopK:                      5,
		PollInterval:              2 * time.Second,
		LogRetentionDays:          7,
		Alerting: models.AlertConfig{
			Cooldown: 2 * time.Hour,
		},
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return cfg
	}

	// Unmarshal merges into the existing struct, so default values are preserved 
	// for any fields missing from the JSON file.
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg
	}

	// Double check that no critical values were manually set to 0 in the JSON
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
	if len(cfg.DisksToMonitor) == 0 {
		cfg.DisksToMonitor = []string{"/"}
	}
	if cfg.Alerting.Cooldown <= 0 {
		cfg.Alerting.Cooldown = 2 * time.Hour
	}
	if cfg.LogRetentionDays <= 0 {
		cfg.LogRetentionDays = 7
	}

	return cfg
}

func runDaemon(cmd *cobra.Command, args []string) {
	fmt.Println("Starting Watchtower Daemon...")

	// 1. Setup graceful shutdown context
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\nShutting down daemon gracefully...")
		cancel()
	}()

	// 2. Setup ~/.watchtower directory for config and logs
	homeDir, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("Failed to get user home directory: %v", err)
	}

	watchtowerDir := filepath.Join(homeDir, ".watchtower")
	if err := os.MkdirAll(watchtowerDir, 0755); err != nil {
		log.Fatalf("Failed to create .watchtower directory: %v", err)
	}

	configPath := filepath.Join(watchtowerDir, "config.json")
	logFilePath := filepath.Join(watchtowerDir, "history.jsonl")

	config := loadConfig(configPath)
	if profileFlag {
		config.EnableProfiling = true
	}

	alertChannel := make(chan models.AlertData, 100)
	apiServer := daemon.NewAPIServer()

	// 3. Initialize Orchestrator
	orchestrator, err := daemon.NewOrchestrator(config, configPath, logFilePath, alertChannel, apiServer)
	if err != nil {
		log.Fatalf("Failed to initialize orchestrator: %v", err)
	}

	// 4. Initialize Notifications
	notifEngine := notifications.NewEngine(alertChannel)
	notifEngine.RegisterPlugin(notifications.ConsoleNotifier{})
	notifEngine.RegisterPlugin(notifications.NewSlackNotifier(orchestrator.GetConfig))
	notifEngine.RegisterPlugin(notifications.NewEmailNotifier(orchestrator.GetConfig))
	notifEngine.Start(ctx)

	// 5. Initialize Local API Server
	go func() {
		fmt.Println("API Server running on http://127.0.0.1:9099")
		if err := apiServer.Start(9099); err != nil {
			log.Fatalf("API Server failed: %v", err)
		}
	}()

	// 6. Start the Event Loop
	orchestrator.Run(ctx)
}



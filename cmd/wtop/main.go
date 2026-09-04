package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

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
		Use:   "watchhog",
		Short: "WatchHog is a low-overhead system monitor and alerting TUI",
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
			dataDir, err := models.DataDir()
			if err != nil {
				fmt.Printf("Error resolving data directory: %v\n", err)
				os.Exit(1)
			}
			configPath := filepath.Join(dataDir, "config.json")
			config := models.LoadConfig(configPath)

			p := tea.NewProgram(ui.NewMainModel(config.APIPort, replayFile), tea.WithAltScreen())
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

func runDaemon(cmd *cobra.Command, args []string) {
	fmt.Println("Starting WatchHog Daemon...")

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

	// 2. Setup data directory for config and logs (~/.watchhog, or ~/.watchtower for existing installs)
	dataDir, err := models.DataDir()
	if err != nil {
		log.Fatalf("Failed to resolve data directory: %v", err)
	}

	if err := os.MkdirAll(dataDir, 0755); err != nil {
		log.Fatalf("Failed to create data directory: %v", err)
	}

	configPath := filepath.Join(dataDir, "config.json")
	logFilePath := filepath.Join(dataDir, "history.jsonl")

	config := models.LoadConfig(configPath)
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
		fmt.Printf("API Server running on http://127.0.0.1:%d\n", config.APIPort)
		if err := apiServer.Start(config.APIPort); err != nil {
			log.Fatalf("API Server failed: %v", err)
		}
	}()

	// 6. Start the Event Loop
	orchestrator.Run(ctx)
}

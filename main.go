package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"watchtower/internal/daemon"
	"watchtower/internal/models"
	"watchtower/internal/notifications"
	"watchtower/internal/ui"
)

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

	var uiCmd = &cobra.Command{
		Use:   "ui",
		Short: "Start the Bubble Tea TUI dashboard",
		Run:   runUI,
	}

	rootCmd.AddCommand(daemonCmd, uiCmd)

	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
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

	// 2. Define Configuration
	config := models.Config{
		CPUThresholdPercentage:    80.0,
		MemoryThresholdPercentage: 90.0,
		TopK:                      5,
		PollInterval:              2 * time.Second,
	}

	// 3. Initialize Notifications
	alertChannel := make(chan models.AlertData, 100)
	notifEngine := notifications.NewEngine(alertChannel)
	notifEngine.RegisterPlugin(notifications.ConsoleNotifier{})
	notifEngine.Start(ctx)

	// 4. Initialize Local API Server
	apiServer := daemon.NewAPIServer()
	go func() {
		fmt.Println("API Server running on http://127.0.0.1:9099")
		if err := apiServer.Start(9099); err != nil {
			log.Fatalf("API Server failed: %v", err)
		}
	}()

	// 5. Initialize and Run Orchestrator
	orchestrator, err := daemon.NewOrchestrator(config, "watchtower_history.jsonl", alertChannel, apiServer)
	if err != nil {
		log.Fatalf("Failed to initialize orchestrator: %v", err)
	}

	orchestrator.Run(ctx)
}

func runUI(cmd *cobra.Command, args []string) {
	// Initialize the Bubble Tea program with the Alternate Screen buffer (fullscreen mode).
	p := tea.NewProgram(ui.NewMainModel(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Printf("Error starting UI: %v\n", err)
		os.Exit(1)
	}
}

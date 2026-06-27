package notifications

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"watchtower/internal/models"
)

// mockPlugin implements models.Notifier to snoop on the Engine.
type mockPlugin struct {
	received int32
}

func (m *mockPlugin) Name() string { return "Mock" }
func (m *mockPlugin) SendAlert(alert models.AlertData) error {
	atomic.AddInt32(&m.received, 1)
	return nil
}

func TestEngine_Dispatch(t *testing.T) {
	ch := make(chan models.AlertData, 1)
	engine := NewEngine(ch)
	
	mock := &mockPlugin{}
	engine.RegisterPlugin(mock)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine.Start(ctx)

	ch <- models.AlertData{Reason: "Test Alert"}

	// Yield briefly to let the goroutine pick it off the channel
	time.Sleep(10 * time.Millisecond)

	if atomic.LoadInt32(&mock.received) != 1 {
		t.Fatalf("expected mock plugin to receive 1 alert, got %d", atomic.LoadInt32(&mock.received))
	}
}

func TestConsoleNotifier(t *testing.T) {
	// A pure execution test to ensure string formatting doesn't panic
	n := ConsoleNotifier{}
	err := n.SendAlert(models.AlertData{
		Reason: "Test console",
		Snapshot: models.ResourceSnapshot{
			Processes: []models.ProcessStats{{Name: "test_process", PID: 123}},
		},
	})
	if err != nil {
		t.Fatalf("expected nil error from console, got %v", err)
	}
}

func TestSlackNotifier(t *testing.T) {
	var receivedPayload map[string]string
	
	// Spin up a fake Slack API
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&receivedPayload)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	getConfig := func() models.Config {
		return models.Config{
			Alerting: models.AlertConfig{
				Slack: models.SlackConfig{
					Enabled:    true,
					WebhookURL: server.URL,
				},
			},
		}
	}

	n := NewSlackNotifier(getConfig)
	err := n.SendAlert(models.AlertData{Reason: "CPU CRITICAL"})
	if err != nil {
		t.Fatalf("expected successful slack post, got %v", err)
	}

	if !strings.Contains(receivedPayload["text"], "CPU CRITICAL") {
		t.Fatalf("expected payload to contain reason, got %v", receivedPayload["text"])
	}

	// Security/Robustness: Test Error handling on 400/500 API responses
	errServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer errServer.Close()

	nErr := NewSlackNotifier(func() models.Config {
		return models.Config{
			Alerting: models.AlertConfig{Slack: models.SlackConfig{Enabled: true, WebhookURL: errServer.URL}},
		}
	})
	err = nErr.SendAlert(models.AlertData{})
	if err == nil {
		t.Fatal("expected error on 400 response from slack API")
	}
}

func TestEmailNotifier_NetworkError(t *testing.T) {
	// We force the SMTP client to hit a dead port to ensure it returns 
	// an error cleanly rather than hanging indefinitely or panicking.
	getConfig := func() models.Config {
		return models.Config{
			Alerting: models.AlertConfig{
				Email: models.EmailConfig{
					Enabled:    true,
					SMTPServer: "127.0.0.1",
					SMTPPort:   12345, // Dead port
					ToAddrs:    []string{"dev@company.com"},
				},
			},
		}
	}

	n := NewEmailNotifier(getConfig)
	err := n.SendAlert(models.AlertData{Reason: "Test Email"})
	
	// smtp.SendMail will return an error because the TCP connection is refused
	if err == nil {
		t.Fatal("expected SMTP dial error, got nil")
	}
}

func TestSecurity_NotificationPayloadFuzzing(t *testing.T) {
	// Security/Robustness: Simulate a massive/malicious alert payload
	// with a 10MB string reason and 10,000 dummy processes to ensure
	// the string formatters and JSON marshallers don't panic or OOM.
	
	massiveReason := strings.Repeat("CRASH_TEST_DUMMY", 100000) // ~1.6MB string
	
	var massiveProcesses []models.ProcessStats
	for i := 0; i < 10000; i++ {
		massiveProcesses = append(massiveProcesses, models.ProcessStats{
			Name:       "malicious_proc",
			PID:        int32(i),
			NumSockets: 999999999, // Security: Fuzz the socket serialization bounds
		})
	}

	maliciousAlert := models.AlertData{
		Reason: massiveReason,
		Snapshot: models.ResourceSnapshot{
			Processes: massiveProcesses,
		},
	}

	// 1. Console Notifier Fuzz
	console := ConsoleNotifier{}
	_ = console.SendAlert(maliciousAlert) // Should print, but not crash

	// 2. Slack Notifier Fuzz
	slackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer slackServer.Close()

	slack := NewSlackNotifier(func() models.Config {
		return models.Config{Alerting: models.AlertConfig{Slack: models.SlackConfig{Enabled: true, WebhookURL: slackServer.URL}}}
	})
	
	err := slack.SendAlert(maliciousAlert)
	if err != nil {
		t.Fatalf("slack notifier failed on massive payload: %v", err)
	}
}

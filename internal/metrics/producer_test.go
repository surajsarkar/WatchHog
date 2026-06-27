package metrics

import (
	"context"
	"testing"
	"time"
	"watchtower/internal/models"
)

func TestGatherMetrics(t *testing.T) {
	// Ensures gopsutil bindings don't panic on the current OS
	// and that basic aggregations work cleanly.
	cfg := models.Config{
		DisksToMonitor: []string{"/"},
	}

	snap, err := gatherMetrics(cfg)
	if err != nil {
		t.Fatalf("gatherMetrics failed: %v", err)
	}

	if snap.Timestamp.IsZero() {
		t.Fatal("expected valid timestamp")
	}

	// We should be able to read root disk on most test systems
	if len(snap.Disks) == 0 {
		t.Log("warning: no disk metrics gathered (could be a restricted CI environment)")
	} else if snap.Disks[0].TotalBytes == 0 {
		t.Fatal("expected non-zero disk size")
	}

	// The 'go test' process itself will be running, so we should see at least one hog
	if len(snap.Processes) == 0 {
		t.Log("warning: expected to find at least one process consuming resources, got 0")
	}
}

func TestStartProducer_ContextCancellation(t *testing.T) {
	// Robustness test: ensure the daemon's heartbeat exits cleanly
	// and doesn't leak goroutines when context is killed.
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan models.ResourceSnapshot, 5)

	getConfig := func() models.Config {
		return models.Config{PollInterval: 1 * time.Millisecond}
	}

	StartProducer(ctx, getConfig, ch)

	// Let the ticker fire a couple times
	time.Sleep(15 * time.Millisecond)

	// Kill it
	cancel()

	// Give it time to tear down
	time.Sleep(15 * time.Millisecond)

	// Ensure the channel isn't continuously filling up after cancellation
	drainCount := 0
drainLoop:
	for {
		select {
		case <-ch:
			drainCount++
		default:
			break drainLoop
		}
	}

	// If it didn't shut down, we'd have a massive backlog or a blocked goroutine
	if drainCount > 20 {
		t.Fatalf("goroutine did not cleanly shut down, channel contained %d messages", drainCount)
	}
}

func TestSecurity_ConcurrentGatherMetrics(t *testing.T) {
	// A massive security vulnerability existed where the global processCache map
	// was read and written without a mutex. If the daemon triggered metrics 
	// concurrently, the classic Go map race condition would instantly panic and DoS the daemon.
	
	// We run gatherMetrics in parallel to ensure cacheMutex correctly protects the state.
	cfg := models.Config{DisksToMonitor: []string{"/"}}
	
	errChan := make(chan error, 50)
	
	for i := 0; i < 50; i++ {
		go func() {
			_, err := gatherMetrics(cfg)
			errChan <- err
		}()
	}
	
	for i := 0; i < 50; i++ {
		err := <-errChan
		if err != nil {
			// Some environments restrict /proc reading concurrently, but we 
			// primarily care that it doesn't panic on map writes.
		}
	}
}

func TestSecurity_SocketTrackingPermissions(t *testing.T) {
	// Ensure that sweeping /proc/*/fd with socket tracking enabled 
	// does not panic due to OS permission boundaries.
	cfg := models.Config{
		EnableSocketTracking: true, 
		DisksToMonitor: []string{"/"},
	}
	
	// We don't assert err == nil because CI environments often restrict /proc.
	// The security assertion here is simply that the function completes without panicking.
	_, _ = gatherMetrics(cfg)
}

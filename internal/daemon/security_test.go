package daemon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"watchtower/internal/models"
)

func TestSecurity_APIRaceConditions(t *testing.T) {
	// A classic security test in Go is ensuring no data races exist that could
	// crash the daemon when hit with concurrent requests (DoS via Panic).
	api := NewAPIServer()
	
	var wg sync.WaitGroup
	workers := 50

	// Writer goroutines: continuously update the snapshot
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(val int) {
			defer wg.Done()
			snap := models.ResourceSnapshot{TotalCPUPercentage: float64(val)}
			api.UpdateLatestSnapshot(snap)
		}(i)
	}

	// Reader goroutines: continuously fetch metrics via HTTP
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
			rr := httptest.NewRecorder()
			api.handleGetMetrics(rr, req)
			if rr.Code != http.StatusOK {
				t.Errorf("expected 200 OK, got %v", rr.Code)
			}
		}()
	}

	wg.Wait()
}

func TestSecurity_LargePayloadDoS(t *testing.T) {
	// Test how the API handles a maliciously large JSON payload.
	// We send 5MB of junk JSON to ensure the decoder doesn't lock up or crash.
	api := NewAPIServer()
	o, _ := NewOrchestrator(models.Config{}, "", "/dev/null", nil, api)
	api.SetOrchestrator(o)

	// Generate a 5MB payload
	largePayload := bytes.Repeat([]byte(`{"top_k": 9999},`), 500000)
	// wrap in valid JSON array syntax to force decoder to try and parse it
	payload := append([]byte("["), largePayload...)
	payload = append(payload, []byte("]")...)

	req := httptest.NewRequest(http.MethodPost, "/config", bytes.NewReader(payload))
	rr := httptest.NewRecorder()

	api.handleConfig(rr, req)

	// It should fail to decode cleanly (since config is a struct, not an array)
	// but the critical security assertion is that it doesn't panic or crash the daemon.
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for bad payload type, got %v", rr.Code)
	}
}

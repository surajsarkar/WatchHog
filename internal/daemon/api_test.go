package daemon

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"watchtower/internal/models"
)

func TestAPIServer_GetMetrics(t *testing.T) {
	api := NewAPIServer()

	snap := models.ResourceSnapshot{TotalCPUPercentage: 42.5}
	api.UpdateLatestSnapshot(snap)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	rr := httptest.NewRecorder()

	api.handleGetMetrics(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %v", rr.Code)
	}

	var parsed models.ResourceSnapshot
	if err := gob.NewDecoder(rr.Body).Decode(&parsed); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if parsed.TotalCPUPercentage != 42.5 {
		t.Fatalf("expected 42.5 CPU, got %v", parsed.TotalCPUPercentage)
	}
}

func TestAPIServer_Config(t *testing.T) {
	api := NewAPIServer()

	req := httptest.NewRequest(http.MethodGet, "/config", nil)
	rr := httptest.NewRecorder()
	
	// Test without orchestrator gracefully fails
	api.handleConfig(rr, req)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when orchestrator missing, got %v", rr.Code)
	}

	// Link a mock orchestrator
	logPath := filepath.Join(t.TempDir(), "dummy.jsonl")
	o, _ := NewOrchestrator(models.Config{TopK: 5}, "", logPath, nil, api)

	// Fetch current config
	rr = httptest.NewRecorder()
	api.handleConfig(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %v", rr.Code)
	}
	
	var c models.Config
	_ = json.NewDecoder(rr.Body).Decode(&c)
	if c.TopK != 5 {
		t.Fatalf("expected TopK 5, got %v", c.TopK)
	}

	// Malicious/Bad JSON POST test
	badReq := httptest.NewRequest(http.MethodPost, "/config", bytes.NewReader([]byte("{bad json")))
	badRr := httptest.NewRecorder()
	api.handleConfig(badRr, badReq)
	if badRr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on malformed config, got %v", badRr.Code)
	}

	// Hot-swap config safely via POST
	newCfg := models.Config{TopK: 10}
	body, _ := json.Marshal(newCfg)
	reqPost := httptest.NewRequest(http.MethodPost, "/config", bytes.NewReader(body))
	rrPost := httptest.NewRecorder()

	api.handleConfig(rrPost, reqPost)
	if rrPost.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %v", rrPost.Code)
	}

	if o.GetConfig().TopK != 10 {
		t.Fatalf("expected orchestrator config to update to 10, got %v", o.GetConfig().TopK)
	}
}

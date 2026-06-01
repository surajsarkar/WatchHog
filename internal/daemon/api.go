package daemon

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"

	"watchtower/internal/models"
)

// APIServer exposes a local HTTP API for the TUI client to fetch live data.
type APIServer struct {
	mutex          sync.RWMutex
	latestSnapshot models.ResourceSnapshot
}

// NewAPIServer initializes the local API server.
func NewAPIServer() *APIServer {
	return &APIServer{}
}

// UpdateLatestSnapshot is called by the Orchestrator to keep the API state fresh.
// We use a mutex to ensure thread-safe reads when the HTTP handler is hit.
func (api *APIServer) UpdateLatestSnapshot(snapshot models.ResourceSnapshot) {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	api.latestSnapshot = snapshot
}

// handleGetMetrics returns the most recent system snapshot as JSON.
func (api *APIServer) handleGetMetrics(writer http.ResponseWriter, request *http.Request) {
	api.mutex.RLock()
	snapshot := api.latestSnapshot
	api.mutex.RUnlock()

	writer.Header().Set("Content-Type", "application/json")
	
	// In a real app we might handle the error, but for this local endpoint we can ignore it safely.
	_ = json.NewEncoder(writer).Encode(snapshot)
}

// Start launches the HTTP server strictly on localhost.
func (api *APIServer) Start(port int) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", api.handleGetMetrics)

	address := fmt.Sprintf("127.0.0.1:%d", port)
	return http.ListenAndServe(address, mux)
}

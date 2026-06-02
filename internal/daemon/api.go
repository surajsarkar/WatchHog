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
	orchestrator   *Orchestrator
}

// NewAPIServer initializes the local API server.
func NewAPIServer() *APIServer {
	return &APIServer{}
}

// SetOrchestrator links the API server to the orchestrator for configuration updates.
func (api *APIServer) SetOrchestrator(o *Orchestrator) {
	api.mutex.Lock()
	defer api.mutex.Unlock()
	api.orchestrator = o
}

// UpdateLatestSnapshot is called by the Orchestrator to keep the API state fresh.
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
	_ = json.NewEncoder(writer).Encode(snapshot)
}

// handleConfig returns or updates the daemon configuration.
func (api *APIServer) handleConfig(writer http.ResponseWriter, request *http.Request) {
	api.mutex.RLock()
	o := api.orchestrator
	api.mutex.RUnlock()

	if o == nil {
		http.Error(writer, "Orchestrator not ready", http.StatusInternalServerError)
		return
	}

	if request.Method == "GET" {
		config := o.GetConfig()
		writer.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(writer).Encode(config)
		return
	}

	if request.Method == "POST" {
		var newConfig models.Config
		if err := json.NewDecoder(request.Body).Decode(&newConfig); err != nil {
			http.Error(writer, err.Error(), http.StatusBadRequest)
			return
		}

		// Preserve PollInterval as it requires a daemon restart to apply
		oldConfig := o.GetConfig()
		newConfig.PollInterval = oldConfig.PollInterval

		o.UpdateConfig(newConfig)
		writer.WriteHeader(http.StatusOK)
		return
	}

	http.Error(writer, "Method not allowed", http.StatusMethodNotAllowed)
}

// Start launches the HTTP server strictly on localhost.
func (api *APIServer) Start(port int) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", api.handleGetMetrics)
	mux.HandleFunc("/config", api.handleConfig)

	address := fmt.Sprintf("127.0.0.1:%d", port)
	return http.ListenAndServe(address, mux)
}

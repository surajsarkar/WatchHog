package daemon

import (
	"encoding/gob"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/pprof"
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
	api.latestSnapshot = cloneSnapshot(snapshot)
}

func cloneSnapshot(snapshot models.ResourceSnapshot) models.ResourceSnapshot {
	if n := len(snapshot.Processes); n > 0 {
		procs := make([]models.ProcessStats, n)
		copy(procs, snapshot.Processes)
		snapshot.Processes = procs
	}
	if n := len(snapshot.Disks); n > 0 {
		disks := make([]models.DiskStats, n)
		copy(disks, snapshot.Disks)
		snapshot.Disks = disks
	}
	return snapshot
}

// handleGetMetrics returns the most recent system snapshot as JSON.
func (api *APIServer) handleGetMetrics(writer http.ResponseWriter, request *http.Request) {
	api.mutex.RLock()
	snapshot := api.latestSnapshot
	api.mutex.RUnlock()

	writer.Header().Set("Content-Type", "application/octet-stream")
	_ = gob.NewEncoder(writer).Encode(snapshot)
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

		o.UpdateConfig(newConfig)
		writer.WriteHeader(http.StatusOK)
		return
	}

	http.Error(writer, "Method not allowed", http.StatusMethodNotAllowed)
}

// handlePprof routes profiling requests securely.
func (api *APIServer) handlePprof(writer http.ResponseWriter, request *http.Request) {
	api.mutex.RLock()
	o := api.orchestrator
	api.mutex.RUnlock()

	if o == nil || !o.GetConfig().EnableProfiling {
		http.Error(writer, "Profiling disabled in config", http.StatusForbidden)
		return
	}

	switch request.URL.Path {
	case "/debug/pprof/cmdline":
		pprof.Cmdline(writer, request)
	case "/debug/pprof/profile":
		pprof.Profile(writer, request)
	case "/debug/pprof/symbol":
		pprof.Symbol(writer, request)
	case "/debug/pprof/trace":
		pprof.Trace(writer, request)
	default:
		pprof.Index(writer, request)
	}
}

// Start launches the HTTP server strictly on localhost.
func (api *APIServer) Start(port int) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", api.handleGetMetrics)
	mux.HandleFunc("/config", api.handleConfig)
	mux.HandleFunc("/debug/pprof/", api.handlePprof)

	address := fmt.Sprintf("127.0.0.1:%d", port)
	return http.ListenAndServe(address, mux)
}

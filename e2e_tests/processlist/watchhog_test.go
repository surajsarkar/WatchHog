//go:build linux

package processlist

import (
	"encoding/gob"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"watchtower/internal/models"
)

func TestWatchHogContainsEveryHtopProcess(t *testing.T) {
	root := moduleRoot(t)
	port, cleanup := startDaemon(t, root)
	defer cleanup()

	client := &http.Client{Timeout: 2 * time.Second}
	metricsURL := fmt.Sprintf("http://127.0.0.1:%d/metrics", port)

	first, err := waitForMetrics(client, metricsURL, 15*time.Second)
	if err != nil {
		t.Fatalf("WatchHog never published metrics: %v", err)
	}
	if len(first.Processes) == 0 {
		t.Fatal("WatchHog published an empty process list")
	}

	htopProcs, err := ListHtopProcesses()
	if err != nil {
		t.Fatalf("list htop processes: %v", err)
	}

	seen := processSet(first)
	second, err := fetchMetrics(client, metricsURL)
	if err == nil {
		for pid := range processSet(second) {
			seen[pid] = struct{}{}
		}
	}

	missing := MissingFromWatchHog(htopProcs, seen)
	if len(missing) == 0 {
		t.Logf("WatchHog listed %d processes; htop listed %d; none missing", len(seen), len(htopProcs))
		return
	}

	// One more poll in case the snapshot was taken mid-fork.
	time.Sleep(800 * time.Millisecond)
	if third, err := fetchMetrics(client, metricsURL); err == nil {
		for pid := range processSet(third) {
			seen[pid] = struct{}{}
		}
		missing = MissingFromWatchHog(htopProcs, seen)
	}

	if len(missing) == 0 {
		return
	}

	t.Errorf("WatchHog is missing %d process(es) that htop shows:", len(missing))
	limit := 20
	if len(missing) < limit {
		limit = len(missing)
	}
	for _, proc := range missing[:limit] {
		t.Errorf("  pid=%d name=%s", proc.PID, proc.Name)
	}
}

func processSet(snapshot *models.ResourceSnapshot) map[int32]struct{} {
	seen := make(map[int32]struct{}, len(snapshot.Processes))
	for _, proc := range snapshot.Processes {
		seen[proc.PID] = struct{}{}
	}
	return seen
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
		return root
	}
	t.Fatalf("module root not found from %s", thisFile)
	return ""
}

func daemonMainPackage(root string) string {
	if _, err := os.Stat(filepath.Join(root, "cmd", "wtop")); err == nil {
		return "./cmd/wtop"
	}
	return "./cmd/watchtower"
}

func startDaemon(t *testing.T, root string) (port int, cleanup func()) {
	t.Helper()

	port = freePort(t)
	home := t.TempDir()
	dataDir := filepath.Join(home, ".watchhog")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`{"api_port": %d, "poll_interval": 500000000, "top_k": 5, "enable_socket_tracking": false, "ignore_idle": false}`, port)
	if err := os.WriteFile(filepath.Join(dataDir, "config.json"), []byte(config), 0644); err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(t.TempDir(), "watchhog")
	build := exec.Command("go", "build", "-o", bin, daemonMainPackage(root))
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build daemon: %v\n%s", err, out)
	}

	cmd := exec.Command(bin, "daemon")
	cmd.Env = append(os.Environ(), "HOME="+home)
	cmd.Dir = home
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start daemon: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		buf, _ := io.ReadAll(stderr)
		waitErr := cmd.Wait()
		if waitErr != nil {
			errCh <- fmt.Errorf("%v: %s", waitErr, buf)
		}
	}()

	cleanup = func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}

	select {
	case err := <-errCh:
		t.Fatalf("daemon exited early: %v", err)
	default:
	}

	return port, cleanup
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitForMetrics(client *http.Client, url string, timeout time.Duration) (*models.ResourceSnapshot, error) {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		snap, err := fetchMetrics(client, url)
		if err == nil && len(snap.Processes) > 0 {
			return snap, nil
		}
		lastErr = err
		time.Sleep(200 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("empty process list")
	}
	return nil, lastErr
}

func fetchMetrics(client *http.Client, url string) (*models.ResourceSnapshot, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /metrics: %s", resp.Status)
	}
	var snapshot models.ResourceSnapshot
	if err := gob.NewDecoder(resp.Body).Decode(&snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

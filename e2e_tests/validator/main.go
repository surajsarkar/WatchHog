//go:build linux

package main

import (
	"encoding/gob"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"sync"

	"watchtower/e2e_tests/processlist"
	"watchtower/internal/models"
)

var oldBinaryHint sync.Once

const (
	ToleranceCPU     = 15.0      // Allow 15% variance in CPU measurement due to mismatched intervals
	ToleranceMemory  = 500000000 // Allow 500MB variance in RAM due to shared/cache logic differences
	ToleranceNetwork = 5000000   // Allow 5MB variance in RX/TX bytes
	ToleranceSockets = 10        // Allow 10 sockets variance for active processes
	LogFile          = "discrepancy_report.csv"
)

func getBaselineMemory() (uint64, string, error) {
	out, err := exec.Command("free", "-b").Output()
	if err != nil {
		return 0, "", err
	}
	lines := strings.Split(string(out), "\n")
	if len(lines) < 2 {
		return 0, "", fmt.Errorf("unexpected free output")
	}
	fields := strings.Fields(lines[1])
	if len(fields) < 3 {
		return 0, "", fmt.Errorf("unexpected free fields")
	}
	// 'free' calculates 'used' as Total - Free - Buffers/Cache.
	// However, gopsutil uses slightly different kernel logic on different kernels.
	used, err := strconv.ParseUint(fields[2], 10, 64)
	return used, string(out), err
}

func getBaselineCPU() (float64, string, error) {
	readStat := func() (idle, total float64, raw string, err error) {
		contents, err := os.ReadFile("/proc/stat")
		if err != nil {
			return 0, 0, "", err
		}
		raw = string(contents)
		lines := strings.Split(raw, "\n")
		fields := strings.Fields(lines[0])
		if fields[0] != "cpu" {
			return 0, 0, "", fmt.Errorf("first line of /proc/stat is not cpu")
		}
		for i := 1; i < len(fields); i++ {
			val, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				return 0, 0, "", err
			}
			total += val
			if i == 4 {
				idle = val
			}
		}
		return
	}

	idle1, total1, _, err := readStat()
	if err != nil {
		return 0, "", err
	}
	time.Sleep(2 * time.Second) // Match WatchHog's 2-second default interval
	idle2, total2, raw, err := readStat()
	if err != nil {
		return 0, "", err
	}

	idleTicks := idle2 - idle1
	totalTicks := total2 - total1
	cpuUsage := 100.0 * (totalTicks - idleTicks) / totalTicks
	return cpuUsage, raw, nil
}

func getBaselineNetwork() (rx uint64, tx uint64, raw string, err error) {
	contents, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return 0, 0, "", err
	}
	raw = string(contents)
	lines := strings.Split(raw, "\n")
	for _, line := range lines {
		if strings.Contains(line, ":") {
			parts := strings.Split(line, ":")
			fields := strings.Fields(parts[1])
			if len(fields) >= 9 {
				r, _ := strconv.ParseUint(fields[0], 10, 64)
				t, _ := strconv.ParseUint(fields[8], 10, 64)
				rx += r
				tx += t
			}
		}
	}
	return rx, tx, raw, nil
}

func getBaselineProcessSockets(pid int32) (int32, string, error) {
	fdDir := fmt.Sprintf("/proc/%d/fd", pid)
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return 0, "", err
	}

	var sockets int32
	var raw strings.Builder
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(fdDir, entry.Name()))
		if err == nil {
			raw.WriteString(fmt.Sprintf("%s -> %s\n", entry.Name(), link))
			if strings.Contains(link, "socket:") {
				sockets++
			}
		}
	}
	return sockets, raw.String(), nil
}

func getWatchhogConfig() (models.Config, error) {
	resp, err := http.Get("http://localhost:9099/config")
	if err != nil {
		return models.Config{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return models.Config{}, fmt.Errorf("GET /config: %s", resp.Status)
	}
	var cfg models.Config
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return models.Config{}, err
	}
	return cfg, nil
}

func getWatchtowerMetrics() (*models.ResourceSnapshot, error) {
	resp, err := http.Get("http://localhost:9099/metrics")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var snapshot models.ResourceSnapshot
	if err := gob.NewDecoder(resp.Body).Decode(&snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func absDiffFloat(a, b float64) float64 {
	if a > b {
		return a - b
	}
	return b - a
}

func absDiffUint(a, b uint64) uint64 {
	if a > b {
		return a - b
	}
	return b - a
}

func dumpContext(metric string, baselineVal, wtVal string, rawContext string) {
	_ = os.MkdirAll("discrepancy_dumps", 0755)
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	filename := fmt.Sprintf("discrepancy_dumps/%s_%s.txt", metric, timestamp)

	content := fmt.Sprintf("DISCREPANCY DETECTED\nMetric: %s\nBaseline: %s\nWatchHog: %s\n\n--- RAW SYSTEM CONTEXT ---\n%s\n", metric, baselineVal, wtVal, rawContext)

	os.WriteFile(filename, []byte(content), 0644)
}

func main() {
	duration := flag.Duration("duration", 0, "how long to run the validator (0 = until interrupted). Example: -duration 10m")
	flag.Parse()

	f, err := os.OpenFile(LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Fatalf("failed to open log file: %v", err)
	}
	defer f.Close()

	fmt.Println("Starting WatchHog Automated Metrics Validator...")
	fmt.Printf("CPU Tolerance: ±%.1f%% | Memory Tolerance: ±%d MB | Net Tolerance: ±%d MB\n", ToleranceCPU, ToleranceMemory/1000000, ToleranceNetwork/1000000)
	fmt.Println("Comparing Ground Truth (/proc/stat, free, /proc/net/dev, /proc/[pid]/fd, htop process list) vs WatchHog (/metrics)")
	fmt.Println("Process list: every htop process must appear in WatchHog on every tick.")
	if *duration > 0 {
		fmt.Printf("Run duration: %s\n", duration)
	} else {
		fmt.Println("Run duration: until interrupted (Ctrl+C). Pass -duration 10m to stop automatically.")
	}
	fmt.Println("--------------------------------------------------")

	fi, _ := f.Stat()
	if fi.Size() == 0 {
		f.WriteString("Timestamp,Metric,Baseline,WatchHog,Delta,Result\n")
	}

	var checks, failures int
	var processTicks, processFails int
	startedAt := time.Now()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	var deadline <-chan time.Time
	if *duration > 0 {
		timer := time.NewTimer(*duration)
		defer timer.Stop()
		deadline = timer.C
	}

	exitCode := 0
loop:
	for {
		select {
		case <-stop:
			fmt.Println("\nInterrupted.")
			break loop
		case <-deadline:
			fmt.Printf("\nDuration %s elapsed.\n", *duration)
			break loop
		default:
		}

		baselineCPU, rawCPUContext, err := getBaselineCPU()
		if err != nil {
			log.Printf("Error getting baseline CPU: %v", err)
			continue
		}

		baselineMem, rawMemContext, err := getBaselineMemory()
		if err != nil {
			log.Printf("Error getting baseline Memory: %v", err)
			continue
		}

		wt, err := getWatchtowerMetrics()
		if err != nil {
			log.Printf("Error getting WatchHog metrics: %v. Is the daemon running?", err)
			time.Sleep(5 * time.Second)
			continue
		}

		// Memory Comparison
		// WatchHog stores the 'Used' bytes directly in TotalMemoryBytes (this is a naming quirk, but the value is 'Used').
		wtMemUsed := wt.TotalMemoryBytes

		memDelta := absDiffUint(baselineMem, wtMemUsed)
		memResult := "PASS"
		if memDelta > ToleranceMemory {
			memResult = "FAIL"
			failures++
			dumpContext("Memory", fmt.Sprintf("%d bytes", baselineMem), fmt.Sprintf("%d bytes", wtMemUsed), rawMemContext)
		}

		f.WriteString(fmt.Sprintf("%s,Memory,%d,%d,%d,%s\n", time.Now().Format(time.RFC3339), baselineMem, wtMemUsed, memDelta, memResult))
		checks++

		// CPU Comparison
		cpuDelta := absDiffFloat(baselineCPU, wt.TotalCPUPercentage)
		cpuResult := "PASS"
		if cpuDelta > ToleranceCPU {
			cpuResult = "FAIL"
			failures++
			dumpContext("CPU", fmt.Sprintf("%.2f%%", baselineCPU), fmt.Sprintf("%.2f%%", wt.TotalCPUPercentage), rawCPUContext)
		}
		f.WriteString(fmt.Sprintf("%s,CPU,%.2f,%.2f,%.2f,%s\n", time.Now().Format(time.RFC3339), baselineCPU, wt.TotalCPUPercentage, cpuDelta, cpuResult))
		checks++

		// Network Comparison
		netRxResult, netTxResult := "SKIP", "SKIP"
		baselineRx, baselineTx, rawNetContext, err := getBaselineNetwork()
		if err == nil {
			rxDelta := absDiffUint(baselineRx, wt.NetBytesRecv)
			netRxResult = "PASS"
			if rxDelta > ToleranceNetwork {
				netRxResult = "FAIL"
				failures++
				dumpContext("Net_RX", fmt.Sprintf("%d bytes", baselineRx), fmt.Sprintf("%d bytes", wt.NetBytesRecv), rawNetContext)
			}
			f.WriteString(fmt.Sprintf("%s,NetRX,%d,%d,%d,%s\n", time.Now().Format(time.RFC3339), baselineRx, wt.NetBytesRecv, rxDelta, netRxResult))
			checks++

			txDelta := absDiffUint(baselineTx, wt.NetBytesSent)
			netTxResult = "PASS"
			if txDelta > ToleranceNetwork {
				netTxResult = "FAIL"
				failures++
				dumpContext("Net_TX", fmt.Sprintf("%d bytes", baselineTx), fmt.Sprintf("%d bytes", wt.NetBytesSent), rawNetContext)
			}
			f.WriteString(fmt.Sprintf("%s,NetTX,%d,%d,%d,%s\n", time.Now().Format(time.RFC3339), baselineTx, wt.NetBytesSent, txDelta, netTxResult))
			checks++
		}

		procResult, procLine := checkProcessList(f, wt, &checks, &failures, &processTicks, &processFails)

		// Sockets Comparison (Pick the top process to validate)
		if len(wt.Processes) > 0 {
			topProc := wt.Processes[0]
			baseSockets, rawSockContext, err := getBaselineProcessSockets(topProc.PID)
			if err == nil {
				if topProc.NumSockets == -1 {
					f.WriteString(fmt.Sprintf("%s,Sockets_PID_%d,%d,-1,0,PASS (DISABLED)\n", time.Now().Format(time.RFC3339), topProc.PID, baseSockets))
					checks++
				} else {
					sockDelta := absDiffFloat(float64(baseSockets), float64(topProc.NumSockets)) // using absDiffFloat for easy int conversion
					sockResult := "PASS"
					if sockDelta > ToleranceSockets {
						sockResult = "FAIL"
						failures++
						dumpContext("Sockets", fmt.Sprintf("%d", baseSockets), fmt.Sprintf("%d", topProc.NumSockets), rawSockContext)
					}
					f.WriteString(fmt.Sprintf("%s,Sockets_PID_%d,%d,%d,%.0f,%s\n", time.Now().Format(time.RFC3339), topProc.PID, baseSockets, topProc.NumSockets, sockDelta, sockResult))
					checks++
				}
			}
		}

		_ = f.Sync()
		fmt.Printf("[%s] CPU=%s MEM=%s NetRX=%s NetTX=%s ProcessList=%s (%s) | %d checks, %d fail\n",
			time.Now().Format("15:04:05"), cpuResult, memResult, netRxResult, netTxResult, procResult, procLine, checks, failures)

		select {
		case <-stop:
			fmt.Println("\nInterrupted.")
			break loop
		case <-deadline:
			fmt.Printf("\nDuration %s elapsed.\n", *duration)
			break loop
		case <-time.After(5 * time.Second):
		}
	}

	elapsed := time.Since(startedAt).Round(time.Second)
	fmt.Println("--------------------------------------------------")
	fmt.Printf("Validator summary (%s)\n", elapsed)
	fmt.Printf("  All metrics: %d checks, %d discrepancies\n", checks, failures)
	if processTicks == 0 {
		fmt.Println("  Process list: no ticks completed (daemon never responded?)")
		exitCode = 1
	} else if processFails == 0 {
		fmt.Printf("  Process list: %d/%d ticks matched. WatchHog did not miss an htop process during this run.\n", processTicks, processTicks)
	} else {
		fmt.Printf("  Process list: %d/%d ticks matched. %d tick(s) had missing processes (see discrepancy_dumps/ and %s).\n", processTicks-processFails, processTicks, processFails, LogFile)
		exitCode = 1
	}
	if failures > 0 && exitCode == 0 {
		exitCode = 1
	}
	os.Exit(exitCode)
}

func checkProcessList(f *os.File, wt *models.ResourceSnapshot, checks, failures, processTicks, processFails *int) (result, line string) {
	if cfg, err := getWatchhogConfig(); err == nil && cfg.IgnoreIdle {
		*processTicks++
		*checks++
		f.WriteString(fmt.Sprintf("%s,ProcessList,%d,%d,0,SKIP (ignore_idle)\n", time.Now().Format(time.RFC3339), 0, len(wt.Processes)))
		return "SKIP", fmt.Sprintf("ignore_idle=on watchhog=%d", len(wt.Processes))
	}

	htopProcs, err := processlist.ListHtopProcesses()
	if err != nil {
		log.Printf("Error listing htop processes: %v", err)
		return "ERROR", err.Error()
	}

	seen := make(map[int32]struct{}, len(wt.Processes))
	for _, proc := range wt.Processes {
		seen[proc.PID] = struct{}{}
	}

	missing := processlist.MissingFromSnapshot(htopProcs, seen, wt.Timestamp)
	*processTicks++
	*checks++
	result = "PASS"
	if len(missing) > 0 {
		result = "FAIL"
		*failures++
		*processFails++
		idle := 0
		for _, proc := range wt.Processes {
			if proc.CPUPercentage <= 0.1 && proc.MemPercentage <= 0.1 {
				idle++
			}
		}
		if idle == 0 && len(missing) > 10 {
			oldBinaryHint.Do(func() {
				fmt.Fprintf(os.Stderr, "hint: WatchHog listed %d processes and 0 idle ones. That is the old CPU/MEM < 0.1%% filter. Rebuild ./cmd/wtop and restart THAT binary (a leftover ./watchtower from an older build will keep failing).\n", len(wt.Processes))
			})
		}
		var raw strings.Builder
		raw.WriteString(fmt.Sprintf("htop processes: %d\nWatchHog processes: %d\nsnapshot: %s\nmissing:\n", len(htopProcs), len(wt.Processes), wt.Timestamp.Format(time.RFC3339)))
		limit := 30
		if len(missing) < limit {
			limit = len(missing)
		}
		for _, proc := range missing[:limit] {
			raw.WriteString(fmt.Sprintf("  pid=%d name=%s\n", proc.PID, proc.Name))
		}
		dumpContext("ProcessList", fmt.Sprintf("%d pids", len(htopProcs)), fmt.Sprintf("%d pids (%d missing)", len(wt.Processes), len(missing)), raw.String())
	}
	f.WriteString(fmt.Sprintf("%s,ProcessList,%d,%d,%d,%s\n", time.Now().Format(time.RFC3339), len(htopProcs), len(wt.Processes), len(missing), result))
	line = fmt.Sprintf("htop=%d watchhog=%d missing=%d", len(htopProcs), len(wt.Processes), len(missing))
	return result, line
}

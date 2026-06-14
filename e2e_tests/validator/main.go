package main

import (
	"encoding/gob"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"watchtower/internal/models"
)

const (
	ToleranceCPU    = 10.0      // Allow 10% variance in CPU measurement due to mismatched intervals
	ToleranceMemory = 500000000 // Allow 500MB variance in RAM due to shared/cache logic differences
	LogFile         = "discrepancy_report.csv"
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
	time.Sleep(2 * time.Second) // Match Watchtower's 2-second default interval
	idle2, total2, raw, err := readStat()
	if err != nil {
		return 0, "", err
	}

	idleTicks := idle2 - idle1
	totalTicks := total2 - total1
	cpuUsage := 100.0 * (totalTicks - idleTicks) / totalTicks
	return cpuUsage, raw, nil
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
	timestamp := time.Now().Format("2006-01-02_15-04-05")
	filename := fmt.Sprintf("discrepancy_dumps/%s_%s.txt", metric, timestamp)
	
	content := fmt.Sprintf("DISCREPANCY DETECTED\nMetric: %s\nBaseline: %s\nWatchtower: %s\n\n--- RAW SYSTEM CONTEXT ---\n%s\n", metric, baselineVal, wtVal, rawContext)
	
	os.WriteFile(filename, []byte(content), 0644)
}

func main() {
	f, err := os.OpenFile(LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Fatalf("failed to open log file: %v", err)
	}
	defer f.Close()

	fmt.Println("Starting Watchtower Automated Metrics Validator...")
	fmt.Printf("CPU Tolerance: ±%.1f%% | Memory Tolerance: ±%d MB\n", ToleranceCPU, ToleranceMemory/1000000)
	fmt.Println("Comparing Ground Truth (/proc/stat & free) vs Watchtower (/metrics)")
	fmt.Println("--------------------------------------------------")

	fi, _ := f.Stat()
	if fi.Size() == 0 {
		f.WriteString("Timestamp,Metric,Baseline,Watchtower,Delta,Result\n")
	}

	var checks, failures int

	for {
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
			log.Printf("Error getting Watchtower metrics: %v. Is the daemon running?", err)
			time.Sleep(5 * time.Second)
			continue
		}

		// Memory Comparison
		// Watchtower stores the 'Used' bytes directly in TotalMemoryBytes (this is a naming quirk in Watchtower, but the value is 'Used').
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

		fmt.Printf("[%s] Checked %d metrics. %d discrepancies found so far.\n", time.Now().Format("15:04:05"), checks, failures)

		time.Sleep(5 * time.Second)
	}
}

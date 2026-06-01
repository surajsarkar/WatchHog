package metrics

import (
	"context"
	"sort"
	"time"

	"watchtower/internal/models"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/mem"
	"github.com/shirou/gopsutil/v3/process"
)

// StartProducer starts a goroutine that gathers system metrics at the given interval
// and sends them to the snapshot channel. It stops when the context is cancelled.
func StartProducer(context context.Context, interval time.Duration, topK int, snapshotChannel chan<- models.ResourceSnapshot) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-context.Done():
				return
			case <-ticker.C:
				systemSnapshot, err := gatherMetrics(topK)
				if err != nil {
					// In a real daemon, we would log this to a standard logger.
					// For now, we skip the cycle if we can't read the OS stats.
					continue
				}

				// Send the snapshot. We use a select here just in case the consumer
				// is blocked and context cancels in the meantime.
				select {
				case snapshotChannel <- systemSnapshot:
				case <-context.Done():
					return
				}
			}
		}
	}()
}

// gatherMetrics reaches out to the OS and builds the ResourceSnapshot payload.
func gatherMetrics(topK int) (models.ResourceSnapshot, error) {
	systemSnapshot := models.ResourceSnapshot{
		Timestamp: time.Now(),
	}

	// 1. Total Memory
	virtualMemoryInfo, err := mem.VirtualMemory()
	if err == nil {
		systemSnapshot.TotalMemoryBytes = virtualMemoryInfo.Used
		systemSnapshot.TotalMemoryPercentage = virtualMemoryInfo.UsedPercent
	}

	// 2. Total CPU (passing 0 interval means we don't block here, it calculates since last call)
	cpuUsagePercentages, err := cpu.Percent(0, false)
	if err == nil && len(cpuUsagePercentages) > 0 {
		systemSnapshot.TotalCPUPercentage = cpuUsagePercentages[0]
	}

	// 3. Process Level Metrics
	systemProcesses, err := process.Processes()
	if err != nil {
		return systemSnapshot, err
	}

	var processStatisticsList []models.ProcessStats
	for _, processInfo := range systemProcesses {
		processName, _ := processInfo.Name()
		cpuUsagePercentage, _ := processInfo.CPUPercent()
		memoryUsagePercentage, _ := processInfo.MemoryPercent()
		memoryInformation, _ := processInfo.MemoryInfo()

		var memoryUsedInBytes uint64
		if memoryInformation != nil {
			memoryUsedInBytes = memoryInformation.RSS
		}

		// Only care about processes actually doing something to keep our payload light
		if cpuUsagePercentage > 0.1 || memoryUsagePercentage > 0.1 {
			processStatisticsList = append(processStatisticsList, models.ProcessStats{
				PID:           processInfo.Pid,
				Name:          processName,
				CPUPercentage: cpuUsagePercentage,
				MemPercentage: float64(memoryUsagePercentage),
				MemBytes:      memoryUsedInBytes,
			})
		}
	}

	// Sort by CPU usage descending (fallback to Memory usage if CPU is identical)
	sort.Slice(processStatisticsList, func(i, j int) bool {
		if processStatisticsList[i].CPUPercentage == processStatisticsList[j].CPUPercentage {
			return processStatisticsList[i].MemBytes > processStatisticsList[j].MemBytes
		}
		return processStatisticsList[i].CPUPercentage > processStatisticsList[j].CPUPercentage
	})

	// Truncate to Top K processes
	if len(processStatisticsList) > topK {
		systemSnapshot.TopKProcesses = processStatisticsList[:topK]
	} else {
		systemSnapshot.TopKProcesses = processStatisticsList
	}

	return systemSnapshot, nil
}

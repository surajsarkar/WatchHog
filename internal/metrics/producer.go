package metrics

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"watchtower/internal/models"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/mem"
	psnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

// We cache process pointers globally for the producer because gopsutil's process.Percent(0)
// calculates CPU usage based on the time elapsed since the *last time it was called on that specific struct*.
// If we recreate the structs every tick, CPU usage will always be 0.
var (
	processCache = make(map[int32]*process.Process)
	cacheMutex   sync.Mutex
)

func StartProducer(ctx context.Context, getConfig func() models.Config, snapshotChannel chan<- models.ResourceSnapshot) {
	go func() {
		for {
			cfg := getConfig()
			timer := time.NewTimer(cfg.PollInterval)

			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				systemSnapshot, err := gatherMetrics(cfg)
				if err != nil {
					continue
				}

				select {
				case snapshotChannel <- systemSnapshot:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
}

func gatherMetrics(cfg models.Config) (models.ResourceSnapshot, error) {
	systemSnapshot := models.ResourceSnapshot{
		Timestamp: time.Now(),
	}

	virtualMemoryInfo, err := mem.VirtualMemory()
	var totalInstalledMemory uint64
	if err == nil {
		totalInstalledMemory = virtualMemoryInfo.Total
		systemSnapshot.TotalMemoryBytes = virtualMemoryInfo.Total - virtualMemoryInfo.Available
		systemSnapshot.TotalMemoryPercentage = float64(systemSnapshot.TotalMemoryBytes) / float64(virtualMemoryInfo.Total) * 100.0
	}

	cpuUsagePercentages, err := cpu.Percent(0, false)
	if err == nil && len(cpuUsagePercentages) > 0 {
		systemSnapshot.TotalCPUPercentage = cpuUsagePercentages[0]
	}

	netIO, err := psnet.IOCounters(false)
	if err == nil && len(netIO) > 0 {
		systemSnapshot.NetBytesSent = netIO[0].BytesSent
		systemSnapshot.NetBytesRecv = netIO[0].BytesRecv
	}

	for _, mountpoint := range cfg.DisksToMonitor {
		usage, err := disk.Usage(mountpoint)
		if err == nil && usage.Total > 0 {
			systemSnapshot.Disks = append(systemSnapshot.Disks, models.DiskStats{
				Mountpoint:  mountpoint,
				Fstype:      usage.Fstype,
				UsedPercent: usage.UsedPercent,
				FreeBytes:   usage.Free,
				TotalBytes:  usage.Total,
			})
		}
	}

	cacheMutex.Lock()
	defer cacheMutex.Unlock()

	systemProcesses, err := process.Processes()
	if err != nil {
		return systemSnapshot, err
	}

	var processStatisticsList []models.ProcessStats
	newCache := make(map[int32]*process.Process)

	for _, p := range systemProcesses {
		// Use cached process if it exists to get accurate CPU delta
		cachedProc, exists := processCache[p.Pid]

		if !exists {
			cachedProc = p
		}
		newCache[p.Pid] = cachedProc

		processName, _ := cachedProc.Name()
		user, _ := cachedProc.Username()
		// Passing 0 uses the delta since the last time we called Percent on this specific cachedProc
		cpuUsagePercentage, _ := cachedProc.Percent(0)
		memoryInformation, _ := cachedProc.MemoryInfo()
		ppid, _ := cachedProc.Ppid()
		exe, _ := cachedProc.Exe()
		cmdline, _ := cachedProc.Cmdline()
		status, _ := cachedProc.Status()
		numThreads, _ := cachedProc.NumThreads()
		createTime, _ := cachedProc.CreateTime()
		cpuTimes, _ := cachedProc.Times()
		var cpuUser, cpuSystem float64
		if cpuTimes != nil {
			cpuUser = cpuTimes.User
			cpuSystem = cpuTimes.System
		}

		var memoryUsedInBytes uint64
		if memoryInformation != nil {
			memoryUsedInBytes = memoryInformation.RSS
		}

		var numSockets int32 = -1
		var numTCPSockets, numUDPSockets, numUNIXSockets int32 = -1, -1, -1

		if cfg.EnableSocketTracking {
			numSockets = 0
			// count total sockets for fast fd lookup
			fdDir := fmt.Sprintf("/proc/%d/fd", cachedProc.Pid)
			if entries, err := os.ReadDir(fdDir); err == nil {
				for _, entry := range entries {
					if link, err := os.Readlink(filepath.Join(fdDir, entry.Name())); err == nil {
						if strings.Contains(link, "socket:") {
							numSockets++
						}
					}
				}
			}

			numTCPSockets = 0
			numUDPSockets = 0
			numUNIXSockets = 0
			conns, _ := cachedProc.Connections()
			for _, c := range conns {
				if c.Type == syscall.SOCK_STREAM && (c.Family == syscall.AF_INET || c.Family == syscall.AF_INET6) {
					numTCPSockets++
				} else if c.Type == syscall.SOCK_DGRAM && (c.Family == syscall.AF_INET || c.Family == syscall.AF_INET6) {
					numUDPSockets++
				} else if c.Family == syscall.AF_UNIX {
					numUNIXSockets++
				}
			}
		}

		// Calculate true memory percentage against total installed RAM
		memPercentage := 0.0
		if totalInstalledMemory > 0 {
			memPercentage = (float64(memoryUsedInBytes) / float64(totalInstalledMemory)) * 100.0
		}

		if cfg.IgnoreIdle && cpuUsagePercentage <= 0.1 && memPercentage <= 0.1 {
			continue
		}

		processStatisticsList = append(processStatisticsList, models.ProcessStats{
			PID:            cachedProc.Pid,
			PPID:           ppid,
			Name:           processName,
			User:           user,
			Exe:            exe,
			Cmdline:        cmdline,
			Status:         strings.Join(status, ","),
			NumThreads:     numThreads,
			CreateTime:     createTime,
			CPUTimeUser:    cpuUser,
			CPUTimeSystem:  cpuSystem,
			CPUPercentage:  cpuUsagePercentage,
			MemPercentage:  memPercentage,
			MemBytes:       memoryUsedInBytes,
			NumSockets:     numSockets,
			NumTCPSockets:  numTCPSockets,
			NumUDPSockets:  numUDPSockets,
			NumUNIXSockets: numUNIXSockets,
		})
	}

	// Swap the cache to clear out dead processes securely
	processCache = newCache

	sort.Slice(processStatisticsList, func(i, j int) bool {
		if processStatisticsList[i].CPUPercentage == processStatisticsList[j].CPUPercentage {
			return processStatisticsList[i].MemBytes > processStatisticsList[j].MemBytes
		}
		return processStatisticsList[i].CPUPercentage > processStatisticsList[j].CPUPercentage
	})

	systemSnapshot.Processes = processStatisticsList

	return systemSnapshot, nil
}

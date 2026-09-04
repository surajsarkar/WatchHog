//go:build linux

package processlist

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// SnapshotGrace is how much older than the WatchHog snapshot a process
// must be before a miss counts as a real gap. Newer forks may not have
// landed in the current poll yet.
const SnapshotGrace = 3 * time.Second

// PF_KTHREAD is the Linux task flag htop uses to hide kernel threads.
const pfKthread = 0x00200000

// Proc is one process row in htop's default process view
// (kernel threads hidden, userland threads hidden).
type Proc struct {
	PID  int32
	Name string
}

// ListHtopProcesses returns the process set htop shows with
// hide_kernel_threads=1 and hide_userland_threads=1: every /proc PID
// whose thread-group ID equals the PID and that is not a kernel thread.
func ListHtopProcesses() ([]Proc, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("read /proc: %w", err)
	}

	procs := make([]Proc, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.ParseInt(entry.Name(), 10, 32)
		if err != nil {
			continue
		}

		proc, ok := htopVisibleProcess(int32(pid))
		if !ok {
			continue
		}
		procs = append(procs, proc)
	}
	if len(procs) == 0 {
		return nil, fmt.Errorf("htop process list was empty")
	}
	return procs, nil
}

func htopVisibleProcess(pid int32) (Proc, bool) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return Proc{}, false
	}
	kernel, comm, err := parseStat(stat)
	if err != nil {
		return Proc{}, false
	}
	if kernel {
		return Proc{}, false
	}

	tgid, err := threadGroupID(pid)
	if err != nil || tgid != pid {
		return Proc{}, false
	}

	return Proc{PID: pid, Name: comm}, true
}

func threadGroupID(pid int32) (int32, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "Tgid:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, fmt.Errorf("malformed Tgid line for pid %d", pid)
		}
		tgid, err := strconv.ParseInt(fields[1], 10, 32)
		if err != nil {
			return 0, err
		}
		return int32(tgid), nil
	}
	return 0, fmt.Errorf("no Tgid for pid %d", pid)
}

// parseStat extracts the PF_KTHREAD flag and comm from /proc/pid/stat.
func parseStat(stat []byte) (kernelThread bool, comm string, err error) {
	lparen := bytes.IndexByte(stat, '(')
	rparen := bytes.LastIndexByte(stat, ')')
	if lparen < 0 || rparen < 0 || rparen+2 >= len(stat) {
		return false, "", fmt.Errorf("malformed /proc stat")
	}
	comm = string(stat[lparen+1 : rparen])
	fields := strings.Fields(string(stat[rparen+2:]))
	// After comm: state ppid pgrp session tty_nr tpgid flags
	if len(fields) < 7 {
		return false, "", fmt.Errorf("short /proc stat")
	}
	flags, err := strconv.ParseUint(fields[6], 10, 64)
	if err != nil {
		return false, "", err
	}
	return flags&pfKthread != 0, comm, nil
}

// Alive reports whether pid still exists in /proc.
func Alive(pid int32) bool {
	_, err := os.Stat(fmt.Sprintf("/proc/%d", pid))
	return err == nil
}

// MissingFromWatchHog returns htop processes that are not in seen and still exist.
func MissingFromWatchHog(htop []Proc, seen map[int32]struct{}) []Proc {
	return MissingFromSnapshot(htop, seen, time.Time{})
}

// MissingFromSnapshot is MissingFromWatchHog, but processes started after
// snapshotTime (minus SnapshotGrace) are ignored so a duration run is not
// failed by forks that landed between polls.
func MissingFromSnapshot(htop []Proc, seen map[int32]struct{}, snapshotTime time.Time) []Proc {
	var missing []Proc
	for _, proc := range htop {
		if _, ok := seen[proc.PID]; ok {
			continue
		}
		if !Alive(proc.PID) {
			continue
		}
		if _, stillVisible := htopVisibleProcess(proc.PID); !stillVisible {
			continue
		}
		if !snapshotTime.IsZero() {
			started, err := startTime(proc.PID)
			if err == nil && started.After(snapshotTime.Add(-SnapshotGrace)) {
				continue
			}
		}
		missing = append(missing, proc)
	}
	return missing
}

func startTime(pid int32) (time.Time, error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return time.Time{}, err
	}
	ticks, err := parseStartTicks(stat)
	if err != nil {
		return time.Time{}, err
	}
	up, err := readUptime()
	if err != nil {
		return time.Time{}, err
	}
	clk := clockTicks()
	age := up - time.Duration(float64(ticks)/float64(clk)*float64(time.Second))
	if age < 0 {
		age = 0
	}
	return time.Now().Add(-age), nil
}

func parseStartTicks(stat []byte) (uint64, error) {
	rparen := bytes.LastIndexByte(stat, ')')
	if rparen < 0 || rparen+2 >= len(stat) {
		return 0, fmt.Errorf("malformed /proc stat")
	}
	fields := strings.Fields(string(stat[rparen+2:]))
	// After comm: state(0)... starttime is field 22 of /proc/pid/stat, index 19 here.
	if len(fields) < 20 {
		return 0, fmt.Errorf("short /proc stat")
	}
	return strconv.ParseUint(fields[19], 10, 64)
}

func readUptime() (time.Duration, error) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 1 {
		return 0, fmt.Errorf("malformed /proc/uptime")
	}
	secs, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(secs * float64(time.Second)), nil
}

func clockTicks() int64 {
	// Linux USER_HZ is 100 on every platform WatchHog supports.
	return 100
}

//go:build linux

package processlist

import (
	"testing"
	"time"
)

func TestParseStat_UserProcess(t *testing.T) {
	// pid 1 (systemd) style: flags without PF_KTHREAD
	stat := []byte("1 (systemd) S 0 1 1 0 -1 4194560 123 0 0 0 0 0 0 0 20 0 1 0 0 0 0 0 0 0 0 0 0 0")
	kernel, comm, err := parseStat(stat)
	if err != nil {
		t.Fatalf("parseStat: %v", err)
	}
	if kernel {
		t.Fatal("expected user process, got kernel thread")
	}
	if comm != "systemd" {
		t.Fatalf("comm=%q, want systemd", comm)
	}
}

func TestParseStat_KernelThread(t *testing.T) {
	// kthreadd flags 0x208040 includes PF_KTHREAD (0x200000)
	stat := []byte("2 (kthreadd) S 0 0 0 0 -1 2129984 0 0 0 0 0 0 0 0 20 0 1 0 0 0 0 0 0 0 0 0 0 0")
	kernel, comm, err := parseStat(stat)
	if err != nil {
		t.Fatalf("parseStat: %v", err)
	}
	if !kernel {
		t.Fatal("expected kernel thread")
	}
	if comm != "kthreadd" {
		t.Fatalf("comm=%q, want kthreadd", comm)
	}
}

func TestParseStat_CommWithSpaces(t *testing.T) {
	stat := []byte("99 (my worker) S 1 99 99 0 -1 4194304 0 0 0 0 0 0 0 0 20 0 1 0 0 0 0 0 0 0 0 0 0 0")
	kernel, comm, err := parseStat(stat)
	if err != nil {
		t.Fatalf("parseStat: %v", err)
	}
	if kernel {
		t.Fatal("did not expect kernel thread")
	}
	if comm != "my worker" {
		t.Fatalf("comm=%q, want %q", comm, "my worker")
	}
}

func TestListHtopProcesses_IncludesInitExcludesKthreadd(t *testing.T) {
	procs, err := ListHtopProcesses()
	if err != nil {
		t.Fatalf("ListHtopProcesses: %v", err)
	}

	seen := make(map[int32]string, len(procs))
	for _, proc := range procs {
		seen[proc.PID] = proc.Name
	}

	if _, ok := seen[1]; !ok {
		t.Fatal("htop process list is missing PID 1 (init/systemd)")
	}
	if name, ok := seen[2]; ok {
		t.Fatalf("htop process list should hide kernel thread pid 2, got %q", name)
	}
	if len(procs) < 10 {
		t.Fatalf("expected a realistic process list, got %d", len(procs))
	}
}

func TestMissingFromWatchHog_IgnoresDeadPIDs(t *testing.T) {
	htop := []Proc{{PID: 1, Name: "init"}, {PID: 999999, Name: "gone"}}
	seen := map[int32]struct{}{}
	missing := MissingFromWatchHog(htop, seen)
	if len(missing) != 1 || missing[0].PID != 1 {
		t.Fatalf("expected only pid 1 missing, got %+v", missing)
	}
}

func TestParseStartTicks(t *testing.T) {
	// 20 fields after comm; starttime is index 19 ("4242")
	stat := []byte("1 (systemd) S 0 1 1 0 -1 4194560 1 2 3 4 5 6 7 8 20 0 1 0 4242 0")
	ticks, err := parseStartTicks(stat)
	if err != nil {
		t.Fatalf("parseStartTicks: %v", err)
	}
	if ticks != 4242 {
		t.Fatalf("start ticks=%d, want 4242", ticks)
	}
}

func TestStartTime_InitIsInThePast(t *testing.T) {
	started, err := startTime(1)
	if err != nil {
		t.Fatalf("startTime(1): %v", err)
	}
	if !started.Before(time.Now()) {
		t.Fatalf("pid 1 start time %s is not in the past", started)
	}
	if time.Since(started) < time.Minute {
		t.Fatalf("pid 1 start time %s is implausibly recent", started)
	}
}

func TestMissingFromSnapshot_SkipsYoungProcesses(t *testing.T) {
	htop := []Proc{{PID: 1, Name: "init"}}
	seen := map[int32]struct{}{}

	started, err := startTime(1)
	if err != nil {
		t.Skipf("pid 1 start time unavailable: %v", err)
	}

	// Snapshot taken at pid 1's start: still inside SnapshotGrace, so not a gap.
	young := MissingFromSnapshot(htop, seen, started)
	if len(young) != 0 {
		t.Fatalf("pid 1 should be skipped as young against a snapshot at its start, got %+v", young)
	}

	// Snapshot taken now: pid 1 is older than grace on any machine that has
	// been up more than a few seconds, including freshly booted CI VMs.
	missing := MissingFromSnapshot(htop, seen, time.Now())
	if len(missing) != 1 || missing[0].PID != 1 {
		t.Fatalf("expected pid 1 missing against a current snapshot, got %+v", missing)
	}
}

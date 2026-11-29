//go:build unix

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// interruptSignals includes the hangup and quit a terminal sends: a shard in a
// session of its own receives neither, so the runner must pass them on.
func interruptSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}
}

// setProcessGroup puts the shard in a session of its own. A descendant that
// starts a process group of its own (an analysis engine, say) stays in that
// session, so cancellation can still find it.
func setProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}

// terminateShard asks every process of the shard to stop and returns the
// sessions that hold them, for killShardSurvivors to check afterwards.
func terminateShard(cmd *exec.Cmd) ([]int, error) {
	if cmd.Process == nil {
		return nil, nil
	}
	leader := cmd.Process.Pid
	sessions := shardSessions(leader)
	return sessions, signalGroups(liveGroups(leader, sessions), syscall.SIGTERM)
}

// killShardSurvivors waits until deadline for the shard's processes to exit,
// then kills the ones that ignored the request to stop.
func killShardSurvivors(leader int, sessions []int, deadline time.Time) error {
	for {
		groups := liveGroups(leader, sessions)
		if len(groups) == 0 {
			return nil
		}
		if !time.Now().Before(deadline) {
			return signalGroups(groups, syscall.SIGKILL)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func signalGroups(groups []int, sig syscall.Signal) error {
	var errs []error
	for _, pgid := range groups {
		if err := syscall.Kill(-pgid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
			errs = append(errs, fmt.Errorf("signal process group %d: %w", pgid, err))
		}
	}
	return errors.Join(errs...)
}

type procStat struct{ pid, parent, pgid, session int }

// shardSessions lists the sessions the shard's processes are in: its own, and
// any a descendant started for itself. Without /proc only its own is known.
func shardSessions(leader int) []int {
	sessions := []int{leader}
	procs := liveProcesses()
	inTree := map[int]bool{leader: true}
	for grew := true; grew; {
		grew = false
		for _, proc := range procs {
			if inTree[proc.pid] || !inTree[proc.parent] && !slices.Contains(sessions, proc.session) {
				continue
			}
			inTree[proc.pid], grew = true, true
			if !slices.Contains(sessions, proc.session) {
				sessions = append(sessions, proc.session)
			}
		}
	}
	return sessions
}

// liveGroups lists the process groups with a running process in sessions.
// Without /proc it can only probe the shard's direct group.
func liveGroups(leader int, sessions []int) []int {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		if syscall.Kill(-leader, 0) != nil {
			return nil
		}
		return []int{leader}
	}
	var groups []int
	for _, proc := range liveProcesses() {
		if slices.Contains(sessions, proc.session) && !slices.Contains(groups, proc.pgid) {
			groups = append(groups, proc.pgid)
		}
	}
	return groups
}

// liveProcesses reads every running process but this one from /proc.
func liveProcesses() []procStat {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := os.Getpid()
	var procs []procStat
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		if proc, ok := readProcStat(filepath.Join("/proc", entry.Name(), "stat")); ok && proc.pgid > 0 {
			proc.pid = pid
			procs = append(procs, proc)
		}
	}
	return procs
}

// readProcStat reads the parent, process group and session of a process that
// has not exited from /proc/<pid>/stat. The command name in field 2 is
// parenthesised and may contain spaces or ')'.
func readProcStat(name string) (procStat, bool) {
	stat, err := os.ReadFile(name) // #nosec G304 -- /proc/<pid>/stat only
	if err != nil {
		return procStat{}, false
	}
	end := bytes.LastIndexByte(stat, ')')
	if end < 0 {
		return procStat{}, false
	}
	fields := strings.Fields(string(stat[end+1:]))
	if len(fields) < 4 || fields[0] == "Z" {
		return procStat{}, false
	}
	var proc procStat
	for i, field := range []*int{&proc.parent, &proc.pgid, &proc.session} {
		if *field, err = strconv.Atoi(fields[i+1]); err != nil {
			return procStat{}, false
		}
	}
	return proc, true
}

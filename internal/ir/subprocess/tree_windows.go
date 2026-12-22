//go:build windows

package subprocess

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Tree owns a Windows Job Object.
type Tree struct {
	job windows.Handle
}

// own starts the engine suspended, so that it is in its job before it can start a child.
func (*Tree) Prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
}

// adopt puts the started engine in a job of its own and lets it run.
func (t *Tree) Adopt(cmd *exec.Cmd) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("no job object for the engine's processes: %w", err)
	}
	t.job = job
	pid := uint32(cmd.Process.Pid) // #nosec G115 -- a process id is a DWORD
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return fmt.Errorf("the engine's process could not be opened: %w", err)
	}
	defer func() { _ = windows.CloseHandle(process) }()
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		return fmt.Errorf("the engine could not join its job object: %w", err)
	}
	return resume(pid)
}

// resume lets the threads of a process started suspended run.
func resume(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("the engine's threads could not be listed: %w", err)
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	resumed := false
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return fmt.Errorf("the engine's thread could not be opened: %w", err)
		}
		_, err = windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if err != nil {
			return fmt.Errorf("the engine could not be resumed: %w", err)
		}
		resumed = true
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("the engine's threads could not be listed: %w", err)
	}
	if !resumed {
		return errors.New("the engine has no thread to resume")
	}
	return nil
}

// kill ends every process in the engine's job, and the engine itself in case it never
// joined one.
func (t *Tree) Kill(cmd *exec.Cmd) {
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// Wait collects the leader and terminates remaining processes by job handle.
func (t *Tree) Wait(cmd *exec.Cmd) error {
	err := cmd.Wait()
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
	}
	return err
}

// release closes the job, which ends none of the processes left in it.
func (t *Tree) Release() {
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
}

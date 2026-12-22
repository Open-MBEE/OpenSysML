//go:build darwin || dragonfly || freebsd || netbsd || openbsd

package subprocess

import (
	"syscall"

	"golang.org/x/sys/unix"
)

func waitWithoutReaping(pid int) bool {
	syscall.ForkLock.RLock()
	fd, err := unix.Kqueue()
	if err == nil {
		unix.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return false
	}
	defer unix.Close(fd)
	var change unix.Kevent_t
	unix.SetKevent(&change, pid, unix.EVFILT_PROC, unix.EV_ADD|unix.EV_ONESHOT)
	change.Fflags = unix.NOTE_EXIT
	var events [1]unix.Kevent_t
	for changes := []unix.Kevent_t{change}; ; changes = nil {
		n, err := unix.Kevent(fd, changes, events[:], nil)
		if err == unix.EINTR {
			changes = []unix.Kevent_t{change}
			continue
		}
		// An exited child may already have disappeared from kqueue, but is still unreaped.
		return err == unix.ESRCH || (err == nil && n == 1 &&
			(events[0].Fflags&unix.NOTE_EXIT != 0 ||
				events[0].Flags&unix.EV_ERROR != 0 && int(events[0].Data) == int(unix.ESRCH)))
	}
}
